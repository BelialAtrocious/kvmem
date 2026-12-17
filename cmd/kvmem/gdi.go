package main

// A minimal GDI drawing toolkit: double buffering, fonts, pens, brushes and a
// screenshot helper used by --render-shot.

import (
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"syscall"
	"unsafe"

	"kvmemdesktop/internal/kvhost"
)

var (
	procCreateCompatibleDC     = kvhost.Gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = kvhost.Gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = kvhost.Gdi32.NewProc("SelectObject")
	procDeleteObject           = kvhost.Gdi32.NewProc("DeleteObject")
	procDeleteDC               = kvhost.Gdi32.NewProc("DeleteDC")
	procBitBlt                 = kvhost.Gdi32.NewProc("BitBlt")
	procCreateSolidBrush       = kvhost.Gdi32.NewProc("CreateSolidBrush")
	procCreatePen              = kvhost.Gdi32.NewProc("CreatePen")
	procRectangle              = kvhost.Gdi32.NewProc("Rectangle")
	procRoundRect              = kvhost.Gdi32.NewProc("RoundRect")
	procEllipse                = kvhost.Gdi32.NewProc("Ellipse")
	procPie                    = kvhost.Gdi32.NewProc("Pie")
	procPolyline               = kvhost.Gdi32.NewProc("Polyline")
	procSetPixel               = kvhost.Gdi32.NewProc("SetPixel")
	procCreateFontW            = kvhost.Gdi32.NewProc("CreateFontW")
	procSetTextColor           = kvhost.Gdi32.NewProc("SetTextColor")
	procSetBkMode              = kvhost.Gdi32.NewProc("SetBkMode")
	procGetDIBits              = kvhost.Gdi32.NewProc("GetDIBits")

	procBeginPaint     = kvhost.User32.NewProc("BeginPaint")
	procEndPaint       = kvhost.User32.NewProc("EndPaint")
	procFillRect       = kvhost.User32.NewProc("FillRect")
	procDrawTextW      = kvhost.User32.NewProc("DrawTextW")
	procSetRect        = kvhost.User32.NewProc("SetRect")
	procInvalidateRect = kvhost.User32.NewProc("InvalidateRect")
	procGetDC          = kvhost.User32.NewProc("GetDC")
	procReleaseDC      = kvhost.User32.NewProc("ReleaseDC")
)

const (
	srccopy       = 0x00CC0020
	psSolid       = 0
	psCosmetic    = 0
	transparent   = 1
	dtLeft        = 0x0000
	dtCenter      = 0x0001
	dtRight       = 0x0002
	dtVCenter     = 0x0004
	dtSingleLine  = 0x0020
	dtEndEllipsis = 0x8000
	dtNoPrefix    = 0x0800
	fwNormal      = 400
	fwSemiBold    = 600
	fwBold        = 700
	biRGB         = 0
)

type paint struct {
	hwnd     uintptr
	dc       uintptr
	memDC    uintptr
	bitmap   uintptr
	oldBmp   uintptr
	width    int32
	height   int32
	scale    float32
	brushes  map[uint32]uintptr
	pens     map[uint32]uintptr
	oldPen   uintptr
	oldBrush uintptr
}

func newPaint(hwnd uintptr, dc uintptr, w, h, dpi int32) *paint {
	p := &paint{
		hwnd:    hwnd,
		dc:      dc,
		width:   w,
		height:  h,
		scale:   float32(dpi) / 96.0,
		brushes: map[uint32]uintptr{},
		pens:    map[uint32]uintptr{},
	}
	p.memDC, _, _ = procCreateCompatibleDC.Call(dc)
	p.bitmap, _, _ = procCreateCompatibleBitmap.Call(dc, uintptr(w), uintptr(h))
	if p.bitmap != 0 {
		p.oldBmp, _, _ = procSelectObject.Call(p.memDC, p.bitmap)
	}
	return p
}

func (p *paint) px(v int32) int32 { return int32(float32(v)*p.scale + 0.5) }

func (p *paint) blit() {
	if p.memDC == 0 || p.bitmap == 0 {
		return
	}
	procBitBlt.Call(p.dc, 0, 0, uintptr(p.width), uintptr(p.height), p.memDC, 0, 0, srccopy)
}

func (p *paint) close() {
	if p.oldBmp != 0 {
		procSelectObject.Call(p.memDC, p.oldBmp)
		p.oldBmp = 0
	}
	if p.bitmap != 0 {
		procDeleteObject.Call(p.bitmap)
		p.bitmap = 0
	}
	if p.memDC != 0 {
		procDeleteDC.Call(p.memDC)
		p.memDC = 0
	}
	for _, brush := range p.brushes {
		procDeleteObject.Call(brush)
	}
	for _, pen := range p.pens {
		procDeleteObject.Call(pen)
	}
	p.brushes = nil
	p.pens = nil
}

func (p *paint) brush(color uint32) uintptr {
	if b, ok := p.brushes[color]; ok {
		return b
	}
	b, _, _ := procCreateSolidBrush.Call(uintptr(color))
	p.brushes[color] = b
	return b
}

