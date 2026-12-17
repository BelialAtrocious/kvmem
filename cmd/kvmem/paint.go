package main

// Painting: the self-drawn title bar, the metric column and the page states.

import (
	"fmt"
	"math"
	"time"

	"kvmemdesktop/internal/kvhost"
)

// Colors from the console's dark theme, as GDI COLORREFs.
func rgb(r, g, b uint32) uint32 { return b<<16 | g<<8 | r }

var (
	colorBg        = rgb(0x0e, 0x11, 0x13)
	colorSurface   = rgb(0x16, 0x1a, 0x1d)
	colorSoft      = rgb(0x1d, 0x22, 0x26)
	colorLine      = rgb(0x2a, 0x30, 0x36)
	colorLineSoft  = rgb(0x22, 0x27, 0x2c)
	colorInk       = rgb(0xee, 0xf1, 0xf3)
	colorMuted     = rgb(0x8e, 0x97, 0x9f)
	colorAccent    = rgb(0x34, 0xd3, 0x99)
	colorInfo      = rgb(0x3a, 0xa9, 0xff)
	colorWarn      = rgb(0xf5, 0xb5, 0x3d)
	colorErrorText = rgb(0xff, 0x8a, 0x98)
	colorErrorTint = rgb(0x36, 0x1f, 0x25)
)

func (a *app) px(v int32) int32 { return int32(float32(v)*a.scale + 0.5) }

func (a *app) paintAll(hwnd uintptr, dc uintptr) {
	client := kvhost.ClientRect(hwnd)
	p := newPaint(hwnd, dc, client.Right, client.Bottom, a.dpi)
	defer p.close()
	a.paintContent(p, client.Right, client.Bottom)
	p.blit()
}

func (a *app) paintContent(p *paint, width, height int32) {
	p.fill(0, 0, width, height, colorBg)
	layout := a.titleLayout(width)
	a.drawTitleBar(p, width)

	top := layout.height
	if a.web.state != consoleReady {
		a.paintPageState(p, a.px(12), top+a.px(10), width-a.px(24), height-top-a.px(22))
	}
}

// pageStateText describes why the page is not showing the console UI.
func (a *app) pageStateText() (title, detail string, color uint32) {
	phase := a.consolePhaseNow()
	switch {
	case phase == phaseStarting:
		return "正在启动本地控制台…", "窗口已经就绪，控制台在后台启动。", colorMuted
	case phase == phaseFailed:
		return "控制台未连接", a.statusText(), colorErrorText
	case a.web.state == consoleLoading:
		return "正在加载页面…", "", colorMuted
	case a.web.state == consoleError:
		return "页面加载失败", a.web.errText, colorErrorText
	default:
		return "控制台未连接", "点击「重试」连接 KVMem 本地控制台。", colorMuted
	}
}

func (a *app) statusText() string {
	if a.status != "" {
		return a.status
	}
	a.apiMu.Lock()
	defer a.apiMu.Unlock()
	return a.consoleErr
}

// paintPageState draws the placeholder panel and the retry button.
func (a *app) paintPageState(p *paint, x, y, w, h int32) {
	if w < a.px(200) || h < a.px(120) {
		return
	}
	p.roundFill(x, y, w, h, a.px(12), colorSurface)

	title, detail, color := a.pageStateText()
	p.text(x+a.px(24), y+h/2-a.px(72), w-a.px(48), a.px(30), title, a.fonts.title, color, dtCenter|dtVCenter)
	if detail != "" {
		p.text(x+a.px(40), y+h/2-a.px(38), w-a.px(80), a.px(28), detail, a.fonts.small, colorMuted, dtCenter|dtVCenter)
	}

	buttonW := a.px(110)
	buttonH := a.px(32)
	bx := x + w/2 - buttonW/2
	by := y + h/2 + a.px(2)
	a.retryRect = kvhost.WinRect{Left: bx, Top: by, Right: bx + buttonW, Bottom: by + buttonH}
	label := "重试"
	if a.consolePhaseNow() != phaseReady {
		label = "启动控制台"
	}
	p.roundFill(bx, by, buttonW, buttonH, a.px(6), colorSoft)
	p.text(bx, by, buttonW, buttonH, label, a.fonts.button, colorInk, dtCenter|dtVCenter)
}

// --------------------------------------------------------------- sidebar --

