package core

import (
	"github.com/gin-gonic/gin"
	"io/fs"
	"net/http"
	"strings"
)

func (a *App) Router(web fs.FS) http.Handler {
	r := gin.New()
	r.Use(gin.Recovery())
	r.SetTrustedProxies(nil)
	r.Use(func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		h.Set("Content-Security-Policy", "frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		if c.Request.Method != "GET" {
			if origin := c.GetHeader("Origin"); origin != "" && origin != a.addr {
				fail(c, 403, "站点来源与 APP_URL 不匹配")
				return
			}
			if c.GetHeader("Sec-Fetch-Site") == "cross-site" {
				fail(c, 403, "禁止跨站操作")
				return
			}
			var max int64 = 1 << 20
			if strings.HasSuffix(c.Request.URL.Path, "/files") {
				max = 21 << 20
			} else if strings.HasSuffix(c.Request.URL.Path, "/install") {
				max = 90 << 20
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
		}
		c.Next()
	})
	r.GET("/healthz", ok)
	r.GET("/readyz", func(c *gin.Context) {
		if a.DB.Exec("SELECT 1").Error != nil {
			c.Status(503)
			return
		}
		ok(c)
	})
	r.GET("/api/site", func(c *gin.Context) {
		s := a.settings()
		c.JSON(200, gin.H{"name": s.Name, "registration": s.Registration, "rate": s.Rate})
	})
	r.POST("/api/auth/:action", a.auth)
	g := r.Group("/api/v1", a.keyAuth)
	g.GET("/channels", a.keyChannels)
	g.POST("/files", a.upload)
	g.POST("/messages", a.submit)
	g.GET("/messages/:id", a.result)
	v := r.Group("/api/console/v1", a.session)
	v.GET("/:resource", a.resources)
	v.POST("/:resource", a.resources)
	v.DELETE("/:resource/:id", a.resources)
	v.POST("/account", a.account)
	debug := v.Group("/debug", func(c *gin.Context) {
		u := user(c)
		var ids []string
		a.DB.Model(&Channel{}).Where("user_id=? AND enabled", u.ID).Pluck("id", &ids)
		c.Set("key", Key{Row: Row{ID: "console-" + u.ID}, Name: "在线调试", UserID: u.ID, Channels: ids, Rate: 30})
		c.Next()
	})
	debug.POST("/messages", a.submit)
	debug.POST("/files", a.upload)
	a.registerAdmin(r.Group("/api/admin/v1"))
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") || c.Request.Method != "GET" {
			c.Status(404)
			return
		}
		if _, e := fs.Stat(web, strings.TrimPrefix(c.Request.URL.Path, "/")); e != nil {
			c.Request.URL.Path = "/"
		}
		http.FileServerFS(web).ServeHTTP(c.Writer, c.Request)
	})
	return r
}
