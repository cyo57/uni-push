package core

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// Use a private CA and a loopback SMTP server, with verification enabled.
func TestSMTP(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	ln, e := tls.Listen("tcp", "127.0.0.1:0", server.TLS)
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	received := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "220 localhost ESMTP\r\n")
		r := textproto.NewReader(bufio.NewReader(conn))
		for {
			line, err := r.ReadLine()
			if err != nil {
				return
			}
			switch strings.Fields(line)[0] {
			case "EHLO":
				fmt.Fprint(conn, "250-localhost\r\n250 8BITMIME\r\n")
			case "DATA":
				fmt.Fprint(conn, "354 Continue\r\n")
				b, _ := io.ReadAll(r.DotReader())
				received <- string(b)
				fmt.Fprint(conn, "250 OK\r\n")
			case "QUIT":
				fmt.Fprint(conn, "221 Bye\r\n")
				return
			default:
				fmt.Fprint(conn, "250 OK\r\n")
			}
		}
	}()
	a := &App{mailRoots: roots}
	s := Setting{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, SSL: true, From: "push@example.org"}
	if e = a.send(s, "account@example.org", "test", "verify-login"); e != nil {
		t.Fatal(e)
	}
	select {
	case b := <-received:
		if !strings.Contains(b, "account@example.org") || !strings.Contains(b, "verify-login") {
			t.Fatal("bad mail")
		}
	case <-ctx.Done():
		t.Fatal("SMTP timeout")
	}
}
