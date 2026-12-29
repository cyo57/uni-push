package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	smtp "github.com/wneessen/go-mail"
	"gorm.io/gorm"
	"net/http"
	"net/mail"
	"strings"
	"sync/atomic"
	"time"
)

func bad(c *gin.Context, s string)              { c.AbortWithStatusJSON(400, gin.H{"error": s}) }
func fail(c *gin.Context, status int, s string) { c.AbortWithStatusJSON(status, gin.H{"error": s}) }
func ok(c *gin.Context)                         { c.JSON(200, gin.H{"ok": true}) }
func bind(c *gin.Context, v any) bool {
	if c.ShouldBindJSON(v) != nil {
		bad(c, "请求格式有误")
		return false
	}
	return true
}
func user(c *gin.Context) User { return c.MustGet("user").(User) }
func (a *App) allow(id string, n int64) bool {
	key := fmt.Sprintf("%d:%s", time.Now().Unix()/60, id)
	v, _ := a.limiter.LoadOrStore(key, &atomic.Int64{})
	return v.(*atomic.Int64).Add(1) <= n
}
func (a *App) session(c *gin.Context) {
	t, _ := c.Cookie("session")
	var s Session
	var u User
	if t == "" || a.DB.First(&s, "id=? AND expires>now()", hash(t)).Error != nil || a.DB.First(&u, "id=? AND NOT disabled", s.UserID).Error != nil {
		fail(c, 401, "请先登录")
		return
	}
	c.Set("user", u)
	c.Next()
}
func (a *App) send(s Setting, to, subject, content string) error {
	opts := []smtp.Option{smtp.WithPort(s.Port), smtp.WithTimeout(10 * time.Second), smtp.WithTLSPolicy(smtp.TLSMandatory)}
	if a.mailRoots != nil {
		opts = append(opts, smtp.WithTLSConfig(&tls.Config{RootCAs: a.mailRoots, ServerName: s.Host, MinVersion: tls.VersionTLS12}))
	}
	if s.SSL {
		opts = append(opts, smtp.WithSSL())
	}
	if s.Username != "" {
		opts = append(opts, smtp.WithSMTPAuth(smtp.SMTPAuthPlain), smtp.WithUsername(s.Username), smtp.WithPassword(a.open(s.Password)))
	}
	cl, e := smtp.NewClient(s.Host, opts...)
	if e != nil {
		return e
	}
	m := smtp.NewMsg()
	if m.From(s.From) != nil || m.To(to) != nil {
		return errors.New("invalid email")
	}
	m.Subject(subject)
	m.SetBodyString(smtp.TypeTextPlain, content)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cl.DialAndSendWithContext(ctx, m)
}
func (a *App) auth(c *gin.Context) {
	var v struct{ Email, Password, Token, Kind string }
	if !bind(c, &v) {
		return
	}
	v.Email = strings.ToLower(strings.TrimSpace(v.Email))
	if !a.allow("auth"+c.ClientIP(), 30) {
		fail(c, 429, "请求过于频繁")
		return
	}
	s := a.settings()
	switch c.Param("action") {
	case "login":
		var u User
		if a.DB.First(&u, "email=? AND NOT disabled", v.Email).Error != nil || !verify(v.Password, u.Password) {
			fail(c, 401, "账号或密码错误")
			return
		}
		t := randID() + randID()
		if a.DB.Create(&Session{Row: Row{ID: hash(t)}, UserID: u.ID, Expires: time.Now().Add(7 * 24 * time.Hour)}).Error != nil {
			fail(c, 500, "无法创建会话")
			return
		}
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("session", t, 604800, "/", "", strings.HasPrefix(a.addr, "https:"), true)
		c.JSON(200, u)
	case "logout":
		t, _ := c.Cookie("session")
		a.DB.Delete(&Session{}, "id=?", hash(t))
		c.SetCookie("session", "", -1, "/", "", false, true)
		ok(c)
	case "email":
		addr, e := mail.ParseAddress(v.Email)
		if e != nil || addr.Address != v.Email || !a.allow("email"+v.Email, 2) {
			bad(c, "邮箱无效或请求频繁")
			return
		}
		if v.Kind != "reset" && v.Kind != "register" {
			bad(c, "类型无效")
			return
		}
		if v.Kind == "register" && !s.Registration {
			bad(c, "注册未开放")
			return
		}
		if s.Host == "" {
			bad(c, "管理员尚未配置邮件服务")
			return
		}
		var n int64
		a.DB.Model(&User{}).Where("email=?", v.Email).Count(&n)
		if (v.Kind == "reset") != (n > 0) {
			ok(c)
			return
		}
		token := randID()
		link := s.URL + "/?kind=" + v.Kind + "&token=" + token
		if a.DB.Create(&Verification{Row: Row{ID: hash(token)}, Email: v.Email, Kind: v.Kind, Expires: time.Now().Add(15 * time.Minute)}).Error != nil || a.mailer(s, v.Email, s.Name+" 邮箱验证", "请在 15 分钟内打开链接设置密码。若非本人操作请忽略。\n"+link) != nil {
			bad(c, "邮件发送失败")
			return
		}
		ok(c)
	case "finish":
		if len(v.Password) < 10 || len(v.Password) > 128 {
			bad(c, "密码长度应为 10–128 字节")
			return
		}
		e := a.DB.Transaction(func(t *gorm.DB) error {
			var x Verification
			if t.First(&x, "id=? AND expires>now() AND kind IN ('register','reset')", hash(v.Token)).Error != nil || t.Delete(&x).RowsAffected != 1 {
				return errors.New("expired")
			}
			p := password(v.Password, "")
			if x.Kind == "register" {
				if !s.Registration {
					return errors.New("closed")
				}
				return t.Create(&User{Email: x.Email, Password: p}).Error
			}
			var u User
			if t.First(&u, "email=?", x.Email).Error != nil {
				return errors.New("unknown")
			}
			if e := t.Model(&u).Update("password", p).Error; e != nil {
				return e
			}
			if e := t.Delete(&Verification{}, "email=?", u.Email).Error; e != nil {
				return e
			}
			return t.Delete(&Session{}, "user_id=?", u.ID).Error
		})
		if e != nil {
			bad(c, "链接无效、已过期或注册关闭")
			return
		}
		ok(c)
	default:
		c.Status(404)
	}
}
func (a *App) account(c *gin.Context) {
	var x struct{ Password, New, Email, Code string }
	if !bind(c, &x) {
		return
	}
	u := user(c)
	if !a.allow("pw"+c.ClientIP(), 20) {
		fail(c, 429, "请求过于频繁")
		return
	}
	if !verify(x.Password, u.Password) {
		bad(c, "原密码错误")
		return
	}
	if !a.allow("account"+u.ID, 10) {
		fail(c, 429, "请求过于频繁")
		return
	}
	if x.New != "" && (len(x.New) < 10 || len(x.New) > 128) {
		bad(c, "密码长度应为 10–128 字节")
		return
	}
	email := strings.ToLower(strings.TrimSpace(x.Email))
	if email != "" && email != u.Email {
		addr, e := mail.ParseAddress(email)
		if e != nil || email != addr.Address {
			bad(c, "邮箱无效")
			return
		}
		kind := "change-" + u.ID
		if x.Code == "" {
			s := a.settings()
			if s.Host == "" || !a.allow("change"+u.ID, 2) {
				bad(c, "请检查 SMTP 配置或稍后再试")
				return
			}
			code := randID()
			if a.DB.Create(&Verification{Row: Row{ID: hash(code)}, Kind: kind, Email: email, Expires: time.Now().Add(15 * time.Minute)}).Error != nil || a.mailer(s, email, s.Name+" 更换邮箱", "请在账号设置中填写验证码，15 分钟内有效。\n"+code) != nil {
				bad(c, "邮件发送失败")
				return
			}
			c.JSON(200, gin.H{"sent": true})
			return
		}
		e = a.DB.Transaction(func(t *gorm.DB) error {
			if t.Delete(&Verification{}, "id=? AND kind=? AND email=? AND expires>now()", hash(strings.TrimSpace(x.Code)), kind, email).RowsAffected != 1 {
				return errors.New("invalid")
			}
			if e := t.Model(&u).Update("email", email).Error; e != nil {
				return e
			}
			if e := t.Delete(&Verification{}, "kind=? OR email=?", kind, user(c).Email).Error; e != nil {
				return e
			}
			return t.Create(&Audit{Actor: user(c).Email, Target: email, IP: c.ClientIP(), Action: "更换邮箱", Result: "200"}).Error
		})
		if e != nil {
			bad(c, "验证码无效或邮箱已被使用")
			return
		}
	}
	if x.New != "" {
		if e := a.DB.Model(&u).Update("password", password(x.New, "")).Error; e != nil {
			fail(c, 500, "更新密码失败")
			return
		}
		a.DB.Delete(&Verification{}, "email=? AND kind='reset'", u.Email)
	}
	t, _ := c.Cookie("session")
	a.DB.Delete(&Session{}, "user_id=? AND id<>?", u.ID, hash(t))
	ok(c)
}
