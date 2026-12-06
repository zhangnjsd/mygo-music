package app

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
)

// deskLyrics is the song's lyrics in a window of their own, over every
// other window: the line being sung lit, the ones after it with it, and the
// translation under each if the listener asks for it.
//
// Nothing of the window shows but the words: no plate, no border, so what
// is under it is what it stands on. The window is never smaller than the
// lines need, and it grows until each line is shown whole, so a line is
// never broken off the end of the row.
//
// The controls come back under the pointer only: unlocked, anything of the
// window drags it and its edges resize it. Locked, it takes no pointer
// except over its padlock, which is in this window too: the lock opens
// without another window. Where it was left and how large, it opens again.
//
// On Wayland the window stands still over the whole work area and it is the
// words that move inside it. The compositor reports the pointer from where
// the window was when it made the event, so a window that moves with the
// pointer reads its own movement as the pointer's: it runs ahead of the
// pointer, then stops following it at all.
type deskLyrics struct {
	a   *app
	win *mygo.Window

	shaped string // what the window is laid out as, as the settings last made it
	shown  bool   // whether the window was shown at its last update

	canvas bool           // whether the window stands still and the words move inside it
	area   mygo.Rectangle // the work area the window covers, on the canvas
	block  mygo.Rectangle // where the words stand on the screen, on the canvas

	held     bool    // whether the pointer is pressing the words, on the canvas
	edge     int     // the edge that press resizes, or lyricEdgeNone to move the words
	pressing bool    // whether a press has come down that no frame has acted on yet
	pressX   float32 // where that press landed, in the window
	pressY   float32
	ptrX     float32 // where the pointer was in the window when the words last moved
	ptrY     float32
	restX    float32 // the part of a move that is less than a pixel
	restY    float32
}

// lyricCanvas reports whether the window has to stand still for the pointer
// to be read right. X11, macOS and Windows report where the pointer is on
// the screen and move the window themselves; only Wayland does not.
func lyricCanvas() bool {
	return runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != ""
}

