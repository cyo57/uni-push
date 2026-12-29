package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"unipush/sdk"
)

func TestBotResubscribesAfterDisconnect(t *testing.T) {
	var subscriptions atomic.Int32
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		socket, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer socket.Close()
		for _, cmd := range []string{"aibot_subscribe", "aibot_send_msg"} {
			var frame struct {
				Cmd           string
				Headers, Body obj
			}
			if err := socket.ReadJSON(&frame); err != nil || cmd != frame.Cmd {
				t.Errorf("expected %s, got %s", cmd, frame.Cmd)
				return
			}
			if cmd == "aibot_subscribe" {
				subscriptions.Add(1)
			}
			if err := socket.WriteJSON(obj{"headers": frame.Headers, "errcode": 0}); err != nil {
				t.Error(err)
				return
			}
		}
		// The provider drops the connection just after acknowledging the send.
	}))
	defer server.Close()
	original := websocket.DefaultDialer
	websocket.DefaultDialer = &websocket.Dialer{NetDialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	defer func() { websocket.DefaultDialer = original }()
	b := &bot{}
	defer b.close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	r := &sdk.Request{Method: "Send", Type: "text", Content: "test", Credential: map[string]string{"bot_id": "mock", "secret": "fake"}, Target: map[string]string{"chatid": "room"}}
	if err := b.push(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := b.push(ctx, r); err != transient {
		t.Fatal("connection loss should be retryable")
	}
	if err := b.push(ctx, r); err != nil || subscriptions.Load() != 2 {
		t.Fatal("failed to subscribe on retry", err)
	}
}
