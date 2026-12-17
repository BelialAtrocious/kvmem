package main

// The self-drawn title bar: brand, status and model on the left, the action
// toolbar centred, and the two page tabs right-aligned before the window
// buttons.

const (
	btnStart = 2001
	btnStop  = 2002
	btnQuit  = 2003

	btnMin   = 2010
	btnMax   = 2011
	btnClose = 2012

	tabConsole = 2101

	menuShow    = 3001
	menuStart   = 3002
	menuStop    = 3003
	menuDataDir = 3005
	menuQuit    = 3006
)

const (
	kindText = iota
	kindMin
	kindMax
	kindClose
	kindTab
)

type tbButton struct {
	id    int
	kind  int
	x, w  int32
	label string
}

type tbLayout struct {
	height  int32
	buttons []tbButton
	tabs    []tbButton
	brandX  int32
	brandW  int32
	statusX int32
	statusW int32
	modelX  int32
	modelW  int32
}

var appTabs = []struct {
	id    int
	page  int
	label string
}{
	{tabConsole, pageConsole, "控制台"},
}

func (a *app) titleLayout(width int32) tbLayout {
	px := a.px
	height := px(44)
	layout := tbLayout{height: height}

	layout.brandX = px(14)
	layout.brandW = px(64)
	layout.statusX = layout.brandX + layout.brandW + px(10)
	layout.statusW = px(88)

	// Windows owns the caption and window buttons. This is only a toolbar.
	tabsStart := width - px(12)

	// Centred action toolbar, clamped between the status block and the tabs.
	ids := []int{btnStart, btnStop, btnQuit}
	labels := []string{"启动上次配置", "停止服务", "退出"}
	widths := []int32{px(112), px(78), px(60)}
	total := int32(0)
	for _, w := range widths {
		total += w
	}
	total += px(6) * int32(len(ids)-1)

	leftLimit := layout.statusX + layout.statusW + px(8)
	toolbarX := (width - total) / 2
	if toolbarX < leftLimit {
		toolbarX = leftLimit
	}
	if rightLimit := tabsStart - px(8) - total; toolbarX > rightLimit {
		toolbarX = rightLimit
	}
	if toolbarX < leftLimit {
		toolbarX = leftLimit
	}
	x := toolbarX
	for i, id := range ids {
		layout.buttons = append(layout.buttons,
			tbButton{id: id, kind: kindText, x: x, w: widths[i], label: labels[i]})
		x += widths[i] + px(6)
	}

	// The model name sits between the status block and the toolbar.
	layout.modelX = leftLimit
	layout.modelW = toolbarX - px(8) - layout.modelX
	if layout.modelW < px(48) {
		layout.modelW = 0
	}
	return layout
}

func (a *app) buttonAt(layout tbLayout, x, y int32) int {
	if y > layout.height {
		return -1
	}
	for _, b := range layout.buttons {
		if x >= b.x && x < b.x+b.w {
			return b.id
		}
	}
	for _, b := range layout.tabs {
		if x >= b.x && x < b.x+b.w {
			return b.id
		}
	}
	return -1
}

func (a *app) pageForTab(id int) int {
	for _, tab := range appTabs {
		if tab.id == id {
			return tab.page
		}
	}
	return -1
}

func (a *app) buttonEnabled(id int) bool {
	state := a.serviceState()
	switch id {
	case btnStart:
		return state != "ready" && state != "starting"
	case btnStop:
		return state == "ready" || state == "starting"
	}
	return true
}

