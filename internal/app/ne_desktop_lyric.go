package app

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/netease"
)

var (
	neIconLock   = strokeIcon(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>`)
	neIconUnlock = strokeIcon(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 9.9-1"/>`)
	neIconMinus  = strokeIcon(`<path d="M5 12h14"/>`)
	neIconPlus   = strokeIcon(`<path d="M5 12h14"/><path d="M12 5v14"/>`)
)

const (
	neDesktopLyricWidth       int     = 860
	neDesktopLyricDefaultSize float32 = 30
	neDesktopLyricMinSize     float32 = 20
	neDesktopLyricMaxSize     float32 = 48
)

// neLyricFontFamily 优先选用支持完整可变字重的无衬线中文字体（macOS 苹方 / Windows Noto Sans SC），
// 避免仅安装单字重 MiSans-Regular 时加粗发糊或独立桌词窗口回退微软雅黑。
func neLyricFontFamily() string {
	return "PingFang SC, Noto Sans SC, HarmonyOS Sans SC, Source Han Sans SC, MiSans, Microsoft YaHei UI, system-ui"
}

// neLyricRowAlpha 返回距离当前播放行 dist 行的歌词透明度梯度，贴近原版渐淡层次。
func neLyricRowAlpha(dist int) float32 {
	if dist <= 0 {
		return 1.0
	}
	switch dist {
	case 1:
		return 0.56
	case 2:
		return 0.46
	case 3:
		return 0.36
	default:
		return 0.24
	}
}

type neDesktopLyricTheme struct {
	name         string
	accent       ui.Color
	accentStroke ui.Color
	base         ui.Color
	stroke       ui.Color
	sub          ui.Color
}

var neDesktopLyricThemes = []neDesktopLyricTheme{
	{
		name:         "云红",
		accent:       ui.Hex("#ff5c5c"),
		accentStroke: ui.RGBA(38, 6, 8, 0.92),
		base:         ui.Hex("#f7f8fc"),
		stroke:       ui.RGBA(12, 14, 20, 0.92),
		sub:          ui.RGBA(242, 245, 252, 0.88),
	},
	{
		name:         "冰蓝",
		accent:       ui.Hex("#4cc9ff"),
		accentStroke: ui.RGBA(6, 24, 42, 0.92),
		base:         ui.Hex("#f4f8ff"),
		stroke:       ui.RGBA(10, 14, 22, 0.92),
		sub:          ui.RGBA(235, 244, 255, 0.88),
	},
	{
		name:         "流金",
		accent:       ui.Hex("#ffd166"),
		accentStroke: ui.RGBA(42, 26, 4, 0.92),
		base:         ui.Hex("#fffaf0"),
		stroke:       ui.RGBA(16, 14, 12, 0.92),
		sub:          ui.RGBA(255, 248, 232, 0.88),
	},
	{
		name:         "霜白",
		accent:       ui.Hex("#ffffff"),
		accentStroke: ui.RGBA(10, 12, 18, 0.94),
		base:         ui.RGBA(220, 226, 236, 0.74),
		stroke:       ui.RGBA(10, 12, 18, 0.86),
		sub:          ui.RGBA(232, 236, 244, 0.82),
	},
}

type neDesktopLyricState struct {
	win        *mygo.Window
	open       bool
	locked     bool
	resizing   bool
	fontSize   float32
	singleLine bool
	themeIdx   int
}

