package plugin

import (
	"context"
	"os/exec"
	"testing"
	"time"
	"unipush/sdk"
)

func TestWatchRecoversCrash(t *testing.T) {
	path := t.TempDir() + "/mock"
	if b, e := exec.Command("go", "build", "-o", path, "../core/testdata/mock.go").CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	m := &Manager{Live: map[string]*Runner{}}
	p := New(sdk.Manifest{ID: "mock", Runtime: "process"}, path)
	if e := m.Swap("mock", p); e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	p.mu.Lock()
	proc := p.proc
	done := p.done
	p.mu.Unlock()
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
	<-done
	recovered := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go m.Watch(ctx, 100*time.Millisecond, func(id, event string) {
		if event == "插件已自动恢复" {
			recovered <- struct{}{}
		}
	})
	select {
	case <-recovered:
	case <-time.After(8 * time.Second):
		t.Fatal("automatic recovery timed out")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.proc == nil || p.proc.Pid == proc.Pid {
		t.Fatal("old process")
	}
}