func (a *app) drawTitleBar(p *paint, width int32) {
	layout := a.titleLayout(width)
	m := a.snapshotMetrics()

	p.fill(0, 0, width, layout.height, colorSurface)
	p.fill(0, layout.height-1, width, 1, colorLine)

	p.text(layout.brandX, 0, layout.brandW, layout.height, "KVMem", a.fonts.brand, colorAccent, dtLeft|dtVCenter)

	dot := a.px(8)
	dotX := layout.statusX
	dotY := layout.height/2 - dot/2
	label, labelColor := stateLabel(m.state), stateColor(m.state)
	if m.state == "" && a.consolePhaseNow() == phaseStarting {
		label, labelColor = "启动中", colorWarn
	}
	p.circle(dotX+dot/2, dotY+dot/2, dot/2, labelColor)
	p.text(dotX+dot+a.px(8), 0, layout.statusW-dot-a.px(8), layout.height,
		label, a.fonts.label, colorInk, dtLeft|dtVCenter)

	if layout.modelW > 0 {
		model := m.model
		if model == "" {
			model = "未加载模型"
		}
		if m.backend != "" {
			model = model + "  ·  " + m.backend
		}
		p.text(layout.modelX, 0, layout.modelW, layout.height, model, a.fonts.small, colorMuted, dtLeft|dtVCenter)
	}

	for _, tab := range layout.tabs {
		active := a.pageForTab(tab.id) == a.page
		hover := a.ui.hover == tab.id
		if active || hover {
			p.roundFill(tab.x+a.px(3), a.px(6), tab.w-a.px(6), layout.height-a.px(12), a.px(6), colorSoft)
		}
		color := colorMuted
		if active {
			color = colorInk
		}
		p.text(tab.x, 0, tab.w, layout.height, tab.label, a.fonts.button, color, dtCenter|dtVCenter)
		if active {
			p.fill(tab.x+a.px(12), layout.height-a.px(5), tab.w-a.px(24), a.px(2), colorAccent)
		}
	}

	for _, b := range layout.buttons {
		hover := a.ui.hover == b.id
		switch b.kind {
		case kindText:
			if hover {
				p.roundFill(b.x, a.px(8), b.w, layout.height-a.px(16), a.px(6), colorSoft)
			}
			color := colorInk
			if !a.buttonEnabled(b.id) {
				color = colorMuted
			}
			p.text(b.x, 0, b.w, layout.height, b.label, a.fonts.button, color, dtCenter|dtVCenter)
		default:
			if hover {
				background := colorSoft
				if b.kind == kindClose {
					background = colorErrorTint
				}
				p.fill(b.x, 0, b.w, layout.height, background)
			}
			color := colorInk
			if b.kind == kindClose && hover {
				color = colorErrorText
			}
			a.drawWindowGlyph(p, b, layout.height, color)
		}
	}
}

func (a *app) drawWindowGlyph(p *paint, b tbButton, height int32, color uint32) {
	cx := b.x + b.w/2
	cy := height / 2
	g := a.px(5)
	switch b.kind {
	case kindMin:
		p.line(cx-g, cy+a.px(3), cx+g, cy+a.px(3), color)
	case kindMax:
		if a.maximized() {
			p.line(cx-g, cy-g+a.px(2), cx+g-a.px(2), cy-g+a.px(2), color)
			p.line(cx+g-a.px(2), cy-g+a.px(2), cx+g-a.px(2), cy+g-a.px(2), color)
			p.line(cx+g-a.px(2), cy+g-a.px(2), cx-g+a.px(2), cy+g-a.px(2), color)
			p.line(cx-g+a.px(2), cy+g-a.px(2), cx-g+a.px(2), cy-g+a.px(2), color)
			p.line(cx-g+a.px(2), cy-g+a.px(2), cx-g, cy-g, color)
			p.line(cx-g, cy-g, cx-g, cy-g+a.px(2), color)
		} else {
			p.line(cx-g, cy-g, cx+g, cy-g, color)
			p.line(cx+g, cy-g, cx+g, cy+g, color)
			p.line(cx+g, cy+g, cx-g, cy+g, color)
			p.line(cx-g, cy+g, cx-g, cy-g, color)
		}
	case kindClose:
		p.line(cx-g, cy-g, cx+g, cy+g, color)
		p.line(cx+g, cy-g, cx-g, cy+g, color)
	}
}