const (
	neDesktopLyricMinW = 380
	neDesktopLyricMaxW = 1600
	neDesktopLyricMinH = 84
	neDesktopLyricMaxH = 260
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// neClampDesktopLyricBounds 计算自绘边缘拖拽缩放后的窗口边界，确保宽高在 [380..1600]×[84..260] 内且拖左边时右边缘锚定不动。
func neClampDesktopLyricBounds(b mygo.Rectangle, dLeft, dRight, dBottom int) mygo.Rectangle {
	if dLeft != 0 {
		rightEdge := b.X + b.Width
		newW := clampInt(b.Width-dLeft, neDesktopLyricMinW, neDesktopLyricMaxW)
		b.X = rightEdge - newW
		b.Width = newW
	}
	if dRight != 0 {
		b.Width = clampInt(b.Width+dRight, neDesktopLyricMinW, neDesktopLyricMaxW)
	}
	if dBottom != 0 {
		b.Height = clampInt(b.Height+dBottom, neDesktopLyricMinH, neDesktopLyricMaxH)
	}
	return b
}

func (a *app) neDesktopLyricFontSize() float32 {
	if a.ne == nil || a.ne.desktopLyric.fontSize < neDesktopLyricMinSize {
		return neDesktopLyricDefaultSize
	}
	return a.ne.desktopLyric.fontSize
}

func neDesktopLyricThemeAt(idx int) neDesktopLyricTheme {
	if len(neDesktopLyricThemes) == 0 {
		return neDesktopLyricTheme{name: "云红", accent: ui.Hex("#ff5c5c"), base: white, stroke: ui.RGBA(0, 0, 0, 0.9), sub: white}
	}
	i := idx % len(neDesktopLyricThemes)
	if i < 0 {
		i += len(neDesktopLyricThemes)
	}
	return neDesktopLyricThemes[i]
}

func neDesktopLyricWindowSize(fontSz float32, singleLine bool) (int, int) {
	if fontSz < neDesktopLyricMinSize {
		fontSz = neDesktopLyricDefaultSize
	}
	if fontSz > neDesktopLyricMaxSize {
		fontSz = neDesktopLyricMaxSize
	}
	// 顶部固定工具栏槽位 38 + 主行高度 + 可选副行高度 + 上下余量 14。
	h := 38 + int(fontSz*1.52) + 12 + 14
	if !singleLine {
		subH := max(28, int(fontSz*0.72*1.48)+8)
		h += subH
	}
	return neDesktopLyricWidth, h
}

func neDesktopLyricDefaultPos(winW, winH int) *mygo.Point {
	wa := mygo.Screen.PrimaryDisplay().WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		return nil
	}
	x := wa.X + (wa.Width-winW)/2
	y := max(wa.Y, wa.Y+wa.Height-winH-28)
	return &mygo.Point{X: x, Y: y}
}

func (a *app) neResizeDesktopLyric() {
	if a.ne == nil {
		return
	}
	dl := &a.ne.desktopLyric
	if dl.win == nil {
		return
	}
	b := dl.win.Bounds()
	// 保留用户手动拉好的窗口宽度，仅在高度不足或切换单/双行时调整高度。
	curW := b.Width
	if curW < 380 {
		curW = neDesktopLyricWidth
	}
	_, targetH := neDesktopLyricWindowSize(a.neDesktopLyricFontSize(), dl.singleLine)
	if targetH < 84 {
		targetH = 84
	}
	if targetH > 260 {
		targetH = 260
	}
	newY := b.Y + (b.Height - targetH)
	if wa := mygo.Screen.PrimaryDisplay().WorkArea; wa.Width > 0 && wa.Height > 0 {
		if newY < wa.Y {
			newY = wa.Y
		}
		if newY+targetH > wa.Y+wa.Height {
			newY = max(wa.Y, wa.Y+wa.Height-targetH)
		}
	}
	dl.win.SetSize(curW, targetH)
	dl.win.SetPosition(b.X, newY)
	dl.win.Invalidate()
}

func (a *app) neToggleDesktopLyric() {
	n := a.ensureNE()
	if n.desktopLyric.open {
		a.neCloseDesktopLyric()
		return
	}
	a.neOpenDesktopLyric()
}

func (a *app) neOpenDesktopLyric() {
	n := a.ensureNE()
	if n.desktopLyric.fontSize < neDesktopLyricMinSize {
		n.desktopLyric.fontSize = neDesktopLyricDefaultSize
	}
	n.desktopLyric.open = true
	n.desktopLyric.locked = false
	if a.win == nil {
		// 测试/无窗口环境下仅维护状态。
		return
	}
	if n.desktopLyric.win != nil {
		n.desktopLyric.win.SetIgnoreMouseEvents(false)
		n.desktopLyric.win.SetAlwaysOnTop(true)
		n.desktopLyric.win.Show()
		n.desktopLyric.win.Invalidate()
		return
	}
	winW, winH := neDesktopLyricWindowSize(a.neDesktopLyricFontSize(), n.desktopLyric.singleLine)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           tl("MyNetease 桌面歌词"),
		Width:           winW,
		Height:          winH,
		Position:        neDesktopLyricDefaultPos(winW, winH),
		StateKey:        "ne-desktop-lyric-v3",
		Panel:           runtime.GOOS == "windows", // 不占任务栏与 Alt+Tab
		Frameless:       true,
		Transparent:     true,
		DisableShadow:   true,
		DisableResize:   true, // 禁用系统 WS_THICKFRAME 彻底消除 Windows 11 1px 灰框，改由内部透明手柄自绘缩放
		CornerRadius:    0,    // 圆角由内部悬停底板绘制，避免 DWM 添加系统边框或阴影
		AlwaysOnTop:     true,
		BackgroundColor: "transparent",
		Content:         ui.View(a.neDesktopLyricView),
	})
	w.OnClosed(func() {
		if a.ne != nil && a.ne.desktopLyric.win == w {
			a.ne.desktopLyric.win = nil
			a.ne.desktopLyric.open = false
			a.ne.desktopLyric.locked = false
			a.redraw()
		}
	})
	n.desktopLyric.win = w
	a.redraw()
}

