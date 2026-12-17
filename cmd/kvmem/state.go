package main

// The panel's data model and its 1 Hz poller. Every value comes from
// internal/kvapi; this file only shapes it for drawing.

import (
	"context"
	"time"

	"kvmemdesktop/internal/kvapi"
	"kvmemdesktop/internal/kvhost"
)

type recentRow struct {
	status  string
	tokens  float64
	decode  float64
	elapsed time.Duration
}

type sample struct {
	decode  float64
	prefill float64
}

type metrics struct {
	connected bool
	err       string

	state    string
	model    string
	backend  string
	port     int
	instance string

	hasGPU   bool
	gpuName  string
	gpuUtil  float64
	gpuUsed  float64
	gpuTotal float64
	gpuTemp  float64
	gpuPower float64

	cpu      float64
	ramUsed  float64
	ramTotal float64

	decode    float64
	prefill   float64
	prompt    float64
	generated float64
	limit     float64
	queued    int
	hits      float64
	misses    float64

	recent  []recentRow
	history []sample
	updated time.Time
}

func (m *metrics) copy() metrics {
	out := *m
	out.recent = append([]recentRow(nil), m.recent...)
	out.history = append([]sample(nil), m.history...)
	return out
}

func valueOr(p *float64, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return *p
}

func intOr(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}

// pollOnce refreshes the snapshot used by the dashboard and the tray tip.
func (a *app) pollOnce() {
	m := metrics{port: a.consolePort(), updated: time.Now()}
	client := a.client()
	if client == nil {
		m.err = "控制台未连接"
		a.historyLocked(&m)
		a.setMetrics(m)
		return
	}

	status, err := client.Status()
	if err != nil {
		m.err = err.Error()
		a.historyLocked(&m)
		a.setMetrics(m)
		return
	}
	m.connected = true
	m.state = status.State
	m.instance = status.Instance
	m.model = baseName(status.ActiveConfig.Parameters.Model)
	m.backend = status.ActiveConfig.Parameters.Backend
	if status.ActiveConfig.Parameters.Port > 0 {
		m.port = int(status.ActiveConfig.Parameters.Port)
	}

	if status.State == "ready" {
		if snapshot, err := client.Snapshot(); err == nil {
			a.applySnapshot(&m, snapshot)
		}
	}

	a.mu.Lock()
	m.history = append(a.m.history, sample{decode: m.decode, prefill: m.prefill})
	if len(m.history) > 60 {
		m.history = m.history[len(m.history)-60:]
	}
	a.mu.Unlock()
	a.setMetrics(m)
}

func (a *app) historyLocked(m *metrics) {
	a.mu.Lock()
	m.history = append([]sample(nil), a.m.history...)
	a.mu.Unlock()
}

func (a *app) applySnapshot(m *metrics, snapshot kvapi.Snapshot) {
	if snapshot.Hardware.CPUPercent != nil {
		m.cpu = *snapshot.Hardware.CPUPercent
	}
	if snapshot.Hardware.RamUsed != nil {
		m.ramUsed = *snapshot.Hardware.RamUsed
	}
	if snapshot.Hardware.RamTotal != nil {
		m.ramTotal = *snapshot.Hardware.RamTotal
	}
	if len(snapshot.Hardware.Gpus) > 0 {
		gpu := snapshot.Hardware.Gpus[0]
		m.hasGPU = true
		m.gpuName = gpu.Name
		m.gpuUtil = valueOr(gpu.Utilization, 0)
		m.gpuUsed = valueOr(gpu.Used, 0)
		m.gpuTotal = valueOr(gpu.Total, 0)
		m.gpuTemp = valueOr(gpu.Temp, 0)
		m.gpuPower = valueOr(gpu.Power, 0)
	}
	m.queued = snapshot.QueuedCount
	m.hits = valueOr(snapshot.Kvmem.OwnHistoryHits, 0)
	m.misses = valueOr(snapshot.Kvmem.HistoryMisses, 0)
	for _, row := range snapshot.Active {
		if row.DecodeTps != nil && *row.DecodeTps > m.decode {
			m.decode = *row.DecodeTps
		}
		if row.PrefillTps != nil && *row.PrefillTps > m.prefill {
			m.prefill = *row.PrefillTps
		}
		if row.PromptTokens != nil {
			m.prompt = *row.PromptTokens
		}
		if row.GeneratedTokens != nil {
			m.generated = *row.GeneratedTokens
		}
		if row.Limit != nil {
			m.limit = *row.Limit
		}
	}
	for i, row := range snapshot.Recent {
		if i >= 5 {
			break
		}
		item := recentRow{status: row.Status, decode: valueOr(row.DecodeTps, 0), tokens: valueOr(row.GeneratedTokens, 0)}
		if row.ElapsedMs != nil {
			item.elapsed = time.Duration(*row.ElapsedMs) * time.Millisecond
		}
		m.recent = append(m.recent, item)
	}
	if len(snapshot.Recent) > 0 && m.generated == 0 {
		m.generated = valueOr(snapshot.Recent[0].GeneratedTokens, 0)
	}
}

func (a *app) setMetrics(m metrics) {
	a.mu.Lock()
	a.m = m
	a.mu.Unlock()
	if a.hwnd != 0 {
		kvhost.PostMessage(a.hwnd, wmAppState, 0, 0)
	}
}

func (a *app) snapshotMetrics() metrics {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.m.copy()
}

func (a *app) startPolling() {
	if a.pollCancel != nil {
		a.pollCancel()
		a.pollCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.pollCancel = cancel
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			a.pollOnce()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (a *app) stopPolling() {
	if a.pollCancel != nil {
		a.pollCancel()
		a.pollCancel = nil
	}
}

// stateLabel translates the console state for the title bar.
func stateLabel(state string) string {
	switch state {
	case "ready":
		return "就绪"
	case "starting":
		return "加载模型"
	case "exited":
		return "进程已退出"
	case "stopped":
		return "未启动"
	case "":
		return "未连接"
	default:
		return state
	}
}

func stateColor(state string) uint32 {
	switch state {
	case "ready":
		return colorAccent
	case "starting":
		return colorWarn
	case "exited":
		return colorErrorText
	default:
		return colorMuted
	}
}

func baseName(path string) string {
	if path == "" {
		return ""
	}
	path = trimTrailingSeparators(path)
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '\\' || path[i] == '/' {
			return path[i+1:]
		}
	}
	return path
}

func trimTrailingSeparators(path string) string {
	for len(path) > 1 && (path[len(path)-1] == '\\' || path[len(path)-1] == '/') {
		path = path[:len(path)-1]
	}
	return path
}
