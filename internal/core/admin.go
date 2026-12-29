package core

import (
	"context"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unipush/internal/plugin"
	"unipush/sdk"
)

func (a *App) event(id, detail string) { a.DB.Create(&PluginEvent{PluginID: id, Detail: detail}) }
func (a *App) version(id string) (sdk.Manifest, Version, error) {
	var v Version
	if e := a.DB.First(&v, "id=?", id).Error; e != nil {
		return sdk.Manifest{}, v, e
	}
	m, e := plugin.Parse([]byte(v.Manifest))
	return m, v, e
}
func (a *App) manifest(id string) (sdk.Manifest, Plugin, error) {
	var p Plugin
	if e := a.DB.First(&p, "id=? AND NOT removed", id).Error; e != nil {
		return sdk.Manifest{}, p, e
	}
	m, _, e := a.version(p.Active)
	return m, p, e
}
func (a *App) loadPlugins() error {
	files, e := filepath.Glob("plugins/*.yaml")
	if e != nil {
		return e
	}
	for _, f := range files {
		b, e := os.ReadFile(f)
		if e != nil {
			return e
		}
		m, e := plugin.Parse(b)
		if e != nil {
			return e
		}
		var count int64
		a.DB.Model(&Plugin{}).Where("id=?", m.ID).Count(&count)
		if count > 0 {
			// Keep subsequent operator installs intact while refreshing the bundled definition on image upgrades.
			if e := a.DB.Model(&Version{}).Where("plugin_id=? AND path=? AND version=?", m.ID, "bin/adapter", m.Version).Update("manifest", string(b)).Error; e != nil {
				return e
			}
			continue
		}
		v := Version{PluginID: m.ID, Manifest: string(b), Path: "bin/adapter", Version: m.Version}
		e = a.DB.Transaction(func(t *gorm.DB) error {
			if e := t.Create(&v).Error; e != nil {
				return e
			}
			return t.Create(&Plugin{Row: Row{ID: m.ID}, Active: v.ID, Enabled: true}).Error
		})
		if e != nil {
			return e
		}
	}
	var rows []Plugin
	if e = a.DB.Find(&rows, "enabled AND NOT removed").Error; e != nil {
		return e
	}
	for _, p := range rows {
		m, v, e := a.version(p.Active)
		if e != nil {
			return e
		}
		if e = a.plugins.Swap(p.ID, plugin.New(m, v.Path)); e != nil {
			a.event(p.ID, "初始化失败，自动重试中")
			a.plugins.Lock()
			a.plugins.Live[p.ID] = plugin.New(m, v.Path)
			a.plugins.Unlock()
		}
	}
	return nil
}
func (a *App) listPlugins(c *gin.Context) {
	var rows []Plugin
	out := []gin.H{}
	if user(c).Admin {
		a.DB.Order("id").Find(&rows)
	} else {
		a.DB.Order("id").Find(&rows, "NOT removed")
	}
	for _, p := range rows {
		m, _, e := a.version(p.Active)
		if e != nil {
			continue
		}
		item := gin.H{"info": m, "enabled": p.Enabled}
		if user(c).Admin {
			var n int64
			a.DB.Model(&Channel{}).Where("plugin_id=?", p.ID).Count(&n)
			item["removed"] = p.Removed
			item["count"] = n
			var versions []Version
			a.DB.Order("created_at desc").Find(&versions, "plugin_id=?", p.ID)
			item["versions"] = versions
			item["active"] = p.Active
			var events []PluginEvent
			a.DB.Order("created_at desc").Limit(40).Find(&events, "plugin_id=?", p.ID)
			item["events"] = events
			item["rollback"] = p.Previous != ""
			item["healthy"] = false
			if p.Enabled {
				ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
				item["healthy"] = a.plugins.Call(ctx, &sdk.Request{Plugin: p.ID, Method: "Health"}).ErrorCode == ""
				cancel()
			}
		}
		out = append(out, item)
	}
	c.JSON(200, out)
}
func (a *App) activate(p Plugin, v Version, m sdk.Manifest) error {
	var creds []Credential
	var chs []Channel
	a.DB.Where("plugin_id=?", p.ID).Find(&creds)
	a.DB.Where("plugin_id=?", p.ID).Find(&chs)
	for _, x := range creds {
		if m.Validate("credential", decode(a.open(x.Secret))) != nil {
			return errors.New("现有凭证不兼容")
		}
	}
	for _, x := range chs {
		if m.Validate("target", x.Target) != nil {
			return errors.New("现有渠道不兼容")
		}
	}
	if m.Validate("settings", decode(a.open(p.Config))) != nil {
		return errors.New("请先配置插件参数")
	}
	oldID, wasEnabled := p.Active, p.Enabled
	if e := a.plugins.Swap(p.ID, plugin.New(m, v.Path)); e != nil {
		return e
	}
	if p.Active != v.ID {
		p.Previous = p.Active
		p.Active = v.ID
	}
	p.Enabled = true
	p.Removed = false
	if e := a.DB.Save(&p).Error; e != nil {
		a.plugins.Swap(p.ID, nil)
		if wasEnabled {
			if m, v, err := a.version(oldID); err == nil {
				a.plugins.Swap(p.ID, plugin.New(m, v.Path))
			}
		}
		return errors.New("插件状态保存失败")
	}
	return nil
}
func (a *App) pluginAction(c *gin.Context) {
	a.adminMu.Lock()
	defer a.adminMu.Unlock()
	id := c.Param("id")
	op := c.Param("op")
	var p Plugin
	if op == "install" {
		f, _, e := c.Request.FormFile("package")
		if e != nil {
			bad(c, "缺少插件包")
			return
		}
		defer f.Close()
		b, e := io.ReadAll(f)
		if e != nil {
			bad(c, "读取插件包失败")
			return
		}
		m, raw, path, e := plugin.Unpack(b, strings.TrimSpace(c.PostForm("signature")), os.Getenv("PLUGIN_PUBLIC_KEY"), "data/plugins")
		if e != nil {
			bad(c, e.Error())
			return
		}
		c.Set("target", m.ID+" v"+m.Version)
		c.Set("plugin", m.ID)
		p.ID = m.ID
		a.DB.First(&p, "id=?", m.ID)
		v := Version{PluginID: m.ID, Manifest: string(raw), Path: path, Version: m.Version}
		if a.DB.Create(&v).Error != nil {
			bad(c, "保存失败")
			return
		}
		if (len(m.Settings) > 0 || m.Schemas["settings"] != nil) && p.Active == "" {
			p.Active = v.ID
			if a.DB.Create(&p).Error != nil {
				bad(c, "安装失败")
				return
			}
		} else if e = a.activate(p, v, m); e != nil {
			bad(c, e.Error())
			return
		}
		ok(c)
		return
	}
	c.Set("target", id)
	c.Set("plugin", id)
	if a.DB.First(&p, "id=?", id).Error != nil {
		bad(c, "插件不存在")
		return
	}
	switch op {
	case "disable", "remove":
		if op == "remove" {
			var n int64
			a.DB.Model(&Credential{}).Where("plugin_id=?", id).Count(&n)
			if n > 0 {
				bad(c, "请先删除关联的渠道和凭证")
				return
			}
			p.Removed = true
		}
		a.plugins.Swap(id, nil)
		p.Enabled = false
		if a.DB.Save(&p).Error != nil {
			bad(c, "保存失败")
			return
		}
	case "enable", "rollback", "settings":
		next := p.Active
		if op == "rollback" {
			next = p.Previous
		}
		m, v, e := a.version(next)
		if e != nil {
			bad(c, "版本不可用")
			return
		}
		if op == "settings" {
			var cfg map[string]string
			if !bind(c, &cfg) {
				return
			}
			if e = m.Validate("settings", cfg); e != nil {
				bad(c, e.Error())
				return
			}
			p.Config = a.seal(encode(cfg))
		}
		if e = a.activate(p, v, m); e != nil {
			bad(c, e.Error())
			return
		}
	default:
		bad(c, "操作无效")
		return
	}
	ok(c)
}
func (a *App) admin(c *gin.Context) {
	s := a.settings()
	switch c.Param("resource") {
	case "settings":
		if c.Request.Method == "GET" {
			c.JSON(200, s)
			return
		}
		var x struct {
			Setting
			Secret string
			Test   bool
		}
		if !bind(c, &x) {
			return
		}
		x.ID = "main"
		x.Password = s.Password
		if x.Secret != "" {
			x.Password = a.seal(x.Secret)
		}
		c.Set("target", fmt.Sprintf("注册=%t, 单 Key 限额=%d, 日志天数=%d, 测试邮件=%t", x.Registration, x.Rate, x.Retention, x.Test))
		if x.Test {
			if a.send(x.Setting, user(c).Email, "UniPush 测试", "邮件服务正常") != nil {
				bad(c, "SMTP 连接或发送失败")
				return
			}
			ok(c)
			return
		}
		if x.Registration && (x.Host == "" || x.From == "") || x.Rate < 1 || x.Retention < 1 || x.Retention > 3650 || x.URL == "" {
			bad(c, "请检查 SMTP、站点地址与限流配置")
			return
		}
		if a.DB.Save(&x.Setting).Error != nil {
			bad(c, "保存失败")
			return
		}
		ok(c)
	case "users":
		if c.Request.Method == "GET" {
			var rows []struct {
				User
				Messages, Today, Channels int64
			}
			a.DB.Raw(`SELECT u.*, (SELECT count(*) FROM messages m WHERE m.user_id=u.id) messages,
 (SELECT count(*) FROM messages m WHERE m.user_id=u.id AND m.created_at>=current_date) today,
 (SELECT count(*) FROM channels c WHERE c.user_id=u.id) channels FROM users u ORDER BY u.created_at DESC`).Scan(&rows)
			c.JSON(200, rows)
			return
		}
		var x User
		if !bind(c, &x) {
			return
		}
		c.Set("target", fmt.Sprintf("%s 禁用=%t 日额度=%d", x.ID, x.Disabled, x.Quota))
		if x.Quota < 0 || a.DB.Model(&User{}).Where("id=? AND NOT admin", x.ID).Updates(map[string]any{"disabled": x.Disabled, "quota": x.Quota}).RowsAffected == 0 {
			bad(c, "无法修改")
			return
		}
		if x.Disabled {
			a.DB.Delete(&Session{}, "user_id=?", x.ID)
		}
		ok(c)
	case "audit":
		var rows []Audit
		a.DB.Order("created_at desc").Limit(200).Find(&rows)
		c.JSON(200, rows)
	case "monitor":
		a.history(c, true)
	case "stats":
		a.stats(c, true)
	default:
		c.Status(404)
	}
}
func (a *App) registerAdmin(r *gin.RouterGroup) {
	r.Use(a.session, func(c *gin.Context) {
		if !user(c).Admin {
			fail(c, 403, "需要管理员权限")
			return
		}
		c.Next()
		if id := c.GetString("plugin"); id != "" {
			a.event(id, fmt.Sprintf("%s · %s · HTTP %d", c.Param("op"), c.GetString("target"), c.Writer.Status()))
		}
		if c.Request.Method != "GET" {
			a.DB.Create(&Audit{Actor: user(c).Email, Action: c.Request.URL.Path, Target: c.GetString("target"), IP: c.ClientIP(), Result: fmt.Sprint(c.Writer.Status())})
		}
	})
	r.GET("/:resource", a.admin)
	r.POST("/:resource", a.admin)
	r.POST("/plugins/:id/:op", a.pluginAction)
}
func validateChannel(m sdk.Manifest, t map[string]string) error {
	if e := m.Validate("target", t); e != nil {
		return e
	}
	for _, v := range t {
		if len(v) > 512 {
			return errors.New("接收目标过长")
		}
	}
	return nil
}
func validChannels(db *gorm.DB, id string, ids []string) bool {
	if len(ids) < 1 || len(ids) > 100 {
		return false
	}
	var n int64
	db.Model(&Channel{}).Where("user_id=? AND id IN ?", id, ids).Count(&n)
	return n == int64(len(ids)) && !slices.Contains(ids, "")
}