func (a *app) neCloseDesktopLyric() {
	if a.ne == nil {
		return
	}
	dl := &a.ne.desktopLyric
	dl.open = false
	dl.locked = false
	if dl.win != nil {
		w := dl.win
		dl.win = nil
		w.SetIgnoreMouseEvents(false)
		w.Destroy()
	}
	a.redraw()
}

func (a *app) neSetDesktopLyricLocked(locked bool) {
	if a.ne == nil {
		return
	}
	dl := &a.ne.desktopLyric
	dl.locked = locked
	if dl.win != nil {
		dl.win.SetIgnoreMouseEvents(locked)
		dl.win.Invalidate()
	}
	if locked {
		a.toast = "桌面歌词已锁定穿透（在主窗口底栏点击🔓解锁）"
	} else {
		a.toast = "桌面歌词已解锁"
	}
	a.redraw()
}

func (a *app) neInvalidateDesktopLyric() {
	if a.ne != nil && a.ne.desktopLyric.win != nil {
		a.ne.desktopLyric.win.Invalidate()
	}
}

func neDesktopLyricLineProgress(lines []netease.LyricLine, idx, posMs, songDurMs int) float32 {
	if idx < 0 || idx >= len(lines) {
		return 0
	}
	startMs := lines[idx].TimeMs
	var endMs int
	if idx+1 < len(lines) {
		endMs = lines[idx+1].TimeMs
	} else if songDurMs > startMs {
		endMs = max(startMs+3500, min(songDurMs, startMs+8000))
	} else {
		endMs = startMs + 5000
	}
	span := endMs - startMs
	if span <= 0 {
		return 1
	}
	p := float32(posMs-startMs) / float32(span)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

func neDesktopLyricContent(n *neApp) (mainLine, subLine string, progress float32) {
	if n == nil || !n.player.active || n.player.song.ID == "" {
		return "网易云音乐 · 听见好时光", "", 0
	}
	pl := &n.player
	dl := &n.desktopLyric
	lines := n.lyrics.lines
	idx := n.lyrics.activeIdx
	if len(lines) == 0 || idx < 0 || idx >= len(lines) {
		mainLine = xmFirstNonEmpty(pl.song.Name, "正在播放")
		if !dl.singleLine {
			subLine = pl.song.Artist
		}
		return mainLine, subLine, 0
	}

	mainLine = lines[idx].Text
	posMs := int(pl.position().Milliseconds())
	durMs := int(pl.duration().Milliseconds())
	progress = neDesktopLyricLineProgress(lines, idx, posMs, durMs)
	if !dl.singleLine {
		bilingual := n.svc == nil || n.svc.BilingualLyric()
		if bilingual && lines[idx].Trans != "" {
			subLine = lines[idx].Trans
		} else if idx+1 < len(lines) {
			subLine = lines[idx+1].Text
		}
	}
	return mainLine, subLine, progress
}

func neDLToolPill(c *ui.Context, key, label string, active bool) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).Row().Height(22).PaddingX(7).Radius(6).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).Label(rawStr(label))
	switch {
	case active:
		btn.Background(ui.RGBA(255, 92, 92, 0.28)).Border(1, ui.RGBA(255, 110, 110, 0.45))
	case btn.Hovered():
		btn.Background(white.Alpha(0.18))
	default:
		btn.Background(white.Alpha(0.08))
	}
	btn.Children(func() {
		rawText(c, label).FontSize(11).FontWeight(onOff(active, 700, 500)).
			TextColor(onOff(active, ui.Hex("#ffd4d4"), white.Alpha(0.92))).SingleLine()
	})
	return btn
}

func neDLIconBtn(c *ui.Context, key string, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	btn := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(6).
		Center().FocusRing(false).Label(rawStr(label))
	if btn.Hovered() {
		btn.Background(white.Alpha(0.18))
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(size, size).TextColor(color)
	})
	return btn
}

