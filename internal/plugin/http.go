package plugin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unipush/sdk"
)

var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DialContext: publicDial}}

func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil {
		return nil, e
	}
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil, e
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if ip.Is4() {
			v := ip.As4()
			if v[0] == 100 && v[1] >= 64 && v[1] <= 127 || v[0] == 198 && (v[1] == 18 || v[1] == 19) {
				continue
			}
		}
		c, e := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
	}
	return nil, errors.New("unreachable or private network")
}

var token = regexp.MustCompile(`\{\{(credential|target|settings|message)\.([a-zA-Z0-9_]+)\}\}`)

func render(h sdk.HTTP, r *sdk.Request) (string, []byte, http.Header, error) {
	vars := map[string]map[string]string{"credential": r.Credential, "target": r.Target, "settings": r.Settings, "message": {"title": r.Title, "content": r.Content, "full": strings.TrimSpace(r.Title + "\n" + r.Content), "card": r.Card}}
	sub := func(s string, escape bool) string {
		return token.ReplaceAllStringFunc(s, func(k string) string {
			m := token.FindStringSubmatch(k)
			v := vars[m[1]][m[2]]
			if escape {
				return url.QueryEscape(v)
			}
			return v
		})
	}
	var tree any
	if err := json.Unmarshal([]byte(h.Bodies[r.Type]), &tree); err != nil {
		return "", nil, nil, err
	}
	var fill func(any) any
	fill = func(v any) any {
		switch t := v.(type) {
		case string:
			if t == "{{message.card}}" {
				return json.RawMessage(r.Card)
			}
			return sub(t, false)
		case []any:
			for i, x := range t {
				t[i] = fill(x)
			}
		case map[string]any:
			for k, x := range t {
				t[k] = fill(x)
			}
		}
		return v
	}
	data, e := json.Marshal(fill(tree))
	head := http.Header{}
	for k, v := range h.Headers {
		head.Set(k, sub(v, false))
	}
	head.Set("Content-Type", "application/json")
	endpoint := sub(h.URL, true)
	if h.Sign == "dingtalk" && r.Credential["secret"] != "" {
		secret := r.Credential["secret"]
		ts := fmt.Sprint(time.Now().UnixMilli())
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + "\n" + secret))
		endpoint += "&timestamp=" + ts + "&sign=" + url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	}
	return endpoint, data, head, e
}
func sendHTTP(ctx context.Context, h sdk.HTTP, r *sdk.Request) *sdk.Result {
	if r.Method != "Send" {
		return &sdk.Result{Protocol: "1"}
	}
	endpoint, data, head, e := render(h, r)
	if e != nil {
		return &sdk.Result{ErrorCode: "BAD_TEMPLATE"}
	}
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(data))
	if e != nil {
		return &sdk.Result{ErrorCode: "BAD_URL"}
	}
	req.Header = head
	sender := client
	if proxy := os.Getenv("PLUGIN_HTTPS_PROXY"); proxy != "" && req.URL.Host == "oapi.dingtalk.com" {
		u, err := url.Parse(proxy)
		if err != nil {
			return &sdk.Result{ErrorCode: "PROXY_CONFIG"}
		}
		sender = &http.Client{CheckRedirect: client.CheckRedirect, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
	}
	res, e := sender.Do(req)
	if e != nil {
		return &sdk.Result{ErrorCode: "NETWORK", Retryable: true}
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return &sdk.Result{ErrorCode: fmt.Sprintf("HTTP_%d", res.StatusCode), Retryable: res.StatusCode >= 500 || res.StatusCode == 429}
	}
	if h.Success != "" {
		var b map[string]any
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&b) != nil || b[h.Success] != float64(0) {
			return &sdk.Result{ErrorCode: "PROVIDER_REJECTED"}
		}
	}
	return &sdk.Result{}
}
