package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/netease"
)

const neQRPollInterval = 2 * time.Second

type neAuthTab uint8

const (
	neAuthTabQR neAuthTab = iota
	neAuthTabCookie
)

type neAuthState struct {
	open bool
	tab  neAuthTab

	qrKey     string
	qrBmp     *ui.Bitmap
	qrLoading bool
	qrStatus  netease.QRStatus
	qrMsg     string
	qrErr     string
	qrGen     int
	qrCancel  context.CancelFunc

	cookieInput string
	cookieBox   ui.Handle
	cookieBusy  bool
	cookieErr   string
	cookieGen   int
}

func (a *app) neModalOpen() bool {
	if a.mode != modeNetease || a.ne == nil {
		return false
	}
	return a.ne.auth.open || a.ne.accountOpen
}

func (a *app) neTopRight(c *ui.Context, nameW float32) {
	n := a.ne
	if n == nil {
		return
	}
	if n.signedIn {
		nick := xmFirstNonEmpty(n.session.Nickname, "已登录")
		btn := ui.ButtonBase(c.Key("ne-account")).Height(32).Padding(0, onOff(nameW > 0 || n.session.IsVIP, float32(11), 5), 0, 5).Gap(7).Radius(16).
			AlignItems(ui.Center).FocusRing(false).Label(rawStr(nick))
		on := n.accountOpen
		btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
			Border(1, onOff(on || n.session.IsVIP, pal.accent.Alpha(0.55), pal.pillBorder)).Children(func() {
			a.neAvatar(c, n, n.session.AvatarURL, nick, 22)
			if nameW > 0 {
				rawText(c, nick).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
			}
			if n.session.IsVIP {
				ui.Row(c).Height(16).PaddingX(5).Radius(4).AlignItems(ui.Center).Background(pal.accent.Alpha(0.16)).Children(func() {
					ui.Text(c, "VIP").FontSize(9.5).FontWeight(700).TextColor(pal.accent).SingleLine()
				})
			}
		})
		if btn.Clicked() {
			n.accountOpen = !n.accountOpen
		}
		return
	}
	if n.svc != nil {
		btn := ui.ButtonBase(c.Key("ne-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
			AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
		btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
			ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
			ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
		})
		if btn.Clicked() {
			a.neOpenLogin()
		}
	}
}

func (a *app) neAccountRow(c *ui.Context, row func(title, desc string, control func())) {
	n := a.ne
	status := "未登录（支持扫码或粘贴 Cookie 登录，无缝同步红心、每日推荐与无损音质）"
	if n != nil && n.signedIn {
		status = "已登录：" + xmFirstNonEmpty(n.session.Nickname, n.session.UserID)
		if n.session.IsVIP {
			status += "（VIP）"
		}
	}
	row("网易云账号", status, func() {
		if n != nil && n.signedIn {
			if ui.Button(c.Key("ne-settings-logout"), tl("退出登录")).Clicked() {
				a.neLogout()
			}
			return
		}
		if ui.Button(c.Key("ne-settings-login"), tl("登录网易云")).Clicked() {
			a.settingsOpen = false
			a.switchMode(modeNetease)
			a.neOpenLogin()
		}
	})
}

func (a *app) neOpenLogin() {
	n := a.ensureNE()
	if n.svc == nil {
		return
	}
	n.accountOpen = false
	n.auth.open = true
	n.auth.tab = neAuthTabQR
	n.auth.cookieErr = ""
	a.neStartQR()
}

func (a *app) neCloseLogin() {
	if a.ne == nil {
		return
	}
	a.neStopQR()
	a.ne.auth.open = false
	a.ne.auth.cookieBusy = false
	a.ne.auth.cookieErr = ""
}

func (a *app) neStopQR() {
	if a.ne == nil {
		return
	}
	n := a.ne
	n.auth.qrGen++
	if n.auth.qrCancel != nil {
		n.auth.qrCancel()
		n.auth.qrCancel = nil
	}
}

func (a *app) neStartQR() {
	n := a.ensureNE()
	if n.svc == nil {
		return
	}
	a.neStopQR()
	gen := n.auth.qrGen
	ctx, cancel := context.WithCancel(context.Background())
	n.auth.qrCancel = cancel
	n.auth.qrKey = ""
	n.auth.qrBmp = nil
	n.auth.qrLoading = true
	n.auth.qrStatus = netease.QRWaiting
	n.auth.qrMsg = "正在获取登录二维码…"
	n.auth.qrErr = ""
	svc := n.svc

	go func() {
		sctx, scancel := context.WithTimeout(ctx, 12*time.Second)
		qr, err := svc.StartQRLogin(sctx)
		scancel()
		var bmp *ui.Bitmap
		if err == nil && qr.URL != "" {
			if pngBytes, perr := qrcode.Encode(qr.URL, qrcode.Medium, 256); perr == nil {
				if decoded, derr := ui.DecodeBitmap(pngBytes); derr == nil {
					bmp = decoded
				}
			}
		}
		a.post(func() {
			if a.ne != n || n.auth.qrGen != gen || !n.auth.open {
				return
			}
			n.auth.qrLoading = false
			if err != nil {
				n.auth.qrErr = err.Error()
				n.auth.qrMsg = ""
				return
			}
			n.auth.qrKey = qr.Key
			n.auth.qrBmp = bmp
			n.auth.qrMsg = "请使用手机网易云音乐 App 扫码登录"
			go a.nePollQRLoop(ctx, n, svc, gen, qr.Key)
		})
	}()
}