// iconUnlock is the open padlock, drawn as paths rather than assembled from
// boxes, so its arm stays round and its gap clear at every size.
var iconUnlock = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="11" width="18" height="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 9.9-1"/></svg>`))

// lyricColors are the colours the lyrics may show in.
var lyricColors = []struct {
	name string
	c    ui.Color
}{
	{"白色", ui.Hex("#ffffff")},
	{"银灰", ui.Hex("#d2d3da")},
	{"天蓝", ui.Hex("#8fd8ff")},
	{"湖蓝", ui.Hex("#5cb3ff")},
	{"薄荷", ui.Hex("#71e3c4")},
	{"青柠", ui.Hex("#c2ec74")},
	{"暖黄", ui.Hex("#ffd97a")},
	{"珊瑚", ui.Hex("#ff9b78")},
	{"玫红", ui.Hex("#ff86b0")},
	{"紫罗兰", ui.Hex("#c2a8ff")},
	{"墨黑", ui.Hex("#16161a")},
}

// lyricColor returns the colour named, or fallback for a name it does not
// know: settings.json may say anything, and a colour it cannot read would
// take the window down with it.
func lyricColor(name string, fallback ui.Color) ui.Color {
	for _, lc := range lyricColors {
		if lc.name == name {
			return lc.c
		}
	}
	return fallback
}

// lyricFamily returns the selected system family, or an empty family for
// the system default.
func lyricFamily(name string) string {
	if name == "" || name == lyricFontSystem {
		return ""
	}
	return name
}

// The sizes the lines may stand at, in points, as the settings offer them.
const (
	lyricSizeMin = 14
	lyricSizeMax = 48
)

// lyricWindowSize is how large the window stands before anything is measured
// in it: wide and short, larger with larger type and with more lines than
// one. What the words themselves take is measured as they are set, and the
// window is grown to hold them.
func lyricWindowSize(size float64, lines int) (w, h float32) {
	size = min(max(size, lyricSizeMin), lyricSizeMax)
	n := float64(min(max(lines, 1), lyricLinesMax))
	// A line per row, each with its translation under it.
	return 840, float32(36 + size*2.6*n)
}

// lyricShape is what the window is laid out as: at this size, showing this
// many lines. A shape changed makes the window again, as large as the new one
// needs; locking it or not leaves its size alone.
func lyricShape(size float64, lines int) string {
	return fmt.Sprintf("%v/%d", size, lines)
}

// lyricLinesMax is as many lines as the window shows at once.
const lyricLinesMax = 2

// lyricWindowLines are the lines the window shows, from start, with the one
// at cur among them lit: that one and the ones after it, as many as the
// window shows. Before the first line, the first ones.
func lyricWindowLines(lines []lyrics.Line, cur int, count int) (shown []lyrics.Line, start int) {
	if len(lines) == 0 {
		return nil, 0
	}
	n := min(max(count, 1), lyricLinesMax)
	start = max(cur, 0)
	return lines[start:min(len(lines), start+n)], start
}

// lyricWindowArea returns the work area where the saved window has most of
// its area, so its screen coordinates select the display, not the primary one.
// A window wholly off the connected displays belongs to the nearest display.
func lyricWindowArea(x, y int, w, h float32, displays []mygo.Display) mygo.Rectangle {
	if x == 0 && y == 0 || len(displays) == 0 {
		if len(displays) > 0 {
			return displays[0].WorkArea
		}
		return mygo.Rectangle{}
	}
	bounds := mygo.Rectangle{X: x, Y: y, Width: int(w), Height: int(h)}
	best, bestArea := 0, -1
	for i, d := range displays {
		a := d.WorkArea
		ow := min(a.X+a.Width, bounds.X+bounds.Width) - max(a.X, bounds.X)
		oh := min(a.Y+a.Height, bounds.Y+bounds.Height) - max(a.Y, bounds.Y)
		if area := max(ow, 0) * max(oh, 0); area > bestArea {
			best, bestArea = i, area
		}
	}
	if bestArea > 0 {
		return displays[best].WorkArea
	}
	// MyGo's DisplayNearestPoint matches an edge-inclusive point to a display;
	// use the saved window's centre once its display has been removed.
	cx, cy := x+int(w)/2, y+int(h)/2
	bestDist := -1
	for i, d := range displays {
		b := d.Bounds
		dx := max(b.X-cx, 0, cx-(b.X+b.Width))
		dy := max(b.Y-cy, 0, cy-(b.Y+b.Height))
		if dist := dx*dx + dy*dy; bestDist < 0 || dist < bestDist {
			best, bestDist = i, dist
		}
	}
	return displays[best].WorkArea
}

// lyricWindowPlace centres a newly opened window, its centre three quarters
// of the way down the screen's work area. It keeps the window on that screen.
func lyricWindowPlace(x, y int, w, h float32, area mygo.Rectangle) (int, int) {
	if x == 0 && y == 0 {
		x = area.X + (area.Width-int(w))/2
		y = area.Y + area.Height*3/4 - int(h)/2
	}
	if area.Width > int(w) {
		x = min(max(x, area.X), area.X+area.Width-int(w))
	} else {
		x = area.X
	}
	if area.Height > int(h) {
		y = min(max(y, area.Y), area.Y+area.Height-int(h))
	} else {
		y = area.Y
	}
	return x, y
}

// newDeskLyrics makes the window, showing it if the listener asked for it.
func newDeskLyrics(a *app) *deskLyrics {
	d := &deskLyrics{a: a, canvas: lyricCanvas()}
	s := &a.settings
	// Use saved size if available, otherwise calculate from settings
	w, h := float32(s.LyricWidth), float32(s.LyricHeight)
	if w == 0 || h == 0 {
		w, h = lyricWindowSize(s.LyricSize, s.LyricLines)
	}
	area := lyricWindowArea(s.LyricX, s.LyricY, w, h, mygo.Screen.Displays())
	x, y := lyricWindowPlace(s.LyricX, s.LyricY, w, h, area)
	if d.canvas {
		// The window is the work area, and the words stand in it where they
		// were left: apply() keeps the two in step from here on.
		d.area = area
		d.block = mygo.Rectangle{X: x, Y: y, Width: int(w), Height: int(h)}
		x, y, w, h = area.X, area.Y, float32(area.Width), float32(area.Height)
	}
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           mygo.App.Name() + "桌面歌词",
		Hidden:          true,
		AutoHideMenuBar: true,
		// Frameless, so that the window draws nothing of itself: no frame, no
		// shadow. Its edges still take the pointer to resize it.
		Frameless:     true,
		Transparent:   true,
		DisableShadow: true,
		SkipTaskbar:   true,
		DisableResize: d.canvas, // on the canvas it is the words that are resized
		AlwaysOnTop:   true,
		X:             x,
		Y:             y,
		Width:         int(w),
		Height:        int(h),
		Content:       ui.View(d.view),
	})
	clearFrame(d.win)
	// Escape and the like close a panel: these lyrics stay, until the
	// listener turns them off or the app quits.
	d.win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		s.LyricWindow = false
		s.saveSoon()
		d.apply()
	})
	// A move or a size change comes from the window, not from polling it.
	// On the canvas the window never moves, and the words are remembered
	// when the pointer lets them go.
	d.win.OnMove(func() {
		if !s.LyricLocked && !d.canvas {
			d.remember()
		}
	})
	d.win.OnResize(func() {
		if !s.LyricLocked && !d.canvas {
			d.remember()
		}
	})
	// A screen gone, or another one added, may leave the window off them.
	mygo.Screen.OnDisplaysChanged(d.apply)
	d.apply()
	return d
}

// place stands the words where they were left, kept on the work area that
// holds most of them. On the canvas it is the words that are placed, inside
// a window that covers that work area.
func (d *deskLyrics) place(area mygo.Rectangle, x, y, w, h int, needW, needH float32) {
	if d.canvas {
		// As small as the lines need at least, as on a window of its own,
		// and kept on the work area at that size.
		w, h = max(w, int(needW)), max(h, int(needH))
		x, y = lyricWindowPlace(x, y, float32(w), float32(h), area)
		moved := d.area != area || d.win.Bounds() != area
		d.area = area
		d.block = mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
		if moved {
			d.win.SetBounds(area)
		}
		return
	}
	d.win.SetMinimumSize(int(needW), int(needH))
	d.win.SetBounds(mygo.Rectangle{X: x, Y: y, Width: w, Height: h})
	d.win.SetHasShadow(false)
	clearFrame(d.win)
}

// apply makes the window as the settings say it stands: as large as they ask
// or as it was left, where it was left, locked or not, and showing or not.
func (d *deskLyrics) apply() {
	if d.win == nil {
		return // as in tests
	}
	s := &d.a.settings
	needW, needH := lyricWindowSize(s.LyricSize, s.LyricLines)
	shape := lyricShape(s.LyricSize, s.LyricLines)
	reshaped := shape != d.shaped
	d.shaped = shape
	// Use saved size if available, otherwise use calculated default
	w, h := float32(s.LyricWidth), float32(s.LyricHeight)
	if w == 0 || h == 0 {
		w, h = needW, needH
	}
	area := lyricWindowArea(s.LyricX, s.LyricY, w, h, mygo.Screen.Displays())
	// Only opening places and sizes the window. Playing, dragging and resizing
	// must not put it back at a position or size remembered earlier.
	switch {
	case !s.LyricLocked && (!d.shown || reshaped):
		x, y := lyricWindowPlace(s.LyricX, s.LyricY, w, h, area)
		d.place(area, x, y, int(w), int(h), needW, needH)
		if reshaped {
			// A new shape sets the size that is remembered from here on.
			s.LyricWidth, s.LyricHeight = int(w), int(h)
			s.saveSoon()
		}
	case d.canvas && area != d.area:
		// The display under the words changed, and the window follows it:
		// the words have to come back inside it.
		x, y := lyricWindowPlace(s.LyricX, s.LyricY, w, h, area)
		d.place(area, x, y, int(w), int(h), needW, needH)
	}
	// The transparent edges resize only while unlocked; a locked window
	// takes no pointer, so it cannot be resized or moved either. A window on
	// the canvas is never moved by the window system at all.
	d.win.SetMovable(!s.LyricLocked && !d.canvas)
	d.win.SetIgnoreMouseEvents(false)
	d.win.SetInputRegion(d.inputRegion())
	clearFrame(d.win)
	d.win.SetAlwaysOnTop(true)
	d.shown = s.LyricWindow
	if s.LyricWindow {
		d.win.ShowInactive()
		clearFrame(d.win)
	} else {
		d.win.Hide()
	}
	d.win.Invalidate()
}

// inputRegion is where the window takes the pointer. An unlocked window
// takes all of it, a locked one only its padlock. On the canvas the window
// takes only what stands in it, the words or the padlock, so that the
// screen around them stays as it is.
func (d *deskLyrics) inputRegion() []mygo.Rectangle {
	if !d.canvas {
		return unlockInput(d.a.settings.LyricLocked, d.win.Bounds().Width)
	}
	b := d.block
	if d.a.settings.LyricLocked {
		r := d.unlockBox()
		return []mygo.Rectangle{{
			X: b.X - d.area.X + int(r.X), Y: b.Y - d.area.Y + int(r.Y),
			Width: int(r.W), Height: int(r.H),
		}}
	}
	return []mygo.Rectangle{{X: b.X - d.area.X, Y: b.Y - d.area.Y, Width: b.Width, Height: b.Height}}
}

// setLocked locks the window in place or lets it go, without making it again:
// its size and place are kept as they stand, so that locking it does not
// nudge it and unlocking it does not set it back.
func (d *deskLyrics) setLocked(locked bool) {
	s := &d.a.settings
	if locked {
		d.remember()
	}
	s.LyricLocked = locked
	s.saveSoon()
	if d.win == nil {
		return // as in tests
	}
	d.win.SetMovable(!locked && !d.canvas)
	d.win.SetIgnoreMouseEvents(false)
	d.win.SetInputRegion(d.inputRegion())
	clearFrame(d.win)
	d.win.Invalidate()
}

// remember keeps where the window stands and how large it was left, for the
// next time the app opens, and for the window to be found again on a screen
// that changed.
func (d *deskLyrics) remember() {
	if d.win == nil {
		return // as in tests
	}
	s := &d.a.settings
	b := d.win.Bounds()
	if d.canvas {
		b = d.block
	}
	if b.X == s.LyricX && b.Y == s.LyricY && b.Width == s.LyricWidth && b.Height == s.LyricHeight {
		return
	}
	s.LyricX, s.LyricY = b.X, b.Y
	s.LyricWidth, s.LyricHeight = b.Width, b.Height
	s.saveSoon()
}

// unlockBox is where the padlock stands in a locked window: at the middle of
// the top edge of the words, in the same window as the words.
func (d *deskLyrics) unlockBox() ui.Rect {
	if d.win == nil {
		return ui.Rect{} // as in tests
	}
	w := d.win.Bounds().Width
	if d.canvas {
		w = d.block.Width
	}
	return ui.Rect{X: float32(w-44) / 2, Y: 2, W: 44, H: 44}
}

// unlockInput is the locked window's native input region: its padlock alone,
// so the first pointer entry takes the click and everything else passes
// through. nil gives an unlocked window all of its input back. In particular,
// an empty region, rather than nil, is the pass-through-everywhere state.
func unlockInput(locked bool, width int) []mygo.Rectangle {
	if !locked {
		return nil
	}
	return []mygo.Rectangle{{X: (width - 44) / 2, Y: 2, Width: 44, Height: 44}}
}

// toggleDeskLyrics shows the lyrics window or hides it, as its own button
// does and the menus.
func (a *app) toggleDeskLyrics() {
	a.settings.LyricWindow = !a.settings.LyricWindow
	a.changed()
}

// controls are what the window may be asked while it is not locked, and only
// while the pointer is over it: to be locked, to open the settings, or to go.
func (d *deskLyrics) controls(c *ui.Context) {
	a := d.a
	button := func(key, label string, on func()) {
		b := ui.ButtonBase(c.Key(key)).Padding(3, 9).Radius(999).
			Border(1, white.Alpha(0.6)).FocusRing(false)
		b.Children(func() {
			text := ui.Text(c, label).FontSize(11).FontWeight(600).TextColor(white)
			if a.settings.UIFont != "" {
				text.Font(a.settings.UIFont)
			}
		})
		if b.Clicked() {
			on()
		}
	}
	button("lock", "锁定", func() { d.setLocked(true) })
	button("settings", "设置", func() { a.openSettings() })
	button("off", "关闭", func() { a.toggleDeskLyrics() })
}

// outlinedText creates a text element with an outline by drawing multiple
// offset copies of the text in the outline color behind the main text.
// This is a common technique when true text stroke is not available.
func outlinedText(c *ui.Context, text string, size float32, weight int, family string, color, outlineColor ui.Color, outlineWidth float32, lang string) {
	if outlineWidth <= 0 {
		// No outline: just draw a simple text element.
		e := ui.Text(c, text).Lang(lang).FontSize(size).FontWeight(weight).MaxLines(1).TextColor(color).PassThrough()
		if family != "" {
			e.Font(family)
		}
		return
	}

	// Measure the text to size the container.
	w, h := c.MeasureText(0, ui.Span{Text: text, Font: family, Size: size, Weight: weight, Lang: lang})
	// Add padding for the outline on all sides.
	w += outlineWidth * 2
	h += outlineWidth * 2

	// Draw outline in 8 directions (N, NE, E, SE, S, SW, W, NW).
	offsets := []struct{ dx, dy float32 }{
		{0, -outlineWidth},                         // N
		{outlineWidth * 0.7, -outlineWidth * 0.7},  // NE
		{outlineWidth, 0},                          // E
		{outlineWidth * 0.7, outlineWidth * 0.7},   // SE
		{0, outlineWidth},                          // S
		{-outlineWidth * 0.7, outlineWidth * 0.7},  // SW
		{-outlineWidth, 0},                         // W
		{-outlineWidth * 0.7, -outlineWidth * 0.7}, // NW
	}

	// Create a container with explicit size for absolute positioning.
	ui.Box(c).Size(w, h).Children(func() {
		// Draw outline layers first, centered with offset.
		for _, off := range offsets {
			ui.Box(c).Absolute().Left(outlineWidth + off.dx).Top(outlineWidth + off.dy).Children(func() {
				e := ui.Text(c, text).Lang(lang).FontSize(size).FontWeight(weight).MaxLines(1).TextColor(outlineColor).PassThrough()
				if family != "" {
					e.Font(family)
				}
			})
		}
		// Draw the main text on top, centered.
		ui.Box(c).Absolute().Left(outlineWidth).Top(outlineWidth).Children(func() {
			e := ui.Text(c, text).Lang(lang).FontSize(size).FontWeight(weight).MaxLines(1).TextColor(color).PassThrough()
			if family != "" {
				e.Font(family)
			}
		})
	})
}

// paintDesktopWords reuses the lyric page's timing and selection geometry,
// adding the desktop's outline and centre alignment.
func (d *deskLyrics) paintDesktopWords(c *ui.Context, line *lyrics.Line, size float32, weight int, family, lang string, played, idle, outline ui.Color, outlineWidth float32) {
	st := linesStyle{size: size, weight: weight, family: family, lang: lang}
	font := lyricFont(c, st)
	width, _ := c.Size()
	if width <= 0 {
		width = 10000 // an unconstrained first pass; the laid-out pass gets the window width
	}
	width -= 2 * outlineWidth
	layout := measureLyricWords(line, width, font, c.Direction())
	w, h := layout.Size()
	clips := lyricWordClips(line.Words, layout)
	w += 2 * outlineWidth
	h += 2 * outlineWidth
	ui.Box(c).Width(w).Height(h).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		r.X += outlineWidth
		r.Y += outlineWidth
		drawOutlinedLyricWords(p, r, line.Words, layout, clips, d.a.pl.Position(), d.a.pl.Playing(), played, idle, outline, outlineWidth)
	})
}

// lyricLineAlignment applies the current line's setting. In two-line mode
// i is zero for its first line; in one-line mode it is the shared setting.
func lyricLineAlignment(choice int) ui.Align {
	switch choice {
	case 0:
		return ui.Start
	case 2:
		return ui.End
	default:
		return ui.Center
	}
}

// The edges of the words that a press resizes on the canvas. The window
// stands still there, so the window's own edges cannot be the ones dragged.
const (
	lyricEdgeNone = iota
	lyricEdgeTop
	lyricEdgeBottom
	lyricEdgeLeft
	lyricEdgeRight
	lyricEdgeTopLeft
	lyricEdgeTopRight
	lyricEdgeBottomLeft
	lyricEdgeBottomRight
)

// How near an edge of the words a press has to be to resize it, and how
// near a corner to resize the corner: what a frameless window takes.
const (
	lyricEdgeInset   = 5
	lyricCornerInset = 16
)

// lyricResizeEdge returns the edge a press at px, py resizes, in a box w by
// h wide and tall, or lyricEdgeNone when it moves the whole of it.
func lyricResizeEdge(px, py, w, h float32) int {
	if px < 0 || py < 0 || px >= w || py >= h {
		return lyricEdgeNone
	}
	top, bottom := py < lyricEdgeInset, py >= h-lyricEdgeInset
	left, right := px < lyricEdgeInset, px >= w-lyricEdgeInset
	if !top && !bottom && !left && !right {
		return lyricEdgeNone
	}
	// Near a corner, the edges resize the corner.
	top = top || (left || right) && py < lyricCornerInset
	bottom = bottom || (left || right) && py >= h-lyricCornerInset
	left = left || (top || bottom) && px < lyricCornerInset
	right = right || (top || bottom) && px >= w-lyricCornerInset
	switch {
	case top && left:
		return lyricEdgeTopLeft
	case top && right:
		return lyricEdgeTopRight
	case bottom && left:
		return lyricEdgeBottomLeft
	case bottom && right:
		return lyricEdgeBottomRight
	case top:
		return lyricEdgeTop
	case bottom:
		return lyricEdgeBottom
	case left:
		return lyricEdgeLeft
	default:
		return lyricEdgeRight
	}
}

// lyricEdgeCursor is the cursor that says what a press there does.
func lyricEdgeCursor(edge int) ui.Cursor {
	switch edge {
	case lyricEdgeTop, lyricEdgeBottom:
		return ui.CursorResizeNS
	case lyricEdgeLeft, lyricEdgeRight:
		return ui.CursorResizeEW
	case lyricEdgeTopLeft, lyricEdgeBottomRight:
		return ui.CursorResizeNWSE
	case lyricEdgeTopRight, lyricEdgeBottomLeft:
		return ui.CursorResizeNESW
	default:
		return ui.CursorDefault
	}
}

// follow moves the words with the pointer, on the canvas: wherever the
// pointer is in the window, which stands still, the words go the same way.
// The pointer's place is told against the window's root, whose place never
// changes; the pane the words are drawn in is built afresh each frame, and
// what it reports is measured from where it was laid out before.
func (d *deskLyrics) follow(root, pane ui.Element) {
	b := d.block
	w, h := float32(b.Width), float32(b.Height)
	x0, y0 := float32(b.X-d.area.X), float32(b.Y-d.area.Y)
	// A press is settled where it lands, not where the pointer has got to
	// by the first frame after it.
	root.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
			d.pressX, d.pressY, d.pressing = ev.X, ev.Y, true
		}
	})
	wx, wy, _ := root.PointerPosition()
	_, _, ok := pane.Dragged()
	switch {
	case !ok && !d.held:
		// A press on a button, or one that came and went, moves nothing.
		d.pressing = false
		pane.Cursor(lyricEdgeCursor(lyricResizeEdge(wx-x0, wy-y0, w, h)))
		return
	case !d.held || d.pressing:
		// A press begins, or another has landed before the last one was
		// seen let go.
		d.held = true
		d.edge = lyricEdgeNone
		d.ptrX, d.ptrY = wx, wy
		if d.pressing {
			d.edge = lyricResizeEdge(d.pressX-x0, d.pressY-y0, w, h)
			d.ptrX, d.ptrY = d.pressX, d.pressY
		}
	}
	d.pressing = false
	d.moveBy(wx-d.ptrX, wy-d.ptrY)
	d.ptrX, d.ptrY = wx, wy
	if !ok {
		// Let go: the words are where they were left.
		d.held = false
		d.edge = lyricEdgeNone
		d.remember()
	}
	pane.Cursor(lyricEdgeCursor(d.edge))
}

// moveBy moves the words by whole pixels: by as much of dx and dy as has
// come together into pixels since the last call. An edge keeps the side
// opposite to it where it is and takes the size with it; a move keeps the
// size. The words never leave the work area, and are never smaller than
// their lines need.
func (d *deskLyrics) moveBy(dx, dy float32) {
	d.restX += dx
	d.restY += dy
	ix, iy := int(d.restX), int(d.restY)
	d.restX -= float32(ix)
	d.restY -= float32(iy)
	if ix == 0 && iy == 0 {
		return
	}
	needW, needH := lyricWindowSize(d.a.settings.LyricSize, d.a.settings.LyricLines)
	minW, minH := int(needW), int(needH)
	a, b := d.area, d.block
	right, bottom := b.X+b.Width, b.Y+b.Height
	// The side that moves may go as far as the work area's edge, but not
	// past the size the lines need.
	switch d.edge {
	case lyricEdgeTop, lyricEdgeTopLeft, lyricEdgeTopRight:
		b.Y = min(max(b.Y+iy, a.Y), max(a.Y, bottom-minH))
		b.Height = bottom - b.Y
	case lyricEdgeBottom, lyricEdgeBottomLeft, lyricEdgeBottomRight:
		b.Height = min(max(bottom+iy-b.Y, minH), a.Y+a.Height-b.Y)
	}
	switch d.edge {
	case lyricEdgeLeft, lyricEdgeTopLeft, lyricEdgeBottomLeft:
		b.X = min(max(b.X+ix, a.X), max(a.X, right-minW))
		b.Width = right - b.X
	case lyricEdgeRight, lyricEdgeTopRight, lyricEdgeBottomRight:
		b.Width = min(max(right+ix-b.X, minW), a.X+a.Width-b.X)
	}
	if d.edge == lyricEdgeNone {
		b.X = min(max(b.X+ix, a.X), max(a.X, a.X+a.Width-b.Width))
		b.Y = min(max(b.Y+iy, a.Y), max(a.Y, a.Y+a.Height-b.Height))
	}
	if b == d.block {
		return
	}
	d.block = b
	if d.win != nil {
		d.win.SetInputRegion(d.inputRegion())
	}
}

func (d *deskLyrics) view(c *ui.Context) {
	a := d.a
	s := &a.settings
	pl := a.pl
	c.Root().Background(ui.RGBA(0, 0, 0, 0))

	// pane is what the words and the controls stand in: the window itself,
	// or on the canvas the place inside it where the words belong, b.
	pane, b := c.Root(), d.block
	if d.canvas {
		pane = ui.Box(c).Absolute().
			Left(float32(b.X-d.area.X)).Top(float32(b.Y-d.area.Y)).
			Size(float32(b.Width), float32(b.Height))
	}

	// Over an unlocked window, a light-dark plate shows where it ends. A locked window watches the
	// one part that takes a pointer, its padlock, and lets the rest through.
	over := pane.Hovered()
	if !s.LyricLocked && d.win != nil && !d.canvas {
		// Include the window's edges (non-client area) where Windows shows
		// the resize cursor: the grey background should appear there too.
		pt := mygo.Screen.CursorScreenPoint()
		b := d.win.Bounds()
		over = over || (pt.X >= b.X && pt.X < b.X+b.Width && pt.Y >= b.Y && pt.Y < b.Y+b.Height)
	}

	// Nothing to say before anything played.
	if pl.Current() == nil {
		return
	}
	lines, loaded := pl.Lyrics()
	pos := pl.Position()
	cur := -1
	if len(lines) > 0 {
		cur = lyrics.Index(lines, pos)
	}
	size := float32(min(max(s.LyricSize, lyricSizeMin), lyricSizeMax))
	weight := s.LyricWeight
	played := lyricColor(s.LyricPlayed, white)
	idle := lyricColor(s.LyricIdle, white.Alpha(0.55))
	trans := lyricColor(s.LyricTransColor, white.Alpha(0.7))
	family := lyricFamily(s.LyricFont)
	transFamily := lyricFamily(s.LyricTransFont)
	shown, start := lyricWindowLines(lines, cur, s.LyricLines)
	lang := pl.LyricLanguage()

	if over && !s.LyricLocked {
		pane.Background(ui.RGBA(0, 0, 0, 0.2))
	}
	if d.canvas && !s.LyricLocked {
		d.follow(c.Root(), pane)
		// Drawn where follow has just put the words, rather than where they
		// stood when this frame began.
		b = d.block
		pane.Left(float32(b.X-d.area.X)).Top(float32(b.Y-d.area.Y)).
			Size(float32(b.Width), float32(b.Height))
	}

	pane.Children(func() {
		// The window has no plate of its own, showing or not: what is under it is
		// what it stands on. Only the controls come over the words, and only
		// under the pointer, and they say themselves with a ring rather than a
		// background, which would show as a pane over whatever the window stands
		// on.
		var words ui.Element
		if len(shown) > 0 {
			// An absolute group, centered in the window itself: the controls
			// hover above it, rather than making its padding uneven.
			words = ui.Column(c).Absolute().Top(0).Bottom(0).WidthPercent(100).Justify(ui.Center).
				Gap(float32(s.LyricLineGap)).PassThrough()
		}
		if over {
			if s.LyricLocked {
				// The only control that can be clicked: the same window takes
				// the pointer over its padlock and nowhere else.
				r := d.unlockBox()
				if d.win == nil {
					r = ui.Rect{X: float32(pane.Bounds().W-44) / 2, Y: 2, W: 44, H: 44}
				}
				button := ui.ButtonBase(c.Key("unlock")).Label("解锁").Padding(9).Radius(999).
					Border(1.5, white.Alpha(0.9)).FocusRing(false).Absolute().Left(r.X).Top(r.Y)
				button.Children(func() {
					ui.Icon(c, iconUnlock).Size(20, 20).TextColor(white)
				})
				if button.Clicked() {
					d.setLocked(false)
				}
			} else {
				// Windows handles resize natively via WS_THICKFRAME; no manual
				// edge tracking needed. Unlocked, anything of the window drags it:
				// the lines take no pointer themselves, so the window does. On
				// the canvas the words are moved inside the window instead.
				if !d.canvas {
					c.Root().DragWindow()
				}
				ui.Row(c).Absolute().Top(8).WidthPercent(100).Justify(ui.Center).Gap(10).Children(func() { d.controls(c) })
			}
		}

		switch {
		case len(lines) == 0 && pl.LyricsError() != "":
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, pl.LyricsError()).FontSize(size * .8).FontWeight(weight).TextColor(idle).PassThrough()
			})
		case len(lines) == 0 && loaded:
			// Instrumental and unavailable notices use the current line's alignment,
			// just as the first of two sung lines and the one shared line do.
			ui.Column(c).Fill().AlignItems(lyricLineAlignment(s.LyricAlign)).Justify(ui.Center).Children(func() {
				display, _ := pl.LyricsDisplay()
				ui.Text(c, display.EmptyText()).FontSize(size * 0.8).FontWeight(weight).TextColor(idle).PassThrough()
			})
		case len(shown) == 0:
		default:
			words.Children(func() {
				for i, l := range shown {
					on := start+i == cur
					tint := idle
					if on {
						tint = played
					}
					choice := s.LyricAlign
					if i > 0 {
						choice = s.LyricNextAlign
					}
					alignment := lyricLineAlignment(choice)
					line := ui.Column(c).Gap(4).AlignItems(alignment).PassThrough()
					line.Children(func() {
						fontSize := size
						if on {
							fontSize = size * 1.04
						}
						outlineColor := lyricColor(s.LyricOutlineColor, ui.Hex("#16161a"))
						// Clamp outline width to prevent layout issues from corrupted settings
						outlineWidth := float32(max(0, min(2.5, s.LyricOutlineWidth)))
						if on && s.LyricKaraoke && len(l.Words) > 0 {
							d.paintDesktopWords(c, &l, fontSize, weight, family, lang, played, idle, outlineColor, outlineWidth)
						} else {
							outlinedText(c, l.Text, fontSize, weight, family, tint, outlineColor, outlineWidth, lang)
						}
						if s.LyricTrans && l.Translation != "" {
							outlinedText(c, l.Translation, size*0.62, 500, transFamily, trans, outlineColor, outlineWidth*0.62, c.Locale())
						}
					})
				}
			})
		}
	})

	// Repaint as the next line begins, and often enough that the next song
	// shows, an unlocked window's drag is kept, and a locked one finds the
	// pointer again.
	wait := 500 * time.Millisecond
	if pl.Playing() && cur >= 0 && cur+1 < len(lines) {
		wait = min(wait, lines[cur+1].At-pos+20*time.Millisecond)
	}
	if pl.Playing() || !s.LyricLocked {
		c.After(max(wait, 20*time.Millisecond))
	}
}
