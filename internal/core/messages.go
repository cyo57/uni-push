package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unipush/internal/plugin"
	"unipush/sdk"
)

func (a *App) upload(c *gin.Context) {
	k := key(c)
	if !a.allow("upload"+k.UserID, 10) || !a.allow("uploadIP"+c.ClientIP(), 60) {
		fail(c, 429, "上传过于频繁")
		return
	}
	f, h, e := c.Request.FormFile("file")
	if e != nil || h.Size > 20<<20 || h.Size == 0 {
		bad(c, "请上传 20 MB 内的非空文件")
		return
	}
	defer f.Close()
	x := File{Row: Row{ID: randID()}, UserID: k.UserID, KeyID: k.ID, Name: filepath.Base(h.Filename), Size: h.Size}
	if strings.ContainsAny(x.Name, "\r\n") || len(x.Name) > 256 {
		bad(c, "文件名无效")
		return
	}
	path := "data/uploads/" + x.ID
	dst, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		bad(c, "无法存储附件")
		return
	}
	_, e = io.Copy(dst, f)
	err := dst.Close()
	if e != nil || err != nil || a.DB.Create(&x).Error != nil {
		os.Remove(path)
		bad(c, "保存附件失败")
		return
	}
	c.JSON(201, gin.H{"file_id": x.ID, "size": x.Size})
}
func (a *App) submit(c *gin.Context) {
	var v Payload
	if !bind(c, &v) {
		return
	}
	k := key(c)
	u := user(c)
	if v.Type == "" {
		v.Type = "text"
	}
	switch v.Type {
	case "text", "markdown":
		if strings.TrimSpace(v.Content) == "" {
			bad(c, "缺少正文")
			return
		}
	case "image", "file":
		if v.Type == "image" && v.ImageURL != "" {
			uri, e := url.Parse(v.ImageURL)
			if e != nil || uri.Scheme != "https" || uri.Host == "" || v.FileID != "" || strings.ContainsAny(v.ImageURL, "()") {
				bad(c, "请提供有效的 HTTPS 图片链接")
				return
			}
			break
		}
		var f File
		if a.DB.First(&f, "id=? AND key_id=? AND user_id=? AND created_at>now()-interval '24 hours'", v.FileID, k.ID, u.ID).Error != nil {
			bad(c, "附件无效")
			return
		}
		if v.Type == "image" {
			img, e := os.Open("data/uploads/" + f.ID)
			if e != nil {
				bad(c, "附件不可用")
				return
			}
			defer img.Close()
			b := make([]byte, 512)
			n, _ := img.Read(b)
			if !slices.Contains([]string{"image/jpeg", "image/png", "image/gif"}, http.DetectContentType(b[:n])) {
				bad(c, "图片格式无效")
				return
			}
		}
	case "card":
		if len(v.Cards) == 0 {
			bad(c, "缺少卡片")
			return
		}
		for _, raw := range v.Cards {
			var obj map[string]any
			if json.Unmarshal(raw, &obj) != nil || len(obj) == 0 {
				bad(c, "卡片格式无效")
				return
			}
		}
	default:
		bad(c, "不支持的消息类型")
		return
	}
	if v.Type != "file" && v.Type != "image" {
		v.FileID = ""
	}
	if v.Channels == nil {
		v.Channels = k.Channels
	}
	for _, id := range v.Channels {
		if !slices.Contains(k.Channels, id) {
			fail(c, 403, "无权使用该渠道")
			return
		}
	}
	if !validChannels(a.DB, u.ID, v.Channels) {
		bad(c, "指定渠道无效或重复")
		return
	}
	idem := c.GetHeader("Idempotency-Key")
	if len(idem) > 128 {
		bad(c, "幂等标识过长")
		return
	}
	s := a.settings()
	x := Message{UserID: u.ID, KeyID: k.ID, KeyName: k.Name, Body: v, Idem: idem, Checksum: hash(encode(v))}
	var conflict = errors.New("幂等键冲突")
	e := a.DB.Transaction(func(t *gorm.DB) error {
		if e := t.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", u.ID).Error; e != nil {
			return e
		}
		if idem != "" {
			var old Message
			if t.First(&old, "key_id=? AND idem=? AND created_at>now()-interval '24 hours'", k.ID, idem).Error == nil {
				if old.Checksum != x.Checksum {
					return conflict
				}
				x = old
				return nil
			}
		}
		if e := rate(t, k, u, s); e != nil {
			return e
		}
		if e := t.Create(&x).Error; e != nil {
			return e
		}
		var chs []Channel
		if e := t.Find(&chs, "user_id=? AND id IN ?", u.ID, v.Channels).Error; e != nil || len(chs) != len(v.Channels) {
			return errors.New("渠道变更")
		}
		for _, ch := range chs {
			var cr Credential
			if e := t.First(&cr, "id=? AND user_id=?", ch.CredentialID, u.ID).Error; e != nil {
				return e
			}
			var p Plugin
			var version Version
			if e := t.First(&p, "id=? AND NOT removed", ch.PluginID).Error; e != nil {
				return e
			}
			if e := t.First(&version, "id=?", p.Active).Error; e != nil {
				return e
			}
			m, e := plugin.Parse([]byte(version.Manifest))
			if e != nil {
				return e
			}
			d := Delivery{MessageID: x.ID, ChannelID: ch.ID, Channel: ch.Name, Revision: ch.Revision, CredentialRevision: cr.Revision, Next: time.Now(), Status: "queued"}
			switch {
			case !ch.Enabled || !p.Enabled:
				d.ErrorCode = "CHANNEL_DISABLED"
			case v.Type == "image" && ((v.ImageURL != "") != (m.ID == "dingtalk-webhook")):
				d.ErrorCode = "UNSUPPORTED_IMAGE_SOURCE"
			case !slices.Contains(m.Messages, v.Type):
				d.ErrorCode = "UNSUPPORTED_MESSAGE_TYPE"
			case v.Type == "card" && v.Cards[m.ID] == nil:
				d.ErrorCode = "MISSING_CARD"
			}
			if d.ErrorCode != "" {
				d.Status = "failed"
			}
			if e := t.Create(&d).Error; e != nil {
				return e
			}
		}
		return nil
	})
	if e == limited {
		fail(c, 429, e.Error())
		return
	}
	if e == conflict {
		fail(c, 409, e.Error())
		return
	}
	if e != nil {
		fail(c, 500, "消息入库失败")
		return
	}
	c.JSON(202, a.summary(x, false))
}
func (a *App) summary(x Message, body bool) gin.H {
	var ds []Delivery
	a.DB.Order("created_at").Find(&ds, "message_id=?", x.ID)
	return summarize(x, body, ds)
}
func summarize(x Message, body bool, ds []Delivery) gin.H {
	n, f, q := 0, 0, 0
	for _, d := range ds {
		switch d.Status {
		case "success":
			n++
		case "failed", "expired":
			f++
		case "queued":
			q++
		}
	}
	state := "processing"
	switch {
	case n == len(ds):
		state = "success"
	case f == len(ds):
		state = "failed"
	case f+n == len(ds):
		state = "partial_success"
	case q+f == len(ds):
		state = "queued"
	}
	h := gin.H{"message_id": x.ID, "status": state, "total": len(ds), "failed": f, "success": n, "queued": q, "deliveries": ds, "key": x.KeyName, "created": x.CreatedAt, "type": x.Body.Type}
	if body {
		h["body"] = x.Body
	} else {
		delete(h, "key")
	}
	return h
}
func (a *App) result(c *gin.Context) {
	var x Message
	if a.DB.First(&x, "id=? AND key_id=? AND user_id=?", c.Param("id"), key(c).ID, user(c).ID).Error != nil {
		fail(c, 404, "消息不存在")
		return
	}
	c.JSON(200, a.summary(x, false))
}
func (a *App) history(c *gin.Context, admin bool) {
	var rows []Message
	db := a.DB.Order("created_at desc")
	if !admin {
		db = db.Where("user_id=?", user(c).ID)
	}
	if id := c.Query("channel"); id != "" {
		db = db.Where("id IN (SELECT message_id FROM deliveries WHERE channel_id=?)", id)
	}
	if q := c.Query("q"); q != "" && !admin {
		db = db.Where("body->>'title' ILIKE ? OR body->>'content' ILIKE ?", "%"+q+"%", "%"+q+"%")
	}
	if id := c.Query("before"); id != "" {
		db = db.Where("created_at<?", id)
	}
	if status := c.Query("status"); status != "" {
		if slices.Contains([]string{"paused", "expired", "retrying"}, status) {
			db = db.Where("id IN (SELECT message_id FROM deliveries WHERE status=?)", status)
		} else {
			db = db.Where(`id IN (SELECT message_id FROM deliveries GROUP BY message_id HAVING CASE
 WHEN bool_and(status='success') THEN 'success'
 WHEN bool_and(status IN ('failed','expired')) THEN 'failed'
 WHEN bool_and(status IN ('success','failed','expired')) THEN 'partial_success'
 WHEN bool_and(status IN ('queued','failed','expired')) THEN 'queued'
 ELSE 'processing' END=?)`, status)
		}
	}
	if e := db.Limit(50).Find(&rows).Error; e != nil {
		bad(c, "无效查询")
		return
	}
	out := []gin.H{}
	var messageIDs []string
	for _, m := range rows {
		messageIDs = append(messageIDs, m.ID)
	}
	var deliveries []Delivery
	if len(messageIDs) > 0 {
		a.DB.Order("created_at").Find(&deliveries, "message_id IN ?", messageIDs)
	}
	byMessage := map[string][]Delivery{}
	for _, d := range deliveries {
		byMessage[d.MessageID] = append(byMessage[d.MessageID], d)
	}
	for _, r := range rows {
		h := summarize(r, !admin, byMessage[r.ID])
		if admin {
			h["key"] = r.KeyName
		}
		out = append(out, h)
	}
	var ids []string
	for _, h := range out {
		for _, d := range h["deliveries"].([]Delivery) {
			ids = append(ids, d.ID)
		}
	}
	var attempts []Attempt
	if len(ids) > 0 {
		a.DB.Order("created_at").Find(&attempts, "delivery_id IN ?", ids)
	}
	byID := map[string][]Attempt{}
	for _, at := range attempts {
		byID[at.DeliveryID] = append(byID[at.DeliveryID], at)
	}
	for _, h := range out {
		history := map[string][]Attempt{}
		for _, d := range h["deliveries"].([]Delivery) {
			history[d.ID] = byID[d.ID]
		}
		h["history"] = history
	}
	c.JSON(200, out)
}
func (a *App) stats(c *gin.Context, admin bool) {
	scope := ""
	args := []any{}
	if !admin {
		scope = " WHERE user_id = ?"
		args = append(args, user(c).ID)
	}
	var days []struct {
		Day                    string
		Total, Success, Failed int
	}
	a.DB.Raw("SELECT to_char(day,'MM-DD') AS day,count(d.id) total,count(d.id) FILTER (WHERE status='success') success,count(d.id) FILTER (WHERE status IN ('failed','expired')) failed FROM generate_series(current_date-6,current_date, interval '1 day') day LEFT JOIN deliveries d ON d.created_at>=day AND d.created_at<day+interval '1 day' AND message_id IN (SELECT id FROM messages"+scope+") GROUP BY day ORDER BY day", args...).Scan(&days)
	var breakdown []struct {
		Name  string
		Total int64
	}
	a.DB.Raw(`SELECT d.channel AS name,count(*) AS total FROM deliveries d WHERE d.created_at>=current_date-6 AND message_id IN (SELECT id FROM messages`+scope+`) GROUP BY d.channel_id,d.channel ORDER BY total DESC`, args...).Scan(&breakdown)
	h := gin.H{"days": days, "breakdown": breakdown}
	for _, table := range []string{"channels", "keys", "messages", "users", "deliveries"} {
		var n int64
		t := a.DB.Table(table)
		if table == "users" {
			if !admin {
				continue
			}
		} else if table == "deliveries" {
			t = t.Where("status in ('queued','processing','retrying','paused') AND message_id IN (SELECT id FROM messages"+scope+")", args...)
		} else if !admin {
			t = t.Where("user_id=?", user(c).ID)
		}
		t.Count(&n)
		h[table] = n
	}
	c.JSON(200, h)
}
func (a *App) job(ctx context.Context) bool {
	var d Delivery
	e := a.DB.Raw(`UPDATE deliveries SET status='processing',next=now()+interval '100 seconds',attempts=attempts+1
 WHERE id=(SELECT id FROM deliveries WHERE status in ('queued','retrying','processing','paused') AND next<=now() ORDER BY next FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *`).Scan(&d).Error
	if e != nil || d.ID == "" {
		return false
	}
	start := time.Now()
	result := a.deliver(ctx, d)
	elapsed := time.Since(start).Milliseconds()
	if result.ErrorCode != "" {
		var pluginID string
		a.DB.Model(&Channel{}).Where("id=?", d.ChannelID).Pluck("plugin_id", &pluginID)
		if pluginID != "" && result.ErrorCode != "PLUGIN_DISABLED" {
			a.event(pluginID, "投递 "+d.ID+" · "+result.ErrorCode)
		}
	}
	state := "success"
	next := time.Now()
	attempts := d.Attempts
	switch {
	case result.ErrorCode == "EXPIRED":
		state = "expired"
	case result.ErrorCode == "PLUGIN_DISABLED":
		state = "paused"
		next = next.Add(10 * time.Second)
		attempts--
	case result.Retryable && d.Attempts <= 3:
		state = "retrying"
		next = next.Add(time.Duration([]int{0, 10, 60, 300}[d.Attempts]+rand.IntN(4)) * time.Second)
	case result.ErrorCode != "":
		state = "failed"
	}
	a.DB.Transaction(func(t *gorm.DB) error {
		q := t.Model(&Delivery{}).Where("id=? AND attempts=?", d.ID, d.Attempts).Updates(map[string]any{"attempts": attempts, "status": state, "duration": elapsed, "error_code": result.ErrorCode, "next": next})
		if q.Error != nil || q.RowsAffected == 0 || state == "paused" {
			return q.Error
		}
		return t.Create(&Attempt{DeliveryID: d.ID, Code: result.ErrorCode, Duration: elapsed}).Error
	})
	return true
}
func (a *App) deliver(ctx context.Context, d Delivery) *sdk.Result {
	var x Message
	var ch Channel
	var cr Credential
	var u User
	var k Key
	if time.Since(d.CreatedAt) > 24*time.Hour {
		return &sdk.Result{ErrorCode: "EXPIRED"}
	}
	if a.DB.First(&x, "id=?", d.MessageID).Error != nil || a.DB.First(&u, "id=? AND NOT disabled", x.UserID).Error != nil ||
		a.DB.First(&ch, "id=? AND user_id=? AND enabled", d.ChannelID, x.UserID).Error != nil || ch.Revision != d.Revision ||
		a.DB.First(&cr, "id=? AND user_id=?", ch.CredentialID, x.UserID).Error != nil || cr.Revision != d.CredentialRevision {
		return &sdk.Result{ErrorCode: "TARGET_CHANGED"}
	}
	if x.KeyID != "console-"+x.UserID && (a.DB.First(&k, "id=? AND user_id=? AND enabled AND (expires IS NULL OR expires>now())", x.KeyID, x.UserID).Error != nil || !slices.Contains(k.Channels, ch.ID)) {
		return &sdk.Result{ErrorCode: "KEY_REVOKED"}
	}
	_, p, _ := a.manifest(ch.PluginID)
	v := x.Body
	r := &sdk.Request{Method: "Send", Plugin: ch.PluginID, CredentialId: cr.ID, Credential: decode(a.open(cr.Secret)), Target: ch.Target, Type: v.Type, Title: v.Title, Content: v.Content, Card: string(v.Cards[ch.PluginID]), DeliveryId: d.ID, Settings: decode(a.open(p.Config))}
	if v.Type == "image" && v.ImageURL != "" {
		r.Content = "![](" + v.ImageURL + ")"
	}
	timeout := 10 * time.Second
	if v.FileID != "" {
		var f File
		if a.DB.First(&f, "id=? AND key_id=?", v.FileID, x.KeyID).Error != nil {
			return &sdk.Result{ErrorCode: "FILE_MISSING"}
		}
		b, e := os.ReadFile("data/uploads/" + f.ID)
		if e != nil {
			return &sdk.Result{ErrorCode: "FILE_MISSING"}
		}
		r.File = b
		r.Filename = f.Name
		timeout = time.Minute
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return a.plugins.Call(timeoutCtx, r)
}
func (a *App) clean() {
	a.DB.Delete(&Session{}, "expires<now()")
	a.DB.Delete(&Verification{}, "expires<now()")
	var files []File
	a.DB.Find(&files, "created_at<now()-interval '24 hours' AND NOT EXISTS (SELECT 1 FROM messages m JOIN deliveries d ON d.message_id=m.id WHERE m.body->>'file_id'=files.id AND d.status NOT IN ('failed','success','expired'))")
	for _, f := range files {
		os.Remove("data/uploads/" + f.ID)
		a.DB.Delete(&f)
	}
	cutoff := time.Now().AddDate(0, 0, -max(a.settings().Retention, 1))
	a.DB.Delete(&PluginEvent{}, "created_at<?", cutoff)
	a.DB.Transaction(func(t *gorm.DB) error {
		if e := t.Delete(&Attempt{}, "delivery_id in (select id from deliveries where created_at<?)", cutoff).Error; e != nil {
			return e
		}
		if e := t.Delete(&Delivery{}, "created_at<?", cutoff).Error; e != nil {
			return e
		}
		return t.Delete(&Message{}, "created_at<?", cutoff).Error
	})
}
func (a *App) Work(ctx context.Context) {
	n, _ := strconv.Atoi(os.Getenv("WORKER_CONCURRENCY"))
	if n < 1 {
		n = 16
	}
	var workers sync.WaitGroup
	for i := 0; i < min(64, n); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for ctx.Err() == nil {
				if !a.job(ctx) {
					time.Sleep(500 * time.Millisecond)
				}
			}
		}()
	}
	workers.Add(1)
	go func() { defer workers.Done(); a.plugins.Watch(ctx, 10*time.Second, a.event) }()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	a.clean()
	for {
		select {
		case <-ctx.Done():
			workers.Wait()
			a.plugins.Close()
			return
		case now := <-tick.C:
			prefix := fmt.Sprintf("%d:", now.Unix()/60)
			a.limiter.Range(func(k, v any) bool {
				if !strings.HasPrefix(k.(string), prefix) {
					a.limiter.Delete(k)
				}
				return true
			})
			if now.Minute() == 0 {
				a.clean()
			}
		}
	}
}
