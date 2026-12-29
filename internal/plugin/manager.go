package plugin

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"go.yaml.in/yaml/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unipush/sdk"
)

type Runner struct {
	sdk.Manifest
	path     string
	mu       sync.Mutex
	conn     *grpc.ClientConn
	proc     *os.Process
	socket   string
	failures int
	last     time.Time
	done     chan struct{}
}
type Manager struct {
	sync.RWMutex
	Live map[string]*Runner
}

func New(m sdk.Manifest, path string) *Runner { return &Runner{Manifest: m, path: path} }
func (p *Runner) start() error {
	if p.conn != nil {
		return nil
	}
	if time.Since(p.last) > time.Minute {
		p.failures = 0
	}
	if p.failures >= 5 {
		return errors.New("插件重启过于频繁")
	}
	p.last = time.Now()
	p.failures++
	dir, e := os.MkdirTemp("", "up-")
	if e != nil {
		return e
	}
	p.socket = filepath.Join(dir, "rpc")
	cmd := exec.Command(p.path, p.socket, p.ID)
	cmd.Env = []string{"LANG=C.UTF-8"}
	if endpoint := os.Getenv("PLUGIN_HTTPS_PROXY"); endpoint != "" && p.path == "bin/adapter" {
		cmd.Env = append(cmd.Env, "HTTPS_PROXY="+endpoint)
	}
	if e = cmd.Start(); e != nil {
		os.RemoveAll(dir)
		return e
	}
	p.proc = cmd.Process
	done := make(chan struct{})
	p.done = done
	go func() {
		cmd.Wait()
		close(done)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.proc == cmd.Process {
			p.cleanup()
		}
		os.RemoveAll(dir)
	}()
	p.conn, e = grpc.NewClient("unix://"+p.socket, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(24<<20)))
	return e
}
func (p *Runner) cleanup() {
	if p.conn != nil {
		p.conn.Close()
	}
	p.conn = nil
	p.proc = nil
}
func (p *Runner) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.proc != nil {
		p.proc.Signal(syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			p.proc.Kill()
		}
		os.RemoveAll(filepath.Dir(p.socket))
	}
	p.cleanup()
}
func (p *Runner) Call(ctx context.Context, r *sdk.Request) *sdk.Result {
	if p.Runtime == "http" {
		return sendHTTP(ctx, p.HTTP, r)
	}
	p.mu.Lock()
	e := p.start()
	conn := p.conn
	p.mu.Unlock()
	if e == nil {
		out, err := sdk.NewAdapterClient(conn).Call(ctx, r, grpc.WaitForReady(true))
		if err == nil {
			return out
		}
	}
	return &sdk.Result{ErrorCode: "PLUGIN_UNAVAILABLE", Retryable: true}
}
func (m *Manager) Swap(id string, next *Runner) error {
	if next != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if next.Call(ctx, &sdk.Request{Method: "Handshake", Plugin: id}).Protocol != "1" || next.Call(ctx, &sdk.Request{Method: "Health", Plugin: id}).ErrorCode != "" {
			next.close()
			return errors.New("插件握手失败")
		}
	}
	m.Lock()
	defer m.Unlock()
	if old := m.Live[id]; old != nil {
		old.close()
	}
	if next == nil {
		delete(m.Live, id)
	} else {
		m.Live[id] = next
	}
	return nil
}
func (m *Manager) Call(ctx context.Context, r *sdk.Request) *sdk.Result {
	m.RLock()
	defer m.RUnlock()
	if p := m.Live[r.Plugin]; p != nil {
		return p.Call(ctx, r)
	}
	return &sdk.Result{ErrorCode: "PLUGIN_DISABLED"}
}
func (m *Manager) Close() {
	m.Lock()
	defer m.Unlock()
	for _, p := range m.Live {
		p.close()
	}
}
func Parse(b []byte) (sdk.Manifest, error) {
	var m sdk.Manifest
	if e := yaml.Unmarshal(b, &m); e != nil {
		return m, e
	}
	return m, m.Check()
}

// The detached signature covers the complete archive. No archive paths are extracted.
func Unpack(data []byte, sig, key, dir string) (sdk.Manifest, []byte, string, error) {
	var m sdk.Manifest
	pub, _ := base64.StdEncoding.DecodeString(key)
	s, _ := base64.StdEncoding.DecodeString(sig)
	if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, data, s) {
		return m, nil, "", errors.New("插件签名不可信，请检查 PLUGIN_PUBLIC_KEY")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return m, nil, "", e
	}
	read := func(name string, n int64) ([]byte, error) {
		f, e := z.Open(name)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, n+1))
		if int64(len(b)) > n {
			return nil, errors.New("插件内容过大")
		}
		return b, e
	}
	b, e := read("manifest.yaml", 1<<20)
	if e != nil {
		return m, nil, "", e
	}
	m, e = Parse(b)
	if e != nil || m.Runtime == "http" {
		return m, b, "", e
	}
	binary, e := read(fmt.Sprintf("bin/%s-%s/plugin", runtime.GOOS, runtime.GOARCH), 80<<20)
	if e != nil {
		return m, nil, "", e
	}
	f, e := os.CreateTemp(dir, "plugin-")
	if e != nil {
		return m, nil, "", e
	}
	_, e = f.Write(binary)
	if e == nil {
		e = f.Chmod(0700)
	}
	if err := f.Close(); e == nil {
		e = err
	}
	return m, b, f.Name(), e
}
