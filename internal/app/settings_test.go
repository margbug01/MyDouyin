package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// The settings start from the defaults, open from the dock, take a
// switch, and are written once changed, as the bar's changes are; the next
// launch reads them back.
func TestSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.autoNext || a.dmOff || a.volume != 1 || a.speed != 1 || !a.upd.auto {
		t.Fatalf("defaults: %+v", a.current())
	}
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || !tt.HasText("播完自动下一个") || !tt.HasText("清晰度") || !tt.HasText("全局倍速") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	// Each page shows alone, chosen at the side.
	if err := tt.Click("更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("开发版") || !tt.HasText("这个版本不是正式打包的，不能自动更新") || tt.HasText("播完自动下一个") {
		t.Fatalf("更新 page: %q", tt.Texts())
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("连播开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("全局倍速选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("2x"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.speed != 2 || math.Float64frombits(a.speedBits.Load()) != 2 {
		t.Fatalf("global playback speed: %v", a.speed)
	}
	a.setVolume(0.4, false) // as the bar's volume
	a.setDanmakuStyle(danmakuStyle{Speed: 0.75, Size: 21, Weight: dmWeightNormal, Stroke: dmStrokeThick, Opacity: 0.75, Area: 0.75})
	tt.Frame()
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"autoNext": true`) || !strings.Contains(string(b), `"volume": 0.4`) || !strings.Contains(string(b), `"danmakuStroke": "thick"`) || !strings.Contains(string(b), `"danmakuWeight": 500`) || !strings.Contains(string(b), `"danmakuArea": 0.75`) {
		t.Fatalf("written: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.autoNext || next.volume != 0.4 || next.speed != 2 || next.dmOff {
		t.Fatalf("read back: %+v", next.current())
	}
	if got := next.danmakuStyle(); got.Speed != 0.75 || got.Size != 21 || got.Weight != dmWeightNormal || got.Stroke != dmStrokeThick || got.Opacity != 0.75 || got.Area != 0.75 {
		t.Fatalf("danmaku style read back: %+v", got)
	}
}

func TestRegularWindowMinimum(t *testing.T) {
	a := &app{}
	if w, h := a.regularMinimum(); w != minWinW || h != minWinH {
		t.Fatalf("默认最小尺寸为 %dx%d，期望 %dx%d", w, h, minWinW, minWinH)
	}
	a.compactWindow = true
	if w, h := a.regularMinimum(); w != 320 || h != 180 {
		t.Fatalf("紧凑最小尺寸为 %dx%d，期望 320x180", w, h)
	}
}

func TestWindowOpacitySettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	for _, label := range []string{"设置", "外观"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !tt.HasText("100%") || !tt.HasText("紧凑窗口") {
		t.Fatalf("外观选项缺失：%q", tt.Texts())
	}
	if err := tt.Click("紧凑窗口开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.compactWindow {
		t.Fatal("紧凑窗口开关未生效")
	}
	nextCompact := &app{}
	nextCompact.loadSettings(file)
	if !nextCompact.compactWindow {
		t.Fatal("紧凑窗口设置未持久化")
	}
	if err := tt.Click("紧凑窗口开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("主窗口不透明度"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.windowOpacity(); got != 50 || !tt.HasText("50%") {
		t.Fatalf("点击滑块中点后不透明度为 %d：%q", got, tt.Texts())
	}
	next := &app{}
	next.loadSettings(file)
	if got := next.windowOpacity(); got != 50 {
		t.Fatalf("重启后不透明度为 %d，期望 50", got)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	next.loadSettings(file)
	if got, saved := a.windowOpacity(), next.windowOpacity(); got != maxWindowOpacity || saved != maxWindowOpacity {
		t.Fatalf("恢复完全不透明失败：当前 %d，保存 %d", got, saved)
	}
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if got := a.windowOpacity(); got != minWindowOpacity {
		t.Fatalf("滑块下限不透明度为 %d，期望 %d", got, minWindowOpacity)
	}
	if !tt.HasText("窗口几乎看不见了") {
		t.Fatalf("不透明度为 0 时没有说明如何恢复：%q", tt.Texts())
	}
	next.loadSettings(file)
	if got := next.windowOpacity(); got != minWindowOpacity {
		t.Fatalf("下限不透明度持久化为 %d，期望 %d", got, minWindowOpacity)
	}
}

// 0% must be saved as such rather than falling back to the default, which is
// what a settings file without the field means.
func TestWindowOpacityZero(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	if got := a.windowOpacity(); got != maxWindowOpacity {
		t.Fatalf("默认不透明度为 %d，期望 %d", got, maxWindowOpacity)
	}
	a.setWindowOpacity(minWindowOpacity)
	a.saveSettings()
	next := &app{}
	next.loadSettings(file)
	if got := next.windowOpacity(); got != minWindowOpacity {
		t.Fatalf("重启后不透明度为 %d，期望 %d", got, minWindowOpacity)
	}
}

func TestLoadInvalidWindowTransparency(t *testing.T) {
	for _, tc := range []struct {
		data string
		want int // the opacity the dialog shows
	}{
		{`{}`, 100},                       // a file from before the setting
		{`{"windowTransparency":0}`, 100}, // fully opaque, as before
		{`{"windowTransparency":30}`, 70},
		{`{"windowTransparency":100}`, 0},
		{`{"windowTransparency":-5}`, 100},
		{`{"windowTransparency":101}`, 100},
	} {
		file := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(file, []byte(tc.data), 0o600); err != nil {
			t.Fatal(err)
		}
		a := &app{}
		a.loadSettings(file)
		if got := a.windowOpacity(); got != tc.want {
			t.Errorf("配置 %s 的不透明度为 %d，期望 %d", tc.data, got, tc.want)
		}
	}
}

// Changing only the bar's playback speed must save it for the next launch,
// including returning to normal speed after choosing 2x.
func TestPlaybackSpeedSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	for _, speed := range speeds {
		a.setSpeed(speed)
		a.saveSettings()
		next := &app{}
		next.loadSettings(file)
		if next.speed != speed || math.Float64frombits(next.speedBits.Load()) != speed {
			t.Fatalf("speed %v read back as %v", speed, next.speed)
		}
	}
}

// Existing settings without a speed stay at 1x; invalid values cannot reach
// the audio/video players, while a saved 2x setting is restored at startup.
func TestLoadPlaybackSpeed(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want float64
	}{
		{"legacy", `{}`, 1},
		{"zero", `{"playbackSpeed":0}`, 1},
		{"negative", `{"playbackSpeed":-2}`, 1},
		{"unsupported", `{"playbackSpeed":3}`, 1},
		{"double", `{"playbackSpeed":2}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &app{}
			a.loadSettings(file)
			if a.speed != tc.want || math.Float64frombits(a.speedBits.Load()) != tc.want || a.current().PlaybackSpeed != tc.want {
				t.Fatalf("speed: got %v, want %v", a.speed, tc.want)
			}
		})
	}
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(speed), func(t *testing.T) {
			a := &app{}
			a.setSpeed(speed)
			if a.speed != 1 || math.Float64frombits(a.speedBits.Load()) != 1 {
				t.Fatalf("invalid speed reached players: %v", a.speed)
			}
		})
	}
}

