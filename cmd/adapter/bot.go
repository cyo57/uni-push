package main

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"sync"
	"time"
	"unipush/sdk"
)

type bot struct {
	sync.Mutex
	ws         *websocket.Conn
	id, secret string
	quit       chan struct{}
}

func (b *bot) reset() {
	if b.ws != nil {
		b.ws.Close()
		b.ws = nil
		close(b.quit)
	}
}
func (b *bot) close() { b.Lock(); defer b.Unlock(); b.reset() }
func (b *bot) request(ctx context.Context, cmd string, body obj) (obj, error) {
	id := fmt.Sprint(time.Now().UnixNano())
	deadline, _ := ctx.Deadline()
	b.ws.SetWriteDeadline(deadline)
	b.ws.SetReadDeadline(deadline)
	if b.ws.WriteJSON(obj{"cmd": cmd, "headers": obj{"req_id": id}, "body": body}) != nil {
		b.reset()
		return nil, transient
	}
	for {
		var out struct {
			Headers struct {
				ID string `json:"req_id"`
			}
			Body    obj
			Errcode *int
		}
		if b.ws.ReadJSON(&out) != nil {
			b.reset()
			return nil, transient
		}
		if out.Headers.ID != id {
			continue
		}
		if out.Errcode == nil || *out.Errcode != 0 {
			return nil, rejected
		}
		return out.Body, nil
	}
}
func (b *bot) heartbeat(done chan struct{}) {
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			b.Lock()
			if b.ws == nil || done != b.quit {
				b.Unlock()
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			_, e := b.request(ctx, "ping", nil)
			cancel()
			if e != nil {
				b.reset()
			}
			b.Unlock()
		}
	}
}
func (b *bot) push(ctx context.Context, r *sdk.Request) error {
	b.Lock()
	defer b.Unlock()
	c := r.Credential
	if b.ws == nil || b.id != c["bot_id"] || b.secret != c["secret"] {
		b.reset()
		conn, _, e := websocket.DefaultDialer.DialContext(ctx, "wss://openws.work.weixin.qq.com", nil)
		if e != nil {
			return transient
		}
		b.ws = conn
		b.ws.SetReadLimit(2 << 20)
		b.quit = make(chan struct{})
		b.id = c["bot_id"]
		b.secret = c["secret"]
		if _, e = b.request(ctx, "aibot_subscribe", obj{"bot_id": b.id, "secret": b.secret}); e != nil {
			b.reset()
			return e
		}
		go b.heartbeat(b.quit)
	}
	if r.Method != "Send" {
		return nil
	}
	body := obj{"chatid": r.Target["chatid"]}
	switch r.Type {
	case "text", "markdown":
		body["msgtype"] = "markdown"
		body["markdown"] = obj{"content": full(r)}
	case "card":
		body["msgtype"] = "template_card"
		body["template_card"] = json.RawMessage(r.Card)
	case "image", "file":
		const size = 512 << 10
		init, e := b.request(ctx, "aibot_upload_media_init", obj{"type": r.Type, "filename": r.Filename, "total_size": len(r.File), "total_chunks": (len(r.File) + size - 1) / size, "md5": fmt.Sprintf("%x", md5.Sum(r.File))})
		if e != nil {
			return e
		}
		id := init["upload_id"]
		if id == nil {
			return rejected
		}
		for i := 0; i < len(r.File); i += size {
			_, e = b.request(ctx, "aibot_upload_media_chunk", obj{"upload_id": id, "chunk_index": i / size, "base64_data": base64.StdEncoding.EncodeToString(r.File[i:min(i+size, len(r.File))])})
			if e != nil {
				return e
			}
		}
		result, e := b.request(ctx, "aibot_upload_media_finish", obj{"upload_id": id})
		if e != nil {
			return e
		}
		body["msgtype"] = r.Type
		body[r.Type] = obj{"media_id": result["media_id"]}
	default:
		return rejected
	}
	_, e := b.request(ctx, "aibot_send_msg", body)
	return e
}
