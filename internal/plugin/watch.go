package plugin

import (
	"context"
	"time"
	"unipush/sdk"
)

// Probes are isolated so that a wedged plugin cannot starve the watchdog.
func (m *Manager) Watch(ctx context.Context, interval time.Duration, event func(string, string)) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	previous := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.RLock()
			snapshot := map[string]*Runner{}
			for id, p := range m.Live {
				if p.Runtime == "process" {
					snapshot[id] = p
				}
			}
			m.RUnlock()
			for id, p := range snapshot {
				m.RLock()
				if m.Live[id] != p {
					m.RUnlock()
					continue
				}
				p.mu.Lock()
				down := p.proc == nil
				p.mu.Unlock()
				probe, cancel := context.WithTimeout(ctx, 2*time.Second)
				healthy := p.Call(probe, &sdk.Request{Plugin: id, Method: "Health"}).ErrorCode == ""
				cancel()
				m.RUnlock()
				if ctx.Err() != nil {
					return
				}
				if !healthy {
					if !previous[id] {
						event(id, "探针失败，等待重启")
					}
					// Drain outstanding calls before stopping an unresponsive process.
					m.Lock()
					if m.Live[id] == p {
						p.close()
					}
					m.Unlock()
				} else if previous[id] || down {
					event(id, "插件已自动恢复")
				}
				previous[id] = !healthy
			}
		}
	}
}