func (a *app) neDesktopLyricView(c *ui.Context) {
	// mygo/ui 的 Root 默认填充主题背景色（浅色模式下为纯白），必须显式设为透明才能透出桌面。
	c.Root().Background(ui.Transparent)
	n := a.ne
	if n == nil {
		return
	}
	// 独立 30fps 节拍：即使主窗口最小化或切到其他模式，桌词仍平滑推进且不自触发死循环。
	if a.neActivelyPlaying() {
		a.neTickCore(false)
		c.After(33 * time.Millisecond)
	}

	pl := &n.player
	dl := &n.desktopLyric
	th := neDesktopLyricThemeAt(dl.themeIdx)
	mainLine, subLine, progress := neDesktopLyricContent(n)
	fontSz := a.neDesktopLyricFontSize()
	strokeW := max(float32(1.6), fontSz*0.068)
	bilingual := n.svc == nil || n.svc.BilingualLyric()

	root := ui.Box(c.Key("ne-dl-root")).Fill().Font(neLyricFontFamily()).Radius(14).Clip()
	hovered := !dl.locked && (root.Hovered() || dl.resizing)
	if hovered {
		root.Background(ui.RGBA(16, 18, 26, 0.76)).Border(1, ui.RGBA(255, 255, 255, 0.14))
	} else {
		root.Background(ui.Transparent)
	}
	if !dl.locked {
		root.DragWindow()
	}

	root.Children(func() {
		ui.Column(c).Fill().Padding(6, 16, 8, 16).Gap(2).Children(func() {
			// 顶部固定 32px 工具栏槽位：非悬停时保留占位，确保悬停前后歌词零跳动。
			ui.Row(c.Key("ne-dl-bar-slot")).Height(32).Gap(5).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if !hovered {
					return
				}
				if neDLIconBtn(c, "ne-dl-home", neIconMusicNote, 13, ui.Hex("#ff6b6b"), "打开主窗口").Clicked() {
					if a.win != nil {
						a.win.Restore()
						a.win.Show()
						a.win.Focus()
					}
					a.switchMode(modeNetease)
				}
				if neDLIconBtn(c, "ne-dl-prev", xmIconPrevTrack, 13, white.Alpha(0.92), "上一首").Clicked() {
					a.neStepTrack(-1)
				}
				if neDLIconBtn(c, "ne-dl-play", onOff(pl.paused, iconPlay, iconPause), 13.5, white, onOff(pl.paused, "播放", "暂停")).Clicked() {
					a.neTogglePlay()
				}
				if neDLIconBtn(c, "ne-dl-next", xmIconNextTrack, 13, white.Alpha(0.92), "下一首").Clicked() {
					a.neStepTrack(1)
				}

				ui.Box(c).Width(1).Height(13).Margin(0, 3).Background(white.Alpha(0.22))

				if neDLToolPill(c, "ne-dl-lines", onOff(dl.singleLine, "单行", "双行"), !dl.singleLine).Clicked() {
					dl.singleLine = !dl.singleLine
					a.neResizeDesktopLyric()
				}
				if n.svc != nil {
					if neDLToolPill(c, "ne-dl-trans", "译", bilingual).Clicked() {
						n.svc.SetBilingualLyric(!bilingual)
					}
				}
				colorBtn := ui.ButtonBase(c.Key("ne-dl-theme")).Row().Height(22).PaddingX(7).Gap(4).Radius(6).
					AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).Label(rawStr("切换歌词配色"))
				if colorBtn.Hovered() {
					colorBtn.Background(white.Alpha(0.18))
				} else {
					colorBtn.Background(white.Alpha(0.08))
				}
				colorBtn.Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(th.accent)
					rawText(c, th.name).FontSize(11).FontWeight(500).TextColor(white.Alpha(0.92)).SingleLine()
				})
				if colorBtn.Clicked() {
					dl.themeIdx = (dl.themeIdx + 1) % len(neDesktopLyricThemes)
				}
				if neDLIconBtn(c, "ne-dl-smaller", neIconMinus, 13, white.Alpha(0.9), "减小字号").Clicked() {
					dl.fontSize = max(neDesktopLyricMinSize, a.neDesktopLyricFontSize()-2)
					a.neResizeDesktopLyric()
				}
				if neDLIconBtn(c, "ne-dl-larger", neIconPlus, 13, white.Alpha(0.9), "增大字号").Clicked() {
					dl.fontSize = min(neDesktopLyricMaxSize, a.neDesktopLyricFontSize()+2)
					a.neResizeDesktopLyric()
				}

				ui.Box(c).Width(1).Height(13).Margin(0, 3).Background(white.Alpha(0.22))

				if neDLIconBtn(c, "ne-dl-lock", neIconLock, 13, white.Alpha(0.92), "锁定鼠标穿透").Clicked() {
					a.neSetDesktopLyricLocked(true)
				}
				if neDLIconBtn(c, "ne-dl-close", iconClose, 13, white.Alpha(0.92), "关闭桌面歌词").Clicked() {
					a.neCloseDesktopLyric()
				}
			})

			// 歌词展示区：宽度随窗口实时拉伸自适应，外层不对描边做裁切，卡拉 OK 高亮通过 ClipInsetPercent 平滑扫色。
			winW, _ := c.Size()
			if winW <= 0 {
				winW = float32(neDesktopLyricWidth)
			}
			lyricMaxW := max(float32(240), winW-36)
			ui.Column(c).Grow(1).Center().Gap(2).Children(func() {
				ui.Box(c.Key("ne-dl-main-wrap")).MaxWidth(lyricMaxW).Children(func() {
					rawText(c, mainLine).
						Padding(3, 6).
						FontSize(fontSz).FontWeight(600).
						LetterSpacing(0.6).
						SingleLine().
						TextColor(th.base).
						TextStroke(strokeW, th.stroke).
						TextShadow(0, 2, 5, ui.RGBA(0, 0, 0, 0.56))
					if progress > 0.001 {
						rightInset := (1 - progress) * 100
						ui.Box(c.Key("ne-dl-main-hi")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
							ClipInsetPercent(0, rightInset, 0, 0, 0).Children(func() {
							rawText(c, mainLine).
								Padding(3, 6).
								FontSize(fontSz).FontWeight(600).
								LetterSpacing(0.6).
								SingleLine().
								TextColor(th.accent).
								TextStroke(strokeW, th.accentStroke)
						})
					}
				})
				if !dl.singleLine && subLine != "" {
					rawText(c, subLine).
						Padding(1, 6).
						FontSize(max(13, fontSz*0.64)).FontWeight(500).
						LetterSpacing(0.45).
						TextColor(th.sub).
						TextAlign(ui.Center).
						SingleLine().
						TextStroke(max(1.2, fontSz*0.048), th.stroke).
						TextShadow(0, 1, 4, ui.RGBA(0, 0, 0, 0.54))
				}
			})
		})

		// 自绘透明边缘拖拽缩放手柄：彻底摆脱 Windows DWM 1px 系统灰框，同时支持自由拉宽/拉高。
		if !dl.locked {
			anyHeld := false
			applyResize := func(el ui.Element, useLeft, useRight, useBottom bool) {
				dx, dy, held := el.Dragged()
				if !held {
					return
				}
				anyHeld = true
				if dl.win == nil {
					return
				}
				dL, dR, dB := 0, 0, 0
				if useLeft {
					dL = int(math.Round(float64(dx)))
				}
				if useRight {
					dR = int(math.Round(float64(dx)))
				}
				if useBottom {
					dB = int(math.Round(float64(dy)))
				}
				if dL == 0 && dR == 0 && dB == 0 {
					return
				}
				dl.win.SetBounds(neClampDesktopLyricBounds(dl.win.Bounds(), dL, dR, dB))
			}

			leftEdge := ui.Box(c.Key("ne-dl-rs-l")).Absolute().Left(0).Top(8).Bottom(10).Width(8).ZIndex(20).Cursor(ui.CursorResizeEW)
			applyResize(leftEdge, true, false, false)

			rightEdge := ui.Box(c.Key("ne-dl-rs-r")).Absolute().Right(0).Top(8).Bottom(10).Width(8).ZIndex(20).Cursor(ui.CursorResizeEW)
			applyResize(rightEdge, false, true, false)

			bottomEdge := ui.Box(c.Key("ne-dl-rs-b")).Absolute().Left(10).Right(10).Bottom(0).Height(8).ZIndex(20).Cursor(ui.CursorResizeNS)
			applyResize(bottomEdge, false, false, true)

			blCorner := ui.Box(c.Key("ne-dl-rs-bl")).Absolute().Left(0).Bottom(0).Size(12, 12).ZIndex(21).Cursor(ui.CursorResizeNESW)
			applyResize(blCorner, true, false, true)

			brCorner := ui.Box(c.Key("ne-dl-rs-br")).Absolute().Right(0).Bottom(0).Size(12, 12).ZIndex(21).Cursor(ui.CursorResizeNWSE)
			applyResize(brCorner, false, true, true)

			if dl.resizing != anyHeld {
				dl.resizing = anyHeld
				c.Invalidate()
			}
		} else {
			dl.resizing = false
		}
	})
}