func (a *app) paintSidebar(p *paint, x, y, w, h int32, m metrics) {
	gap := a.px(10)
	used := int32(0)

	serviceH := a.px(92)
	a.card(p, x, y+used, w, serviceH, "服务")
	inner := y + used + a.px(28)
	p.text(x+a.px(14), inner, w-a.px(28), a.px(24), stateLabel(m.state), a.fonts.title, stateColor(m.state), dtLeft|dtVCenter)
	model := m.model
	if model == "" {
		model = "—"
	}
	p.text(x+a.px(14), inner+a.px(24), w-a.px(28), a.px(18), model, a.fonts.small, colorInk, dtLeft|dtVCenter)
	detail := fmt.Sprintf("端口 %d", m.port)
	if m.backend != "" {
		detail = m.backend + " · " + detail
	}
	if m.err != "" {
		detail = "无法连接控制台"
	}
	p.text(x+a.px(14), inner+a.px(42), w-a.px(28), a.px(16), detail, a.fonts.small, colorMuted, dtLeft|dtVCenter)
	used += serviceH + gap

	gpuH := a.px(124)
	a.card(p, x, y+used, w, gpuH, "显卡")
	inner = y + used + a.px(30)
	dial := a.px(58)
	if m.hasGPU {
		p.ring(x+a.px(14), inner, dial, m.gpuUtil/100, colorSoft, colorAccent)
		p.text(x+a.px(14), inner, dial, dial, fmt.Sprintf("%.0f%%", m.gpuUtil), a.fonts.label, colorInk, dtCenter|dtVCenter)
	} else {
		p.ring(x+a.px(14), inner, dial, 0, colorSoft, colorMuted)
		p.text(x+a.px(14), inner, dial, dial, "—", a.fonts.label, colorMuted, dtCenter|dtVCenter)
	}
	rx := x + a.px(14) + dial + a.px(12)
	rw := w - (rx - x) - a.px(14)
	if m.hasGPU {
		p.text(rx, inner, rw, a.px(18), shortGPUName(m.gpuName), a.fonts.small, colorMuted, dtLeft|dtVCenter)
		const gib = 1024 * 1024 * 1024
		p.text(rx, inner+a.px(18), rw, a.px(20),
			fmt.Sprintf("%.1f / %.1f GiB", m.gpuUsed/gib, m.gpuTotal/gib), a.fonts.mono, colorInk, dtLeft|dtVCenter)
		frac := 0.0
		if m.gpuTotal > 0 {
			frac = m.gpuUsed / m.gpuTotal
		}
		a.bar(p, rx, inner+a.px(40), rw, a.px(6), frac, colorAccent)
		p.text(rx, inner+a.px(50), rw, a.px(18),
			fmt.Sprintf("%.0f°C · %.0fW", m.gpuTemp, m.gpuPower), a.fonts.small, colorMuted, dtLeft|dtVCenter)
	} else {
		p.text(rx, inner, rw, a.px(18), "无显卡数据", a.fonts.small, colorMuted, dtLeft|dtVCenter)
		p.text(rx, inner+a.px(18), rw, a.px(20), "—", a.fonts.mono, colorMuted, dtLeft|dtVCenter)
	}
	used += gpuH + gap

	throughputH := a.px(130)
	a.card(p, x, y+used, w, throughputH, "吞吐")
	inner = y + used + a.px(28)
	p.text(x+a.px(14), inner, a.px(140), a.px(34), fmt.Sprintf("%.1f", m.decode), a.fonts.value, colorInk, dtLeft|dtVCenter)
	p.text(x+a.px(110), inner+a.px(10), a.px(60), a.px(18), "tok/s", a.fonts.small, colorMuted, dtLeft|dtVCenter)
	p.text(x+a.px(14), inner+a.px(34), w-a.px(28), a.px(16),
		fmt.Sprintf("预填充 %.0f tok/s", m.prefill), a.fonts.small, colorMuted, dtLeft|dtVCenter)
	a.sparkline(p, x+a.px(14), inner+a.px(54), w-a.px(28), a.px(26), m.history)
	used += throughputH + gap

	contextH := a.px(84)
	a.card(p, x, y+used, w, contextH, "上下文")
	inner = y + used + a.px(30)
	usedTokens := m.prompt + m.generated
	limit := m.limit
	if limit <= 0 {
		limit = 262144
	}
	frac := 0.0
	if usedTokens > 0 {
		frac = usedTokens / limit
	}
	a.bar(p, x+a.px(14), inner, w-a.px(28), a.px(8), frac, colorInfo)
	p.text(x+a.px(14), inner+a.px(12), w-a.px(28), a.px(18),
		fmt.Sprintf("%s / %s", shortTokens(usedTokens), shortTokens(limit)), a.fonts.small, colorMuted, dtLeft|dtVCenter)
	hitText := "缓存命中 —"
	if m.hits > 0 || m.misses > 0 {
		total := m.hits + m.misses
		hitText = fmt.Sprintf("缓存命中 %.0f%%（%s/%s）", 100*m.hits/total, shortTokens(m.hits), shortTokens(total))
	}
	p.text(x+a.px(14), inner+a.px(30), w-a.px(28), a.px(18), hitText, a.fonts.small, colorMuted, dtLeft|dtVCenter)
	used += contextH + gap

	systemH := a.px(104)
	a.card(p, x, y+used, w, systemH, "系统")
	inner = y + used + a.px(30)
	p.text(x+a.px(14), inner, a.px(60), a.px(16), "CPU", a.fonts.small, colorMuted, dtLeft|dtVCenter)
	p.text(x+w-a.px(14)-a.px(60), inner, a.px(60), a.px(16), fmt.Sprintf("%.0f%%", m.cpu), a.fonts.small, colorInk, dtRight|dtVCenter)
	a.bar(p, x+a.px(14), inner+a.px(18), w-a.px(28), a.px(6), m.cpu/100, colorInfo)
	ramText := "—"
	ramFrac := 0.0
	if m.ramTotal > 0 {
		ramText = fmt.Sprintf("%.1f / %.1f GiB", m.ramUsed/1024/1024/1024, m.ramTotal/1024/1024/1024)
		ramFrac = m.ramUsed / m.ramTotal
	}
	p.text(x+a.px(14), inner+a.px(32), a.px(40), a.px(16), "RAM", a.fonts.small, colorMuted, dtLeft|dtVCenter)
	p.text(x+w-a.px(14)-a.px(130), inner+a.px(32), a.px(130), a.px(16), ramText, a.fonts.small, colorInk, dtRight|dtVCenter)
	a.bar(p, x+a.px(14), inner+a.px(50), w-a.px(28), a.px(6), ramFrac, colorWarn)
	used += systemH + gap

	requestsH := h - used
	if requestsH < a.px(80) {
		requestsH = a.px(80)
	}
	a.card(p, x, y+used, w, requestsH, "最近请求")
	inner = y + used + a.px(28)
	rowH := a.px(18)
	for i, row := range m.recent {
		if int32(i) >= 5 {
			break
		}
		yRow := inner + int32(i)*rowH
		p.text(x+a.px(14), yRow, a.px(120), rowH, row.status, a.fonts.small, statusRowColor(row.status), dtLeft|dtVCenter)
		p.text(x+a.px(90), yRow, w-a.px(104), rowH,
			fmt.Sprintf("%.1f tok/s", row.decode), a.fonts.small, colorMuted, dtRight|dtVCenter)
	}
	if len(m.recent) == 0 {
		p.text(x+a.px(14), inner, w-a.px(28), rowH, "暂无请求", a.fonts.small, colorMuted, dtLeft|dtVCenter)
	}
}

