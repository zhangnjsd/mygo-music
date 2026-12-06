package app

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/lyrics"
	"netease-music-mygo/internal/netease"
)

// The window shows the line being sung and the ones after it, as many as it
// is set to show, and none of them lit before the song starts.
func TestLyricWindowLinesFollowTheLineSung(t *testing.T) {
	lines := []lyrics.Line{
		{At: 0, Text: "one"},
		{At: 2 * time.Second, Text: "two"},
		{At: 4 * time.Second, Text: "three"},
		{At: 6 * time.Second, Text: "four"},
		{At: 8 * time.Second, Text: "five"},
	}

	// Two lines: the one sung and the next.
	shown, start := lyricWindowLines(lines, 1, 2)
	if start != 1 || len(shown) != 2 || shown[0].Text != "two" || shown[1].Text != "three" {
		t.Fatalf("two lines, at two: %d from %d", len(shown), start)
	}
	// One line: the one sung alone.
	shown, start = lyricWindowLines(lines, 1, 1)
	if start != 1 || len(shown) != 1 || shown[0].Text != "two" {
		t.Fatalf("one line, at two: %d from %d", len(shown), start)
	}
	// The last line shows alone, not past the song's.
	shown, start = lyricWindowLines(lines, 4, 2)
	if start != 4 || len(shown) != 1 || shown[0].Text != "five" {
		t.Fatalf("at five: %d from %d", len(shown), start)
	}
	// Before the first, the first ones show, with none of them lit.
	shown, start = lyricWindowLines(lines, -1, 2)
	if start != 0 || len(shown) != 2 || shown[0].Text != "one" {
		t.Fatalf("before the first: %d from %d", len(shown), start)
	}
	// A song without lines has none to show, and no settings ask for none.
	if shown, _ := lyricWindowLines(nil, 0, 2); shown != nil {
		t.Fatalf("a song without lines: %d", len(shown))
	}
	if shown, _ := lyricWindowLines(lines, 0, 0); len(shown) != 1 {
		t.Fatalf("no lines asked for: %d", len(shown))
	}
}

// A newly opened window is horizontally centred, its centre 75% down the
// screen; a remembered one stays on the screen when its display has changed.
func TestLyricWindowStaysOnScreen(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1440, Height: 875}
	displays := []mygo.Display{
		{Primary: true, Bounds: mygo.Rectangle{Width: 1440, Height: 900}, WorkArea: area},
		{Bounds: mygo.Rectangle{X: 2200, Width: 1920, Height: 1080}, WorkArea: mygo.Rectangle{X: 2200, Width: 1920, Height: 1040}},
	}
	secondary := displays[1].WorkArea

	// A saved window on a secondary display must not be clamped into the
	// primary display when the app reopens or the display configuration changes.
	if got := lyricWindowArea(2200, 400, 840, 172, displays); got != secondary {
		t.Errorf("secondary work area: %+v, want %+v", got, secondary)
	}
	if x, y := lyricWindowPlace(2200, 400, 840, 172, secondary); x != 2200 || y != 400 {
		t.Errorf("secondary position: %d, %d", x, y)
	}
	// Keep the window within its secondary display, including near its edge.
	if x, y := lyricWindowPlace(3300, 500, 840, 172, secondary); x != 3280 || y != 500 {
		t.Errorf("secondary right edge: %d, %d", x, y)
	}
	// With that display removed, the saved position is off every display and
	// falls back to the nearest remaining one.
	if got := lyricWindowArea(2200, 400, 840, 172, displays[:1]); got != area {
		t.Errorf("removed display work area: %+v, want %+v", got, area)
	}
	if x, y := lyricWindowPlace(2200, 400, 840, 172, area); x != 600 || y != 400 {
		t.Errorf("removed display position: %d, %d", x, y)
	}

	if x, y := lyricWindowPlace(0, 0, 840, 172, area); x != 300 || y != area.Y+area.Height*3/4-86 {
		t.Errorf("never placed: %d, %d", x, y)
	}
	// Past the right of it, as a screen went away from under the window.
	if x, y := lyricWindowPlace(1600, 400, 840, 172, area); x != area.Width-840 || y != 400 {
		t.Errorf("past the right: %d, %d", x, y)
	}
	// Above it.
	if x, y := lyricWindowPlace(100, -200, 840, 172, area); x != 100 || y != area.Y {
		t.Errorf("past the top: %d, %d", x, y)
	}
	// Larger than the screen: its top left corner.
	if x, y := lyricWindowPlace(300, 300, 2000, 1000, area); x != area.X || y != area.Y {
		t.Errorf("larger than the screen: %d, %d", x, y)
	}
}

