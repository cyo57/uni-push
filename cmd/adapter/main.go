// Official process plugins. Each plugin runs in its own process.
package main

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"google.golang.org/grpc"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unipush/sdk"
)

type obj = map[string]any
type adapter struct {
	sdk.UnimplementedAdapterServer
	id   string
	bots sync.Map
}

var rejected = errors.New("rejected")
var transient = errors.New("network")
var outbound = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func main() {
	if len(os.Args) != 3 {
		os.Exit(2)
	}
	listener, e := net.Listen("unix", os.Args[1])
	if e != nil {
		os.Exit(1)
	}
	g := grpc.NewServer(grpc.MaxRecvMsgSize(24 << 20))
	a := &adapter{id: os.Args[2]}
	sdk.RegisterAdapterServer(g, a)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	go func() { <-ctx.Done(); g.GracefulStop() }()
	g.Serve(listener)
	a.bots.Range(func(_, v any) bool { v.(*bot).close(); return true })
}
func (a *adapter) Call(ctx context.Context, r *sdk.Request) (*sdk.Result, error) {
	if a.id != r.Plugin {
		return &sdk.Result{ErrorCode: "PLUGIN_MISMATCH"}, nil
	}
	switch r.Method {
	case "Health", "Handshake":
		return &sdk.Result{Protocol: "1"}, nil
	case "Disconnect":
		if v, ok := a.bots.LoadAndDelete(r.CredentialId); ok {
			v.(*bot).close()
		}
		return &sdk.Result{}, nil
	}
	var err error
	switch a.id {
	case "wecom-webhook":
		err = wecom(ctx, r)
	case "dingtalk-bot":
		err = ding(ctx, r)
	case "wecom-bot":
		v, _ := a.bots.LoadOrStore(r.CredentialId, &bot{})
		err = v.(*bot).push(ctx, r)
	default:
		err = rejected
	}
	if err == nil {
		return &sdk.Result{}, nil
	}
	if errors.Is(err, transient) {
		return &sdk.Result{ErrorCode: "PROVIDER_UNAVAILABLE", Retryable: true}, nil
	}
	return &sdk.Result{ErrorCode: "PROVIDER_REJECTED"}, nil
}
func post(ctx context.Context, path, token string, body any) (obj, error) {
	var buf bytes.Buffer
	ct := "application/json"
	if r, ok := body.(*sdk.Request); ok {
		w := multipart.NewWriter(&buf)
		part, e := w.CreateFormFile("media", r.Filename)
		if e != nil {
			return nil, rejected
		}
		part.Write(r.File)
		w.Close()
		ct = w.FormDataContentType()
	} else if json.NewEncoder(&buf).Encode(body) != nil {
		return nil, rejected
	}
	req, e := http.NewRequestWithContext(ctx, "POST", path, &buf)
	if e != nil {
		return nil, rejected
	}
	req.Header.Set("Content-Type", ct)
	if token != "" {
		req.Header.Set("x-acs-dingtalk-access-token", token)
	}
	res, e := outbound.Do(req)
	if e != nil {
		return nil, transient
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.StatusCode >= 500 {
		return nil, transient
	}
	var data obj
	if res.StatusCode/100 != 2 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data) != nil {
		return nil, rejected
	}
	if v, ok := data["errcode"]; ok && v != float64(0) {
		if v == float64(45009) || v == float64(-1) {
			return nil, transient
		}
		return nil, rejected
	}
	return data, nil
}
func full(r *sdk.Request) string { return strings.TrimSpace(r.Title + "\n" + r.Content) }
func wecom(ctx context.Context, r *sdk.Request) error {
	u, e := url.Parse(r.Credential["webhook"])
	if e != nil || u.Scheme != "https" || u.Host != "qyapi.weixin.qq.com" || u.Path != "/cgi-bin/webhook/send" || u.Query().Get("key") == "" {
		return rejected
	}
	if r.Method != "Send" {
		return nil
	}
	key := url.QueryEscape(u.Query().Get("key"))
	body := obj{"msgtype": r.Type}
	switch r.Type {
	case "text", "markdown":
		body[r.Type] = obj{"content": full(r)}
	case "card":
		body["msgtype"] = "template_card"
		body["template_card"] = json.RawMessage(r.Card)
	case "image":
		if len(r.File) > 2<<20 {
			return rejected
		}
		body["image"] = obj{"base64": base64.StdEncoding.EncodeToString(r.File), "md5": fmt.Sprintf("%x", md5.Sum(r.File))}
	case "file":
		data, e := post(ctx, "https://qyapi.weixin.qq.com/cgi-bin/webhook/upload_media?type=file&key="+key, "", r)
		if e != nil {
			return e
		}
		body["file"] = obj{"media_id": data["media_id"]}
	default:
		return rejected
	}
	data, e := post(ctx, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="+key, "", body)
	if e == nil && data["errcode"] != float64(0) {
		return rejected
	}
	return e
}
func ding(ctx context.Context, r *sdk.Request) error {
	c := r.Credential
	data, e := post(ctx, "https://api.dingtalk.com/v1.0/oauth2/accessToken", "", obj{"appKey": c["client_id"], "appSecret": c["secret"]})
	if e != nil {
		return e
	}
	token, _ := data["accessToken"].(string)
	if token == "" {
		return rejected
	}
	if r.Method != "Send" {
		return nil
	}
	path := "https://api.dingtalk.com/v1.0/robot/groupMessages/send"
	b := obj{"robotCode": c["robot_code"]}
	var param any
	if r.Target["kind"] == "group" {
		b["openConversationId"] = r.Target["receiver"]
	} else {
		b["userIds"] = []string{r.Target["receiver"]}
		path = "https://api.dingtalk.com/v1.0/robot/oToMessages/batchSend"
	}
	switch r.Type {
	case "text":
		b["msgKey"] = "sampleText"
		param = obj{"content": full(r)}
	case "markdown":
		b["msgKey"] = "sampleMarkdown"
		param = obj{"title": r.Title, "text": full(r)}
	case "card":
		b["msgKey"] = "sampleActionCard"
		param = json.RawMessage(r.Card)
	case "file", "image":
		data, e := post(ctx, "https://oapi.dingtalk.com/media/upload?access_token="+url.QueryEscape(token)+"&type="+r.Type, "", r)
		if e != nil {
			return e
		}
		if r.Type == "image" {
			b["msgKey"] = "sampleImageMsg"
			param = obj{"photoURL": data["media_id"]}
		} else {
			b["msgKey"] = "sampleFile"
			param = obj{"mediaId": data["media_id"], "fileName": r.Filename, "fileType": strings.TrimPrefix(filepath.Ext(r.Filename), ".")}
		}
	default:
		return rejected
	}
	p, e := json.Marshal(param)
	if e != nil {
		return rejected
	}
	b["msgParam"] = string(p)
	result, e := post(ctx, path, token, b)
	if e == nil && (result["processQueryKey"] == nil || lenList(result["invalidStaffIdList"]) > 0) {
		return rejected
	}
	return e
}
func lenList(v any) int { a, _ := v.([]any); return len(a) }