func (p *paint) pen(color uint32) uintptr {
	if h, ok := p.pens[color]; ok {
		return h
	}
	h, _, _ := procCreatePen.Call(psSolid, 1, uintptr(color))
	p.pens[color] = h
	return h
}

// fill paints a solid rectangle on the back buffer.
func (p *paint) fill(x, y, w, h int32, color uint32) {
	if p.memDC == 0 || w <= 0 || h <= 0 {
		return
	}
	var r winRect
	r.Left, r.Top, r.Right, r.Bottom = x, y, x+w, y+h
	procFillRect.Call(p.memDC, uintptr(unsafe.Pointer(&r)), p.brush(color))
}

// fillScreen paints on the window DC directly (used before the buffer exists).
func (p *paint) fillScreen(x, y, w, h int32, color uint32) {
	if p.dc == 0 || w <= 0 || h <= 0 {
		return
	}
	var r winRect
	r.Left, r.Top, r.Right, r.Bottom = x, y, x+w, y+h
	procFillRect.Call(p.dc, uintptr(unsafe.Pointer(&r)), p.brush(color))
}

func (p *paint) roundFill(x, y, w, h, radius int32, color uint32) {
	if p.memDC == 0 || w <= 0 || h <= 0 {
		return
	}
	procSelectObject.Call(p.memDC, p.brush(color))
	procSelectObject.Call(p.memDC, p.pen(color))
	procRoundRect.Call(p.memDC,
		uintptr(x), uintptr(y), uintptr(x+w), uintptr(y+h),
		uintptr(radius*2), uintptr(radius*2))
}

func (p *paint) star(x, y, w, h int32, color uint32) {
	if p.memDC == 0 || w <= 0 || h <= 0 {
		return
	}
	procSelectObject.Call(p.memDC, p.brush(color))
	procSelectObject.Call(p.memDC, p.pen(color))
	procRectangle.Call(p.memDC, uintptr(x), uintptr(y), uintptr(x+w), uintptr(y+h))
}

// ring draws a value dial: filled pie up to value (0..1), dim track otherwise.
func (p *paint) ring(x, y, size int32, value float64, track, fillColor uint32) {
	if p.memDC == 0 || size <= 0 {
		return
	}
	procSelectObject.Call(p.memDC, p.brush(track))
	procSelectObject.Call(p.memDC, p.pen(track))
	procEllipse.Call(p.memDC, uintptr(x), uintptr(y), uintptr(x+size), uintptr(y+size))
	if value <= 0 {
		return
	}
	if value > 1 {
		value = 1
	}
	// Pie sweeps counter-clockwise from 3 o'clock; start at 12 o'clock.
	cx := x + size/2
	cy := y + size/2
	const r = int32(1 << 20)
	startX, startY := cx, cy-r
	angle := value * 2 * 3.141592653589793
	endX := cx + int32(float64(r)*float64(sinApprox(angle)))
	endY := cy - int32(float64(r)*float64(cosApprox(angle)))
	procSelectObject.Call(p.memDC, p.brush(fillColor))
	procSelectObject.Call(p.memDC, p.pen(fillColor))
	procPie.Call(p.memDC, uintptr(x), uintptr(y), uintptr(x+size), uintptr(y+size),
		uintptr(startX), uintptr(startY), uintptr(endX), uintptr(endY))
}

func sinApprox(v float64) float64 { return sinTaylor(v) }
func cosApprox(v float64) float64 { return sinTaylor(v + 1.5707963267948966) }

// sinTaylor keeps the drawing code free of math imports for one call site.
func sinTaylor(v float64) float64 {
	const twoPi = 6.283185307179586
	v = v - twoPi*float64(int(v/twoPi))
	if v < 0 {
		v += twoPi
	}
	// range reduce to [-pi, pi]
	if v > 3.141592653589793 {
		v -= twoPi
	}
	v2 := v * v
	return v * (1 - v2/6*(1-v2/20*(1-v2/42*(1-v2/72))))
}

func (p *paint) line(x1, y1, x2, y2 int32, color uint32) {
	if p.memDC == 0 {
		return
	}
	poly := [2]point32{{x1, y1}, {x2, y2}}
	procSelectObject.Call(p.memDC, p.pen(color))
	procPolyline.Call(p.memDC, uintptr(unsafe.Pointer(&poly[0])), 2)
}

type point32 struct {
	X, Y int32
}

// circle paints a filled circle.
func (p *paint) circle(cx, cy, radius int32, color uint32) {
	if p.memDC == 0 || radius <= 0 {
		return
	}
	procSelectObject.Call(p.memDC, p.brush(color))
	procSelectObject.Call(p.memDC, p.pen(color))
	procEllipse.Call(p.memDC, uintptr(cx-radius), uintptr(cy-radius), uintptr(cx+radius), uintptr(cy+radius))
}