// Its own button locks the window, and locked it keeps only the lines: the
// buttons go, so that a click meant for the desktop lands on the desktop.
func TestLockingTheDeskLyricsLeavesOnlyItsLines(t *testing.T) {
	isolateUserData(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LyricWindow = true
	a.pl.Cue([]netease.Track{{ID: 1, Name: "时过境迁"}})
	a.pl.SetLyrics([]lyrics.Line{{At: 0, Text: "第一句"}, {At: 2 * time.Second, Text: "第二句"}})
	a.pl.Hold(0)
	d := &deskLyrics{a: a}
	a.lyrics = d

	w, h := lyricWindowSize(a.settings.LyricSize, a.settings.LyricLines)
	tt := ui.NewTester(d.view, int(w), int(h))
	// Pointed at, the buttons show: they are how the window is locked. The
	// window itself is not there: the words stand on what is under them.
	tt.Move(w/2, h/2)
	tt.Frame()
	if _, ok := tt.Find("锁定"); !ok {
		t.Fatal("no button to lock it, which it shows while it may be moved")
	}
	if alpha := tt.Image().RGBAAt(4, 4).A; alpha != 51 {
		t.Errorf("hovering the unlocked window: alpha %d, want 20%%", alpha)
	}
	if err := tt.Click("锁定"); err != nil {
		t.Fatalf("locking it: %v", err)
	}
	if !a.settings.LyricLocked {
		t.Error("still unlocked after its own button")
	}
	// Pointer off it, as it sits behind what the listener works in: nothing
	// but the lines is left, not even a plate to see the desktop through.
	tt.Move(-20, -20)
	tt.Frame()
	if _, ok := tt.Find("设置"); ok {
		t.Error("still shows its buttons, locked and not pointed at")
	}
	if alpha := tt.Image().RGBAAt(4, 4).A; alpha != 0 {
		t.Error("a plate left behind, with the pointer away")
	}
	// The padlock is in the lyrics' own window, the one part of it that
	// takes the pointer: no little window of its own. Hover its centre.
	tt.Move(w/2, 24)
	tt.Frame()
	if _, ok := tt.Find("设置"); ok {
		t.Error("the unlocked buttons show beside the padlock")
	}
	if err := tt.Click("解锁"); err != nil {
		t.Fatalf("unlocking it: %v", err)
	}
	if a.settings.LyricLocked {
		t.Error("still locked after the click on its padlock")
	}
}

// A locked window's native input region takes the first click on its padlock
// immediately, without a cursor poll, while every point outside stays clickable
// for the window underneath; unlocking restores the whole window.
func TestLockedDeskLyricsTakeOnlyTheUnlockClick(t *testing.T) {
	locked := unlockInput(true, 840)
	want := []mygo.Rectangle{{X: 398, Y: 2, Width: 44, Height: 44}}
	if len(locked) != 1 || locked[0] != want[0] {
		t.Fatalf("locked input region: %+v, want the padlock only", locked)
	}
	if unlocked := unlockInput(false, 840); unlocked != nil {
		t.Fatalf("unlocked input region: %+v, want the whole window", unlocked)
	}
}

// The words stand in the window's middle, however large it was resized: the
// buttons over them do not make their padding uneven.
func TestDeskLyricsAreVerticallyCentered(t *testing.T) {
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]netease.Track{{ID: 1, Name: "时过境迁"}})
	a.pl.SetLyrics([]lyrics.Line{{At: 0, Text: "第一句"}, {At: 2 * time.Second, Text: "第二句"}})
	a.pl.Hold(0)
	tt := ui.NewTester((&deskLyrics{a: a}).view, 840, 400)
	tt.Frame()
	first, ok := tt.Find("第一句")
	if !ok {
		t.Fatal("no line to place")
	}
	second, ok := tt.Find("第二句")
	if !ok {
		t.Fatal("no second line to place")
	}
	middle := (first.Y + second.Y + second.H) / 2
	if diff := middle - 200; diff < -1 || diff > 1 {
		t.Errorf("words centered at %.1f in a 400-high window", middle)
	}
}