func statusRowColor(status string) uint32 {
	switch status {
	case "completed":
		return colorAccent
	case "error":
		return colorErrorText
	case "generating", "reading":
		return colorInfo
	default:
		return colorMuted
	}
}

func (a *app) card(p *paint, x, y, w, h int32, title string) {
	p.roundFill(x, y, w, h, a.px(10), colorSurface)
	p.fill(x+a.px(14), y+a.px(12), a.px(3), a.px(11), colorAccent)
	p.text(x+a.px(22), y+a.px(6), w-a.px(36), a.px(18), title, a.fonts.small, colorMuted, dtLeft|dtVCenter)
}

func (a *app) bar(p *paint, x, y, w, h int32, frac float64, color uint32) {
	p.roundFill(x, y, w, h, h/2, colorSoft)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	filled := int32(float64(w) * frac)
	if filled > h {
		p.roundFill(x, y, filled, h, h/2, color)
	}
}

func (a *app) sparkline(p *paint, x, y, w, h int32, history []sample) {
	p.fill(x, y+h, w, 1, colorLineSoft)
	if len(history) < 2 {
		return
	}
	points := make([]point32, 0, len(history))
	maxValue := 1.0
	for _, s := range history {
		if s.decode > maxValue {
			maxValue = s.decode
		}
	}
	step := float64(w) / float64(len(history)-1)
	for i, s := range history {
		px := x + int32(float64(i)*step)
		py := y + h - int32(float64(h)*math.Min(1, s.decode/maxValue))
		points = append(points, point32{X: px, Y: py})
	}
	p.polyline(points, colorAccent)
}

func shortGPUName(name string) string {
	if len(name) > 28 {
		return name[:28] + "…"
	}
	if name == "" {
		return "GPU"
	}
	return name
}

func shortTokens(v float64) string {
	if v >= 1024*1024 {
		return fmt.Sprintf("%.2fM", v/1024/1024)
	}
	if v >= 1000 {
		return fmt.Sprintf("%.1fK", v/1000)
	}
	return fmt.Sprintf("%.0f", v)
}

func shortDuration(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
