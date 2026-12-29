package core

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/url"
	"strings"
	"time"
	"unipush/sdk"
)

func (a *App) resources(c *gin.Context) {
	u := user(c)
	id := c.Param("id")
	kind := c.Param("resource")
	db := a.DB.Where("user_id=?", u.ID)
	if c.Request.Method == "GET" {
		switch kind {
		case "credentials":
			var rows []Credential
			db.Order("created_at desc").Find(&rows)
			c.JSON(200, rows)
		case "channels":
			var rows []Channel
			db.Order("created_at desc").Find(&rows)
			c.JSON(200, rows)
		case "keys":
			var rows []Key
			db.Order("created_at desc").Find(&rows)
			c.JSON(200, rows)
		case "messages":
			a.history(c, false)
		case "stats":
			a.stats(c, false)
		case "plugins":
			a.listPlugins(c)
		case "me":
			c.JSON(200, u)
		default:
			c.Status(404)
		}
		return
	}
	a.adminMu.Lock()
	defer a.adminMu.Unlock()
	if c.Request.Method == "DELETE" {
		var n int64
		var row any
		switch kind {
		case "credentials":
			a.DB.Model(&Channel{}).Where("credential_id=?", id).Count(&n)
			row = &Credential{}
		case "channels":
			a.DB.Model(&Key{}).Where("channels @> ?::jsonb", encode([]string{id})).Count(&n)
			row = &Channel{}
		case "keys":
			row = &Key{}
		default:
			bad(c, "资源不存在")
			return
		}
		if n > 0 {
			bad(c, "请先解除引用")
			return
		}
		var cr Credential
		if kind == "credentials" {
			a.DB.First(&cr, "id=? AND user_id=?", id, u.ID)
		}
		if db.Delete(row, "id=?", id).RowsAffected != 1 {
			bad(c, "资源不存在")
			return
		}
		if cr.PluginID != "" {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			a.plugins.Call(ctx, &sdk.Request{Plugin: cr.PluginID, CredentialId: id, Method: "Disconnect"})
		}
		ok(c)
		return
	}
	var v struct {
		ID, Name, PluginID, CredentialID string
		Secret, Target                   map[string]string
		Enabled, Rotate                  bool
		Rate                             int
		Channels                         []string
		Expires                          *time.Time
	}
	if !bind(c, &v) {
		return
	}
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" || len(v.Name) > 128 {
		bad(c, "请填写名称")
		return
	}
	switch kind {
	case "credentials":
		m, p, e := a.manifest(v.PluginID)
		if e != nil || !p.Enabled {
			bad(c, "插件不可用")
			return
		}
		var x Credential
		if v.ID != "" && db.First(&x, "id=? AND plugin_id=?", v.ID, m.ID).Error != nil {
			bad(c, "凭证不存在")
			return
		}
		if m.ID == "dingtalk-webhook" && strings.HasPrefix(v.Secret["token"], "https://") {
			u, e := url.Parse(v.Secret["token"])
			if e != nil || u.Host != "oapi.dingtalk.com" {
				bad(c, "Webhook 地址错误")
				return
			}
			v.Secret["token"] = u.Query().Get("access_token")
		}
		if e = m.Validate("credential", v.Secret); e != nil {
			bad(c, e.Error())
			return
		}
		x.UserID = u.ID
		x.PluginID = m.ID
		x.Name = v.Name
		x.Revision++
		x.Secret = a.seal(encode(v.Secret))
		if x.ID == "" {
			x.ID = randID()
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		r := a.plugins.Call(ctx, &sdk.Request{Plugin: m.ID, Method: "ValidateCredential", CredentialId: x.ID, Credential: v.Secret, Settings: decode(a.open(p.Config))})
		if r.ErrorCode != "" {
			bad(c, r.ErrorCode)
			return
		}
		if a.DB.Save(&x).Error != nil {
			bad(c, "无法保存")
			return
		}
		c.JSON(200, x)
	case "channels":
		var cr Credential
		var x Channel
		if a.DB.First(&cr, "user_id=? AND id=?", u.ID, v.CredentialID).Error != nil {
			bad(c, "无效凭证")
			return
		}
		m, p, e := a.manifest(cr.PluginID)
		if e != nil || !p.Enabled {
			bad(c, "插件不可用")
			return
		}
		if e = validateChannel(m, v.Target); e != nil {
			bad(c, e.Error())
			return
		}
		if v.ID != "" && db.First(&x, "id=?", v.ID).Error != nil {
			bad(c, "渠道不存在")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		result := a.plugins.Call(ctx, &sdk.Request{Method: "ValidateChannel", CredentialId: cr.ID, Plugin: m.ID, Credential: decode(a.open(cr.Secret)), Target: v.Target, Settings: decode(a.open(p.Config))})
		if result.ErrorCode != "" {
			bad(c, result.ErrorCode)
			return
		}
		x.UserID = u.ID
		x.PluginID = cr.PluginID
		x.CredentialID = cr.ID
		x.Name = v.Name
		x.Target = v.Target
		x.Enabled = v.Enabled
		x.Revision++
		if a.DB.Save(&x).Error != nil {
			bad(c, "无法保存")
			return
		}
		c.JSON(200, x)
	case "keys":
		if !validChannels(a.DB, u.ID, v.Channels) || v.Rate < 1 || v.Rate > a.settings().Rate {
			bad(c, "请选择有效渠道，限流不能超过平台上限")
			return
		}
		var x Key
		var plain string
		if v.ID != "" && db.First(&x, "id=?", v.ID).Error != nil {
			bad(c, "密钥不存在")
			return
		}
		if x.ID == "" || v.Rotate {
			plain = "up_live_" + randID() + randID()
			x.Hash = hash(plain)
			x.Prefix = plain[:16]
		}
		x.UserID = u.ID
		x.Name = v.Name
		x.Enabled = v.Enabled
		x.Rate = v.Rate
		x.Expires = v.Expires
		x.Channels = v.Channels
		if a.DB.Save(&x).Error != nil {
			bad(c, "无法保存")
			return
		}
		c.JSON(200, gin.H{"key": x, "secret": plain})
	default:
		c.Status(404)
	}
}
func (a *App) keyAuth(c *gin.Context) {
	var k Key
	var u User
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer up_live_") || a.DB.First(&k, "hash=? AND enabled AND (expires IS NULL OR expires>now())", hash(auth[7:])).Error != nil || a.DB.First(&u, "id=? AND NOT disabled", k.UserID).Error != nil {
		fail(c, 401, "无效或已过期的 Key")
		return
	}
	c.Set("key", k)
	c.Set("user", u)
	c.Next()
}
func key(c *gin.Context) Key { return c.MustGet("key").(Key) }
func (a *App) keyChannels(c *gin.Context) {
	var rows []Channel
	k := key(c)
	a.DB.Find(&rows, "user_id=? AND id IN ?", k.UserID, k.Channels)
	out := []gin.H{}
	for _, x := range rows {
		m, p, _ := a.manifest(x.PluginID)
		out = append(out, gin.H{"id": x.ID, "name": x.Name, "plugin": x.PluginID, "enabled": x.Enabled && p.Enabled, "messages": m.Messages})
	}
	c.JSON(200, out)
}

var limited = errors.New("超出发送额度")

func rate(t *gorm.DB, k Key, u User, s Setting) error {

	var n int64
	if e := t.Model(&Message{}).Where("key_id=? AND created_at>now()-interval '1 minute'", k.ID).Count(&n).Error; e != nil {
		return e
	}
	if n >= int64(min(k.Rate, s.Rate)) {
		return limited
	}
	if u.Quota > 0 {
		if e := t.Model(&Message{}).Where("user_id=? AND created_at>=current_date", u.ID).Count(&n).Error; e != nil {
			return e
		}
		if n >= int64(u.Quota) {
			return limited
		}
	}
	return nil
}