// The settings choose one line or two, and the window shows that many: the
// one being sung, and the one after it only when two are asked for.
func TestTheSettingsChooseHowManyLinesTheWindowShows(t *testing.T) {
	isolateUserData(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]netease.Track{{ID: 1, Name: "时过境迁"}})
	a.pl.SetLyrics([]lyrics.Line{
		{At: 0, Text: "第一句"},
		{At: 2 * time.Second, Text: "第二句"},
		{At: 4 * time.Second, Text: "第三句"},
	})
	a.pl.Hold(2 * time.Second)

	settings := ui.NewTester(a.settingsView, 780, 3400)
	showSettingsPage(t, settings, "桌面歌词")
	settings.Frame()
	if err := settings.Click("单行"); err != nil {
		t.Fatalf("choosing one line: %v", err)
	}
	if a.settings.LyricLines != 1 {
		t.Fatalf("lines: %d", a.settings.LyricLines)
	}

	shown := func() *ui.Tester {
		w, h := lyricWindowSize(a.settings.LyricSize, a.settings.LyricLines)
		tt := ui.NewTester((&deskLyrics{a: a}).view, int(w), int(h))
		tt.Move(w/2, h/2)
		tt.Frame()
		return tt
	}
	one := shown()
	if _, ok := one.Find("第二句"); !ok {
		t.Error("the line being sung is missing")
	}
	if _, ok := one.Find("第三句"); ok {
		t.Error("shows the line after it, with one line asked for")
	}

	settings.Frame()
	if err := settings.Click("双行"); err != nil {
		t.Fatalf("choosing two lines: %v", err)
	}
	two := shown()
	if _, ok := two.Find("第三句"); !ok {
		t.Error("the line after it is missing, with two asked for")
	}
}

// The desktop setting enables word-by-word highlighting and persists the choice.
func TestDeskLyricsKaraokeSetting(t *testing.T) {
	isolateUserData(t)
	a := newTestApp()
	a.settings = loadSettings()
	tt := ui.NewTester(a.settingsView, 780, 3400)
	showSettingsPage(t, tt, "桌面歌词")
	clickSettingsSwitch(t, tt, "逐字歌词")
	settingsWrites.wait()
	if !a.settings.LyricKaraoke || !readCacheSettings(t, a.settings.path).LyricKaraoke {
		t.Fatal("enabling desktop karaoke did not persist")
	}
	clickSettingsSwitch(t, tt, "逐字歌词")
	settingsWrites.wait()
	if a.settings.LyricKaraoke || readCacheSettings(t, a.settings.path).LyricKaraoke {
		t.Fatal("disabling desktop karaoke did not persist")
	}
}