func (a *app) nePollQRLoop(ctx context.Context, n *neApp, svc netease.Service, gen int, key string) {
	t := time.NewTicker(neQRPollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
			res, err := svc.PollQRLogin(pctx, key)
			pcancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				continue
			}
			done := false
			a.post(func() {
				if a.ne != n || n.auth.qrGen != gen || !n.auth.open {
					done = true
					return
				}
				n.auth.qrStatus = res.Status
				n.auth.qrMsg = res.Message
				switch res.Status {
				case netease.QRConfirmed:
					a.neOnSignedIn(svc.CurrentSession())
					a.neCloseLogin()
					a.toast = "已登录网易云：" + xmFirstNonEmpty(n.session.Nickname, "用户")
					done = true
				case netease.QRExpired, netease.QRFailed:
					n.auth.qrErr = res.Message
					done = true
				}
			})
			if done || res.Status == netease.QRConfirmed || res.Status == netease.QRExpired || res.Status == netease.QRFailed {
				return
			}
		}
	}
}

func (a *app) neSubmitCookie() {
	n := a.ensureNE()
	if n.svc == nil || n.auth.cookieBusy {
		return
	}
	raw := strings.TrimSpace(n.auth.cookieInput)
	if raw == "" {
		n.auth.cookieErr = "请先粘贴 MUSIC_U 或完整的网易云 Cookie"
		return
	}
	n.auth.cookieBusy = true
	n.auth.cookieErr = ""
	n.auth.cookieGen++
	gen := n.auth.cookieGen
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		sess, err := svc.ImportCookie(ctx, raw)
		cancel()
		a.post(func() {
			if a.ne != n || n.auth.cookieGen != gen {
				return
			}
			n.auth.cookieBusy = false
			if err != nil {
				n.auth.cookieErr = err.Error()
				return
			}
			n.auth.cookieInput = ""
			a.neOnSignedIn(sess)
			a.neCloseLogin()
			a.toast = "已登录网易云：" + xmFirstNonEmpty(sess.Nickname, "用户")
		})
	}()
}

func (a *app) neOnSignedIn(sess netease.Session) {
	n := a.ne
	if n == nil {
		return
	}
	n.signedIn = true
	n.session = sess
	n.mineLoaded = false
	n.discoverLoaded = false
	a.neLoadLikeList()
	a.neLoadDiscover(true)
	if n.root == neRootMine {
		a.neLoadMine(true)
	}
	if n.root == neRootHistory {
		a.neLoadHistory(true)
	}
}

func (a *app) neLogout() {
	n := a.ne
	if n == nil || n.svc == nil || n.logoutBusy {
		return
	}
	n.logoutBusy = true
	_ = n.svc.Logout()
	n.logoutBusy = false
	n.signedIn = false
	n.session = netease.Session{}
	n.accountOpen = false
	n.userPlaylists = nil
	n.mineLoaded = false
	n.discoverLoaded = false
	a.toast = "已退出网易云账号"
	a.neLoadDiscover(true)
}

func (a *app) neDialogs(c *ui.Context) {
	n := a.ne
	if n == nil {
		return
	}
	if n.auth.open {
		a.neLoginDialog(c, n)
	}
	if n.accountOpen {
		a.neAccountDialog(c, n)
	}
}

