package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"unipush/sdk"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func mockPost(t *testing.T, fn func(*http.Request) string) {
	old := outbound
	t.Cleanup(func() { outbound = old })
	outbound = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fn(req)))}, nil
	})}
}
func TestWecomWebhook(t *testing.T) {
	r := &sdk.Request{Method: "Send", Type: "text", Title: "标题", Content: "正文", Credential: map[string]string{"webhook": "https://example.org/cgi-bin/webhook/send?key=x"}}
	if wecom(t.Context(), r) == nil {
		t.Fatal("unexpected destination")
	}
	r.Credential["webhook"] = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=x"
	mockPost(t, func(q *http.Request) string {
		if q.URL.Host != "qyapi.weixin.qq.com" || q.URL.Query().Get("key") != "x" {
			t.Fatal("wrong destination")
		}
		var v struct {
			Msgtype string
			Text    struct{ Content string }
		}
		if json.NewDecoder(q.Body).Decode(&v) != nil || v.Msgtype != "text" || v.Text.Content != "标题\n正文" {
			t.Fatal("wrong message")
		}
		return `{"errcode":0}`
	})
	if e := wecom(t.Context(), r); e != nil {
		t.Fatal(e)
	}
}
func TestDingTargets(t *testing.T) {
	r := &sdk.Request{Method: "Send", Type: "markdown", Title: "标题", Content: "正文", Credential: map[string]string{"client_id": "app", "secret": "test", "robot_code": "bot"}}
	calls := 0
	mockPost(t, func(q *http.Request) string {
		calls++
		if q.URL.Path == "/v1.0/oauth2/accessToken" {
			return `{"accessToken":"temp"}`
		}
		var v struct {
			RobotCode, MsgKey, OpenConversationID, MsgParam string
			UserIds                                         []string
		}
		if json.NewDecoder(q.Body).Decode(&v) != nil || q.Header.Get("x-acs-dingtalk-access-token") != "temp" || v.MsgKey != "sampleMarkdown" || v.RobotCode != "bot" || !json.Valid([]byte(v.MsgParam)) {
			t.Fatal("invalid envelope")
		}
		switch q.URL.Path {
		case "/v1.0/robot/groupMessages/send":
			if v.OpenConversationID != "room" || len(v.UserIds) > 0 {
				t.Fatal("group")
			}
		case "/v1.0/robot/oToMessages/batchSend":
			if len(v.UserIds) != 1 || v.UserIds[0] != "person" || v.OpenConversationID != "" {
				t.Fatal("single")
			}
		default:
			t.Fatal(q.URL.Path)
		}
		return `{"processQueryKey":"accepted"}`
	})
	for kind, to := range map[string]string{"group": "room", "user": "person"} {
		r.Target = map[string]string{"kind": kind, "receiver": to}
		if e := ding(t.Context(), r); e != nil {
			t.Fatal(e)
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}
func TestWecomBotMedia(t *testing.T) {
	upgrader := websocket.Upgrader{}
	done := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		socket, e := upgrader.Upgrade(w, q, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer socket.Close()
		for _, cmd := range []string{"aibot_upload_media_init", "aibot_upload_media_chunk", "aibot_upload_media_chunk", "aibot_upload_media_finish", "aibot_send_msg"} {
			var frame struct {
				Cmd           string
				Headers, Body obj
			}
			if e = socket.ReadJSON(&frame); e != nil || frame.Cmd != cmd {
				t.Errorf("expected %s, got %s", cmd, frame.Cmd)
				return
			}
			if cmd == "aibot_send_msg" && (frame.Body["chatid"] != "room" || frame.Body["msgtype"] != "file") {
				t.Error("bad target or type")
			}
			if e = socket.WriteJSON(obj{"headers": frame.Headers, "errcode": 0, "body": obj{"upload_id": "u", "media_id": "m"}}); e != nil {
				t.Error(e)
				return
			}
		}
		done <- true
	}))
	defer srv.Close()
	conn, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if e != nil {
		t.Fatal(e)
	}
	b := bot{ws: conn, quit: make(chan struct{})}
	defer b.close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if e = b.push(ctx, &sdk.Request{Method: "Send", Type: "file", Target: map[string]string{"chatid": "room"}, File: make([]byte, 512*1024+1), Filename: "report.txt"}); e != nil {
		t.Fatal(e)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("no receipt")
	}
}