// Logged out, the dock and the settings offer the login; logged in, the
// settings name the account and offer to log out, and the dock does not.
func TestLoginEntries(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("登录") {
		t.Fatalf("logged out dock: %q", tt.Texts())
	}
	openAccount := func() {
		a.settingsOpen = true
		tt.Frame()
		if err := tt.Click("账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	openAccount()
	if !tt.HasText("没登录") || !tt.HasText("扫码登录") {
		t.Fatalf("logged out settings: %q", tt.Texts())
	}
	a.signedIn, a.me, a.settingsOpen = true, dy.User{Name: "小明"}, false
	tt.Frame()
	if tt.HasText("登录") {
		t.Fatalf("logged in dock: %q", tt.Texts())
	}
	openAccount()
	if !tt.HasText("小明") || !tt.HasText("退出登录") || tt.HasText("扫码登录") {
		t.Fatalf("logged in settings: %q", tt.Texts())
	}
}

// The login shows natively: the code's place and how the scan goes, a way
// out, and no page of Douyin's.
func TestLoginPanel(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	a.loginOpen, a.login = true, login{status: "已扫码，请在手机上确认登录"}
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("扫码登录抖音") || !tt.HasText("已扫码，请在手机上确认登录") {
		t.Fatalf("panel: %q", tt.Texts())
	}
	if err := tt.Click("以后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.loginOpen || tt.HasText("扫码登录抖音") {
		t.Fatal("以后再说 left it open")
	}
}

// Settings dropdown popups must paint an opaque panel background even though
// the window theme leaves Background transparent for the native video layer.
func TestSettingsSelectPopupBackgroundOpaque(t *testing.T) {
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true})
			a.orbit.theme = theme
			tt := newTester(a)
			tt.Frame()
			if err := tt.Click("弹幕"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("弹幕描边"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("45°投影") || !tt.HasText("无") {
				t.Fatalf("select popup did not open: %q", tt.Texts())
			}
			// Sample the right side of the unselected "无" row inside the popup
			// panel, where the underlying "不透明度" select box sits behind it.
			r, ok := tt.Find("无")
			if !ok {
				t.Fatal("missing 无 option")
			}
			want := paletteFor(theme == "dark", modeDouyin).popover
			img := tt.Image()
			px := img.RGBAAt(int(r.X+r.W+24), int(r.Y+r.H/2))
			diff := func(a, b uint8) int {
				if a > b {
					return int(a - b)
				}
				return int(b - a)
			}
			if diff(px.R, want.R) > 3 || diff(px.G, want.G) > 3 || diff(px.B, want.B) > 3 || px.A != 255 {
				t.Fatalf("theme=%s select popup pixel at (%d,%d) = rgba(%d,%d,%d,%d), want opaque popover rgb(%d,%d,%d)",
					theme, int(r.X+r.W+24), int(r.Y+r.H/2), px.R, px.G, px.B, px.A, want.R, want.G, want.B)
			}
		})
	}
}