// Each desktop line and its translation follow the alignment chosen for that line.
func TestDeskLyricsAlignmentSetting(t *testing.T) {
	isolateUserData(t)
	a := newTestApp()
	a.settings = loadSettings()
	tt := ui.NewTester(a.settingsView, 780, 3400)
	showSettingsPage(t, tt, "桌面歌词")
	if err := tt.Click("靠右"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	settingsWrites.wait()
	if a.settings.LyricAlign != 2 || a.settings.LyricNextAlign != 1 || readCacheSettings(t, a.settings.path).LyricAlign != 2 {
		t.Fatal("two-line alignment did not change only the current line and persist")
	}
	if err := tt.Click("单行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("靠左"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	settingsWrites.wait()
	if a.settings.LyricLines != 1 || a.settings.LyricAlign != 0 || a.settings.LyricNextAlign != 1 || readCacheSettings(t, a.settings.path).LyricAlign != 0 {
		t.Fatal("single-line alignment did not apply to the shared line and persist")
	}
	// Left alignment is zero and must be present in the file rather than
	// omitted, so loading it again cannot restore the default centre.
	if got := loadSettings().LyricAlign; got != 0 {
		t.Fatalf("left alignment was restored as %d after loading the saved settings", got)
	}
	if err := tt.Click("双行"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	gap, ok := tt.AccessByRole(ui.RoleSlider, "调整双行歌词行距")
	if !ok {
		t.Fatal("two-line mode did not expose its line spacing control")
	}
	r := gap.Bounds
	tt.ClickAt(r.X+r.W*0.75, r.Y+r.H/2)
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	settingsWrites.wait()
	if a.settings.LyricLineGap <= 8 || readCacheSettings(t, a.settings.path).LyricLineGap != a.settings.LyricLineGap {
		t.Fatalf("two-line spacing did not apply and persist: %v", a.settings.LyricLineGap)
	}
}

// The instrumental notice follows the current line's horizontal alignment
// in both one-line and two-line modes.
func TestDeskLyricsAlignInstrumentalNotice(t *testing.T) {
	isolateUserData(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.pl.Cue([]netease.Track{{ID: 1, Name: "纯音乐"}})
	a.pl.SetLyrics(nil)
	tt := ui.NewTester((&deskLyrics{a: a}).view, 840, 400)
	for _, lines := range []int{1, 2} {
		for _, choice := range []int{0, 1, 2} {
			a.settings.LyricLines = lines
			a.settings.LyricAlign = choice
			tt.Frame()
			notice, ok := tt.Find(lyrics.InstrumentalText)
			if !ok {
				t.Fatalf("%d lines, alignment %d: no instrumental notice", lines, choice)
			}
			var want float32
			switch choice {
			case 1:
				want = (840 - notice.W) / 2
			case 2:
				want = 840 - notice.W
			}
			if diff := notice.X - want; diff < -1 || diff > 1 {
				t.Errorf("%d lines, alignment %d: x %.2f, want %.2f", lines, choice, notice.X, want)
			}
		}
	}
}

// A font setting uses the selected system family, or the default family
// when no family is selected.
func TestTheFamiliesAFontSettingStandsFor(t *testing.T) {
	if got := lyricFamily(lyricFontSystem); got != "" {
		t.Errorf("the system's own stands for %q", got)
	}
	if got := lyricFamily(""); got != "" {
		t.Errorf("no choice stands for %q", got)
	}
	names := lyricFontNames()
	if len(names) > 1 {
		if got := lyricFamily(names[1]); got != names[1] {
			t.Errorf("the system's font %q stands for %q", names[1], got)
		}
	}
}

// canvasLyrics is the words on a canvas, as they stand on a 1600 x 1000 work
// area at the size their lines need, with a tester for the window that
// covers it.
func canvasLyrics(t *testing.T) (*deskLyrics, *ui.Tester) {
	t.Helper()
	isolateUserData(t)
	a := newTestApp()
	a.settings = defaultSettings()
	a.settings.LyricWindow = true
	a.pl.Cue([]netease.Track{{ID: 1, Name: "时过境迁"}})
	a.pl.SetLyrics([]lyrics.Line{{At: 0, Text: "第一句"}, {At: 2 * time.Second, Text: "第二句"}})
	a.pl.Hold(0)
	w, h := lyricWindowSize(a.settings.LyricSize, a.settings.LyricLines)
	d := &deskLyrics{
		a:      a,
		canvas: true,
		area:   mygo.Rectangle{X: 0, Y: 0, Width: 1600, Height: 1000},
		block:  mygo.Rectangle{X: 400, Y: 500, Width: int(w), Height: int(h)},
	}
	return d, ui.NewTester(d.view, 1600, 1000)
}

// pressThen drags from (x, y) by (dx, dy) in steps, one frame each, and lets
// go.
func pressThen(tt *ui.Tester, x, y, dx, dy float32, steps int) {
	tt.Press(x, y)
	for i := 1; i <= steps; i++ {
		tt.Move(x+dx*float32(i)/float32(steps), y+dy*float32(i)/float32(steps))
		tt.Advance(16 * time.Millisecond)
	}
	tt.Release(x+dx, y+dy)
	tt.Advance(16 * time.Millisecond)
}

// The words go exactly where the pointer goes, however fast it goes, and
// stay where they were let go. Under Wayland the window moved itself with
// the pointer: it ran ahead of it and then stopped following it.
func TestTheWordsFollowThePointerOnTheCanvas(t *testing.T) {
	d, tt := canvasLyrics(t)
	a := d.a
	size := d.block
	// A slow drag, a frame every few pixels.
	pressThen(tt, 500, 560, 200, -80, 20)
	want := mygo.Rectangle{X: 600, Y: 420, Width: size.Width, Height: size.Height}
	if d.block != want {
		t.Fatalf("after a slow drag: %+v, want %+v", d.block, want)
	}
	// A fast one, 30 pixels a frame: nothing is lost between frames.
	pressThen(tt, 700, 500, 150, 90, 5)
	want = mygo.Rectangle{X: 750, Y: 510, Width: size.Width, Height: size.Height}
	if d.block != want {
		t.Fatalf("after a fast drag: %+v, want %+v", d.block, want)
	}
	// Let go, and the pointer wanders off: the words stay put.
	tt.Move(1200, 100)
	tt.Advance(16 * time.Millisecond)
	if d.block != want {
		t.Fatalf("after letting go: %+v, want %+v", d.block, want)
	}
	// The controls stand with the words, wherever they were dragged to.
	tt.Move(800, 560)
	tt.Advance(16 * time.Millisecond)
	lock, ok := tt.Find("锁定")
	if !ok {
		t.Fatal("no button to lock it, over the words")
	}
	if lock.X < float32(want.X) || lock.X+lock.W > float32(want.X+want.Width) ||
		lock.Y < float32(want.Y) || lock.Y+lock.H > float32(want.Y+want.Height) {
		t.Errorf("the button to lock it at %+v, outside the words at %+v", lock, want)
	}
	if err := tt.Click("锁定"); err != nil {
		t.Fatalf("locking it: %v", err)
	}
	if !a.settings.LyricLocked {
		t.Error("still unlocked after its own button")
	}
	tt.Move(float32(want.X+want.Width/2), float32(want.Y+24))
	tt.Advance(16 * time.Millisecond)
	if err := tt.Click("解锁"); err != nil {
		t.Fatalf("unlocking it: %v", err)
	}
	if a.settings.LyricLocked {
		t.Error("still locked after the click on its padlock")
	}
}

// An edge takes the words' size with it and keeps the side opposite to it
// where it is. Where the press landed decides which edge it is, not where
// the pointer has got to by the next frame.
func TestAnEdgeResizesTheWordsOnTheCanvas(t *testing.T) {
	d, tt := canvasLyrics(t)
	h := d.block.Height
	// Three pixels from the right edge, and the first step jumps far past it.
	pressThen(tt, 400+837, 560, 240, 0, 6)
	want := mygo.Rectangle{X: 400, Y: 500, Width: 1080, Height: h}
	if d.block != want {
		t.Fatalf("after dragging the right edge: %+v, want %+v", d.block, want)
	}
	// The left edge keeps the right side, the corner takes both sides.
	pressThen(tt, 403, 560, -50, 0, 5)
	want = mygo.Rectangle{X: 350, Y: 500, Width: 1130, Height: h}
	if d.block != want {
		t.Fatalf("after dragging the left edge: %+v, want %+v", d.block, want)
	}
	pressThen(tt, 1477, float32(500+h-3), -30, 20, 5)
	want = mygo.Rectangle{X: 350, Y: 500, Width: 1100, Height: h + 20}
	if d.block != want {
		t.Fatalf("after dragging the corner: %+v, want %+v", d.block, want)
	}
}

// The words never leave the work area, and are never smaller than their
// lines need, however far the pointer is dragged.
func TestTheWordsStayOnTheCanvas(t *testing.T) {
	d, tt := canvasLyrics(t)
	needW, needH := lyricWindowSize(d.a.settings.LyricSize, d.a.settings.LyricLines)
	pressThen(tt, 500, 560, 3000, -900, 10)
	want := mygo.Rectangle{X: 1600 - 840, Y: 0, Width: 840, Height: int(needH)}
	if d.block != want {
		t.Fatalf("dragged off the top right: %+v, want %+v", d.block, want)
	}
	// The right edge, dragged far to the left: the size the lines need.
	pressThen(tt, 1600-3, 60, -3000, 0, 10)
	want = mygo.Rectangle{X: 760, Y: 0, Width: int(needW), Height: int(needH)}
	if d.block != want {
		t.Fatalf("shrunk past its lines: %+v, want %+v", d.block, want)
	}
	// The bottom edge, dragged far up from where the words hang: the size the
	// lines need, and the top of the words stays where it is.
	pressThen(tt, 900, 60, 0, 100, 5)
	want = mygo.Rectangle{X: 760, Y: 100, Width: int(needW), Height: int(needH)}
	if d.block != want {
		t.Fatalf("dragged down from the top: %+v, want %+v", d.block, want)
	}
	pressThen(tt, 900, float32(100+int(needH)-3), 0, -900, 10)
	want = mygo.Rectangle{X: 760, Y: 100, Width: int(needW), Height: int(needH)}
	if d.block != want {
		t.Fatalf("shut past its lines: %+v, want %+v", d.block, want)
	}
}

// Only Wayland stands the window still; the other systems move the window
// themselves and keep their own dragging.
func TestOnlyWaylandStandsTheWindowStill(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has a Wayland session to tell")
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if !lyricCanvas() {
		t.Error("a Wayland session did not stand the window still")
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	if lyricCanvas() {
		t.Error("an X11 session stood the window still")
	}
}