func (p *paint) polyline(points []point32, color uint32) {
	if p.memDC == 0 || len(points) < 2 {
		return
	}
	procSelectObject.Call(p.memDC, p.pen(color))
	procPolyline.Call(p.memDC, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

type fontSet struct {
	brand  uintptr
	title  uintptr
	label  uintptr
	value  uintptr
	small  uintptr
	mono   uintptr
	button uintptr
}

func createFont(name string, size int32, weight int32) uintptr {
	face, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	// height is negative for a character height, not cell height.
	h, _, _ := procCreateFontW.Call(
		uintptr(-size),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(face)))
	return h
}

func newFonts(dpi int32) *fontSet {
	s := float32(dpi) / 96.0
	sz := func(base int32) int32 { return int32(float32(base)*s + 0.5) }
	return &fontSet{
		brand:  createFont("Microsoft YaHei UI", sz(16), fwBold),
		title:  createFont("Microsoft YaHei UI", sz(15), fwSemiBold),
		label:  createFont("Microsoft YaHei UI", sz(12), fwNormal),
		value:  createFont("Consolas", sz(22), fwBold),
		small:  createFont("Microsoft YaHei UI", sz(11), fwNormal),
		mono:   createFont("Consolas", sz(12), fwNormal),
		button: createFont("Microsoft YaHei UI", sz(12), fwSemiBold),
	}
}

func (f *fontSet) close() {
	for _, h := range []uintptr{f.brand, f.title, f.label, f.value, f.small, f.mono, f.button} {
		if h != 0 {
			procDeleteObject.Call(h)
		}
	}
}

// text draws one line with clipping to the given box.
func (p *paint) text(x, y, w, h int32, s string, font uintptr, color uint32, align uint32) {
	if p.memDC == 0 || s == "" || font == 0 {
		return
	}
	procSelectObject.Call(p.memDC, font)
	procSetTextColor.Call(p.memDC, uintptr(color))
	procSetBkMode.Call(p.memDC, transparent)
	u, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		return
	}
	var r winRect
	r.Left, r.Top, r.Right, r.Bottom = x, y, x+w, y+h
	procDrawTextW.Call(p.memDC, uintptr(unsafe.Pointer(u)), ^uintptr(0),
		uintptr(unsafe.Pointer(&r)),
		uintptr(align|dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllipsis))
}

// shot writes the back buffer to a PNG, for --render-shot.
func (p *paint) shot(path string) error {
	return saveBitmap(p.memDC, p.bitmap, int(p.width), int(p.height), path)
}

// saveBitmap reads a device-dependent bitmap back as 32-bit pixels and writes
// it as a PNG.
func saveBitmap(memDC, bitmap uintptr, width, height int, path string) error {
	if memDC == 0 || bitmap == 0 {
		return &kvhost.Error{Op: "shot: no bitmap"}
	}
	if width <= 0 || height <= 0 {
		return &kvhost.Error{Op: "shot: empty"}
	}
	pixels := make([]byte, width*height*4)
	info := make([]byte, 40)
	binary.LittleEndian.PutUint32(info[0:], 40)
	binary.LittleEndian.PutUint32(info[4:], uint32(width))
	binary.LittleEndian.PutUint32(info[8:], uint32(-int32(height))) // top-down
	binary.LittleEndian.PutUint16(info[12:], 1)
	binary.LittleEndian.PutUint16(info[14:], 32)
	rows, _, _ := procGetDIBits.Call(memDC, bitmap, 0, uintptr(height),
		uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info[0])), 0)
	if rows == 0 {
		return &kvhost.Error{Op: "shot: GetDIBits"}
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := (y*width + x) * 4
			target := img.PixOffset(x, y)
			img.Pix[target] = pixels[offset+2]
			img.Pix[target+1] = pixels[offset+1]
			img.Pix[target+2] = pixels[offset]
			img.Pix[target+3] = 0xFF
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, img)
}

// captureWindow screenshots a visible window (children included) from the
// screen, which is the only way to see the RichEdit transcript in a PNG.
func captureWindow(hwnd uintptr, path string) error {
	rect := kvhost.WindowRect(hwnd)
	width := int(rect.Right - rect.Left)
	height := int(rect.Bottom - rect.Top)
	if width <= 0 || height <= 0 {
		return &kvhost.Error{Op: "capture: empty window"}
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return &kvhost.Error{Op: "capture: GetDC"}
	}
	defer procReleaseDC.Call(0, screen)
	memDC, _, _ := procCreateCompatibleDC.Call(screen)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(width), uintptr(height))
	if memDC == 0 || bitmap == 0 {
		return &kvhost.Error{Op: "capture: bitmap"}
	}
	old, _, _ := procSelectObject.Call(memDC, bitmap)
	procBitBlt.Call(memDC, 0, 0, uintptr(width), uintptr(height), screen,
		uintptr(rect.Left), uintptr(rect.Top), srccopy)
	err := saveBitmap(memDC, bitmap, width, height, path)
	procSelectObject.Call(memDC, old)
	procDeleteObject.Call(bitmap)
	procDeleteDC.Call(memDC)
	return err
}
