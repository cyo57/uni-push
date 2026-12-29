package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"unipush/internal/core"
)

//go:embed web/dist
var files embed.FS

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	a, e := core.New()
	if e != nil {
		log.Fatal(e)
	}
	web, _ := fs.Sub(files, "web/dist")
	s := &http.Server{Addr: ":8080", Handler: a.Router(web), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute}
	done := make(chan struct{})
	go func() { a.Work(ctx); close(done) }()
	go func() {
		log.Println("UniPush :8080")
		if e := s.ListenAndServe(); e != http.ErrServerClosed {
			log.Println(e)
			cancel()
		}
	}()
	<-ctx.Done()
	stop, finish := context.WithTimeout(context.Background(), 10*time.Second)
	defer finish()
	s.Shutdown(stop)
	<-done
}