func (a *app) neLoginDialog(c *ui.Context, n *neApp) {
	ui.Box(c.Key("ne-auth-backdrop")).Absolute().Fill().ZIndex(90).
		Background(ui.RGBA(0, 0, 0, 0.48)).Center().
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				return true
			}
			return false
		}).Children(func() {
		ui.Column(c.Key("ne-auth-card")).Width(420).Padding(20, 22).Gap(14).Radius(16).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 24, 60, -12, pal.cardShadow).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				if neteaseLogo != nil {
					ui.Image(c, neteaseLogo).Size(24, 24).Radius(6).Fit(ui.Cover)
				}
				ui.Text(c, tl("登录网易云")).FontSize(16.5).FontWeight(700).TextColor(pal.strong).Grow(1)
				if iconButton(c.Key("ne-auth-close"), iconClose, 16, pal.muted, "关闭").Clicked() {
					a.neCloseLogin()
				}
			})

			ui.Row(c).Gap(8).Children(func() {
				if fqFilterChip(c, "ne-auth-tab:qr", "扫码登录", n.auth.tab == neAuthTabQR, false).Clicked() {
					if n.auth.tab != neAuthTabQR {
						n.auth.tab = neAuthTabQR
						a.neStartQR()
					}
				}
				if fqFilterChip(c, "ne-auth-tab:cookie", "Cookie 导入", n.auth.tab == neAuthTabCookie, false).Clicked() {
					if n.auth.tab != neAuthTabCookie {
						a.neStopQR()
						n.auth.tab = neAuthTabCookie
					}
				}
			})

			if n.auth.tab == neAuthTabQR {
				ui.Column(c).AlignItems(ui.Center).Gap(10).Padding(8, 0).Children(func() {
					frame := ui.Box(c).Size(210, 210).Radius(12).Background(white).Border(1, pal.hairline).Center().Clip()
					frame.Children(func() {
						switch {
						case n.auth.qrBmp != nil:
							ui.Image(c, n.auth.qrBmp).Size(194, 194).Fit(ui.Contain)
						case n.auth.qrLoading:
							ui.Text(c, tl("生成二维码中…")).FontSize(12.5).TextColor(pal.muted)
						default:
							ui.Text(c, tl("二维码不可用")).FontSize(12.5).TextColor(pal.muted)
						}
					})
					if n.auth.qrErr != "" {
						rawText(c, n.auth.qrErr).FontSize(12.5).TextColor(pal.accent).TextAlign(ui.Center)
						if ui.Button(c.Key("ne-qr-retry"), tl("刷新二维码")).Clicked() {
							a.neStartQR()
						}
					} else if n.auth.qrMsg != "" {
						rawText(c, n.auth.qrMsg).FontSize(12.5).TextColor(pal.muted).TextAlign(ui.Center)
					}
				})
				return
			}

			ui.Column(c).Gap(10).Children(func() {
				ui.Text(c, tl("粘贴浏览器 MUSIC_U 值或完整网易云 Cookie 请求头")).FontSize(12.5).TextColor(pal.muted)
				ui.TextInput(c.Key("ne-cookie-in"), &n.auth.cookieInput).Bind(&n.auth.cookieBox).
					Placeholder("MUSIC_U=...").Height(38).FontSize(13).Label(tl("网易云 Cookie 输入框"))
				if n.auth.cookieErr != "" {
					rawText(c, n.auth.cookieErr).FontSize(12).TextColor(pal.accent)
				}
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c.Key("ne-cookie-paste"), tl("从剪贴板粘贴")).Clicked() {
						if txt := strings.TrimSpace(mygo.Clipboard.ReadText()); txt != "" {
							n.auth.cookieInput = txt
						}
					}
					submit := ui.ButtonBase(c.Key("ne-cookie-go")).Height(32).PaddingX(14).Radius(8).Center().
						Background(pal.accent).Disabled(n.auth.cookieBusy).Label(tl("导入并登录"))
					submit.Children(func() {
						lbl := onOff(n.auth.cookieBusy, "验证中…", "导入并登录")
						ui.Text(c, tl(lbl)).FontSize(12.5).FontWeight(600).TextColor(white)
					})
					if submit.Clicked() {
						a.neSubmitCookie()
					}
				})
			})
		})
	})
}

func (a *app) neAccountDialog(c *ui.Context, n *neApp) {
	ui.Box(c.Key("ne-acc-backdrop")).Absolute().Fill().ZIndex(88).
		Background(ui.RGBA(0, 0, 0, 0.25)).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				n.accountOpen = false
				return true
			}
			return false
		})
	ui.Column(c.Key("ne-acc-card")).Absolute().Top(topBarHeight+6).Right(16).Width(280).Padding(16).Gap(12).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 16, 40, -10, pal.cardShadow).ZIndex(90).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			a.neAvatar(c, n, n.session.AvatarURL, n.session.Nickname, 42)
			ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
				rawText(c, xmFirstNonEmpty(n.session.Nickname, "网易云用户")).FontSize(14.5).FontWeight(700).TextColor(pal.strong).SingleLine()
				tier := onOff(n.session.IsVIP, "黑胶 VIP 会员", "普通账号")
				ui.Text(c, tl(tier)).FontSize(11.5).TextColor(onOff(n.session.IsVIP, pal.accent, pal.muted)).SingleLine()
			})
		})
		ui.Box(c).Height(1).Background(pal.hairline)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("ne-acc-close"), tl("关闭")).Clicked() {
				n.accountOpen = false
			}
			if ui.Button(c.Key("ne-acc-logout"), tl("退出登录")).Clicked() {
				a.neLogout()
			}
		})
	})
}
