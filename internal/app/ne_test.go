package app

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
	"douyin/internal/netease"
)

type fakeNEService struct {
	loggedIn bool
	session  netease.Session
	quality  netease.QualityLevel
	biling   bool
	playMode netease.PlayMode
	liked    map[string]bool
	rec      []netease.Playlist
	tops     []netease.Playlist
	newSongs []netease.Song
	detail   []netease.Song
	lyrics   []netease.LyricLine
	comments netease.CommentPage
}

func (f *fakeNEService) MediaClient() *http.Client                { return http.DefaultClient }
func (f *fakeNEService) LoggedIn() bool                           { return f.loggedIn }
func (f *fakeNEService) CurrentSession() netease.Session          { return f.session }
func (f *fakeNEService) PreferredQuality() netease.QualityLevel   { return f.quality }
func (f *fakeNEService) SetPreferredQuality(q netease.QualityLevel) { f.quality = q }
func (f *fakeNEService) BilingualLyric() bool                     { return f.biling }
func (f *fakeNEService) SetBilingualLyric(on bool)                { f.biling = on }
func (f *fakeNEService) PlayMode() netease.PlayMode               { return f.playMode }
func (f *fakeNEService) SetPlayMode(m netease.PlayMode)           { f.playMode = m }
func (f *fakeNEService) RefreshAccount(context.Context) (netease.Session, error) {
	return f.session, nil
}
func (f *fakeNEService) StartQRLogin(context.Context) (netease.QRStart, error) {
	return netease.QRStart{Key: "k", URL: "https://music.163.com/login?codekey=k"}, nil
}
func (f *fakeNEService) PollQRLogin(context.Context, string) (netease.QRPoll, error) {
	return netease.QRPoll{Status: netease.QRWaiting}, nil
}
func (f *fakeNEService) ImportCookie(context.Context, string) (netease.Session, error) {
	return f.session, nil
}
func (f *fakeNEService) Logout() error { f.loggedIn = false; return nil }
func (f *fakeNEService) PersonalizedPlaylists(context.Context, int) ([]netease.Playlist, error) {
	return f.rec, nil
}
func (f *fakeNEService) Toplists(context.Context) ([]netease.Playlist, error) { return f.tops, nil }
func (f *fakeNEService) NewSongs(context.Context, int) ([]netease.Song, error) {
	return f.newSongs, nil
}
func (f *fakeNEService) Playlists(context.Context, string, bool, int, int) ([]netease.Playlist, bool, error) {
	return f.rec, false, nil
}
func (f *fakeNEService) PlaylistDetail(_ context.Context, id string) (netease.Playlist, []netease.Song, error) {
	return netease.Playlist{ID: id, Name: "飙升榜", TrackCount: len(f.detail)}, f.detail, nil
}
func (f *fakeNEService) AlbumDetail(_ context.Context, id string) (netease.AlbumDetail, error) {
	return netease.AlbumDetail{ID: id, Name: "测试专辑", Songs: f.detail}, nil
}
func (f *fakeNEService) ArtistTopSongs(_ context.Context, id string) (netease.ArtistDetail, error) {
	return netease.ArtistDetail{ID: id, Name: "测试歌手", Songs: f.detail}, nil
}
func (f *fakeNEService) UserPlaylists(context.Context) ([]netease.Playlist, error) {
	return f.rec, nil
}
func (f *fakeNEService) DailySongs(context.Context) ([]netease.Song, error)  { return f.newSongs, nil }
func (f *fakeNEService) PersonalFM(context.Context) ([]netease.Song, error)  { return f.newSongs, nil }
func (f *fakeNEService) SimiSongs(context.Context, string) ([]netease.Song, error) {
	return f.newSongs, nil
}
func (f *fakeNEService) CloudSongs(context.Context, int) ([]netease.Song, error) {
	return f.newSongs, nil
}
func (f *fakeNEService) RecentSongs(context.Context, int) ([]netease.Song, error) {
	return f.newSongs, nil
}
func (f *fakeNEService) Search(context.Context, string, netease.SearchType, int, int) (netease.SearchResult, error) {
	return netease.SearchResult{Songs: f.detail}, nil
}
func (f *fakeNEService) Suggest(context.Context, string) (netease.SearchSuggest, error) {
	return netease.SearchSuggest{}, nil
}
func (f *fakeNEService) ResolvePlay(context.Context, string, netease.QualityLevel) (netease.PlaySource, error) {
	return netease.PlaySource{
		URL:          "https://example.com/song.mp3",
		Format:       "mp3",
		Level:        netease.QualityExHigh,
		QualityLabel: "320k",
		DurationSec:  180,
	}, nil
}
func (f *fakeNEService) Lyrics(context.Context, string) ([]netease.LyricLine, error) {
	return f.lyrics, nil
}
func (f *fakeNEService) SongComments(context.Context, string, int, int) (netease.CommentPage, error) {
	return f.comments, nil
}
func (f *fakeNEService) IsLiked(songID string) bool { return f.liked[songID] }
func (f *fakeNEService) LoadLikeList(context.Context) error { return nil }
func (f *fakeNEService) LikeSong(_ context.Context, songID string, like bool) error {
	if f.liked == nil {
		f.liked = map[string]bool{}
	}
	f.liked[songID] = like
	return nil
}
func (f *fakeNEService) SubscribePlaylist(context.Context, string, bool) error { return nil }
func (f *fakeNEService) Close() error                                          { return nil }

type fakeNEAudio struct {
	playing bool
	pos     time.Duration
	dur     time.Duration
}

func (f *fakeNEAudio) Play()                     { f.playing = true }
func (f *fakeNEAudio) Pause()                    { f.playing = false }
func (f *fakeNEAudio) Seek(d time.Duration)      { f.pos = d }
func (f *fakeNEAudio) SetSpeed(float64)          {}
func (f *fakeNEAudio) Ended() bool               { return false }
func (f *fakeNEAudio) Playing() bool             { return f.playing }
func (f *fakeNEAudio) Position() time.Duration   { return f.pos }
func (f *fakeNEAudio) Duration() time.Duration   { return f.dur }
func (f *fakeNEAudio) SetMuted(bool)             {}
func (f *fakeNEAudio) SetVolume(float64)         {}
func (f *fakeNEAudio) SetLoudnessNorm(bool)      {}
func (f *fakeNEAudio) Err() error                { return nil }
func (f *fakeNEAudio) Close()                    { f.playing = false }

func TestModeNeteaseIdentity(t *testing.T) {
	for _, alias := range []string{"netease", "ncm", "music", "163", "mynetease"} {
		if got := parseAppMode(alias); got != modeNetease {
			t.Fatalf("parseAppMode(%q) = %v, want modeNetease", alias, got)
		}
	}
	if modeNetease.String() != "netease" || modeTitle(modeNetease) != "MyNetease" || modeLogo(modeNetease) == nil {
		t.Fatalf("modeNetease identity mismatch: str=%q title=%q logo=%v", modeNetease.String(), modeTitle(modeNetease), modeLogo(modeNetease))
	}
	if modeGroupOf(modeNetease) != modeGroupMusic {
		t.Fatalf("modeGroupOf(modeNetease) = %v, want modeGroupMusic", modeGroupOf(modeNetease))
	}
}

func TestNEActiveLyricIndex(t *testing.T) {
	lines := []netease.LyricLine{
		{TimeMs: 0, Text: "第一句"},
		{TimeMs: 5000, Text: "第二句"},
		{TimeMs: 12000, Text: "第三句"},
	}
	if got := neActiveLyricIndex(lines, 100); got != 0 {
		t.Fatalf("pos 100ms -> %d, want 0", got)
	}
	if got := neActiveLyricIndex(lines, 5000); got != 1 {
		t.Fatalf("pos 5000ms -> %d, want 1", got)
	}
	if got := neActiveLyricIndex(lines, 15000); got != 2 {
		t.Fatalf("pos 15000ms -> %d, want 2", got)
	}
}

func TestNEViewAndLyricsFlow(t *testing.T) {
	svc := &fakeNEService{
		loggedIn: true,
		session:  netease.Session{UserID: "1", Nickname: "测试用户"},
		quality:  netease.QualityExHigh,
		biling:   true,
		liked:    map[string]bool{"101": true},
		rec: []netease.Playlist{
			{ID: "p1", Name: "华语精选", Creator: "云村", TrackCount: 30, PlayCount: 120000},
			{ID: "p2", Name: "轻音乐", Creator: "云村", TrackCount: 20, PlayCount: 80000},
			{ID: "p3", Name: "摇滚", Creator: "云村", TrackCount: 25, PlayCount: 60000},
			{ID: "p4", Name: "民谣", Creator: "云村", TrackCount: 18, PlayCount: 50000},
			{ID: "p5", Name: "电子", Creator: "云村", TrackCount: 22, PlayCount: 40000},
			{ID: "p6", Name: "治愈", Creator: "云村", TrackCount: 15, PlayCount: 30000},
		},
		tops: []netease.Playlist{
			{ID: "t1", Name: "飙升榜", UpdateFreq: "刚刚更新", TrackCount: 100},
			{ID: "t2", Name: "新歌榜", UpdateFreq: "每天更新", TrackCount: 100},
			{ID: "t3", Name: "原创榜", UpdateFreq: "每周四更新", TrackCount: 100},
			{ID: "t4", Name: "热歌榜", UpdateFreq: "每天更新", TrackCount: 200},
			{ID: "t5", Name: "古典榜", UpdateFreq: "每周四更新", TrackCount: 100},
			{ID: "t6", Name: "电音榜", UpdateFreq: "每周五更新", TrackCount: 100},
		},
		newSongs: []netease.Song{
			{ID: "101", Name: "落单恋人", Artist: "测试歌手", Album: "冬日专辑", DurationSec: 180},
			{ID: "102", Name: "葡萄成熟时", Artist: "另一位歌手", Album: "经典专辑", DurationSec: 245},
		},
		detail: []netease.Song{
			{ID: "101", Name: "落单恋人", Artist: "测试歌手", Album: "冬日专辑", DurationSec: 180},
		},
		lyrics: []netease.LyricLine{
			{TimeMs: 0, Text: "Hello sky", Trans: "你好天空"},
			{TimeMs: 10000, Text: "Second verse", Trans: "第二段"},
		},
	}

	aud := &fakeNEAudio{dur: 3 * time.Minute}
	a := withRoots(&app{
		mode:         modeNetease,
		pages:        []*page{stub("推荐", 1)},
		newNEService: func(netease.Config) netease.Service { return svc },
		openNEAudio: func(context.Context, string, media.StreamOptions) (xmAudioPlayer, error) {
			return aud, nil
		},
	})
	defer a.neClose()

	n := a.ensureNE()
	n.discoverLoaded = true
	n.recPlaylists = svc.rec
	n.toplists = svc.tops
	n.newSongs = svc.newSongs
	n.player.active = true
	n.player.song = svc.newSongs[0]
	n.player.source = netease.PlaySource{QualityLabel: "320k", DurationSec: 180}
	n.player.audio = aud
	aud.playing = true
	n.player.queue = svc.newSongs
	n.lyrics.songID = "101"
	n.lyrics.loaded = true
	n.lyrics.lines = svc.lyrics

	tt := newTester(a)
	tt.Frame()
	if !containsText(tt.Texts(), "发现音乐") || !containsText(tt.Texts(), "落单恋人") {
		t.Fatalf("expected discover page and player bar text, got %q", tt.Texts())
	}

	// 展开沉浸歌词页，设为句中 50% 进度确认歌名/专辑/歌手元信息、流动高亮与译文正常显示，不出现影视文案。
	aud.pos = 5 * time.Second
	n.lyricsOpen = true
	tt.Frame()
	texts := tt.Texts()
	if !containsText(texts, "Hello sky") || !containsText(texts, "你好天空") {
		t.Fatalf("expected bilingual lyrics in now playing view, got %q", texts)
	}
	if !containsText(texts, "专辑：冬日专辑") || !containsText(texts, "歌手：测试歌手") {
		t.Fatalf("expected album/artist metadata header in now playing view, got %q", texts)
	}
	for _, bad := range []string{"选集与季数", "标记已看", "已装填", "播放线路"} {
		if containsText(texts, bad) {
			t.Fatalf("unexpected video-player wording %q in music view", bad)
		}
	}

	// 切去无声模式（番茄）时后台播放保持活跃。
	if !a.neBgActive() {
		t.Fatal("expected neBgActive() == true while playing")
	}

	// 确认沉浸态歌词字号可实时调节（A+ / A- / 重置）。
	if err := tt.Click("增大歌词字号"); err != nil {
		t.Fatalf("click 增大歌词字号 failed: %v", err)
	}
	tt.Frame()
	if got := a.neInAppLyricFontSize(); got != neInAppLyricDefaultSize+2 {
		t.Fatalf("expected fontSize %.0f after A+, got %.0f", neInAppLyricDefaultSize+2, got)
	}
	if err := tt.Click("减小歌词字号"); err != nil {
		t.Fatalf("click 减小歌词字号 failed: %v", err)
	}
	tt.Frame()
	if got := a.neInAppLyricFontSize(); got != neInAppLyricDefaultSize {
		t.Fatalf("expected fontSize %.0f after A-, got %.0f", neInAppLyricDefaultSize, got)
	}
	n.lyrics.fontSize = 30
	tt.Frame()
	if err := tt.Click("重置歌词字号"); err != nil {
		t.Fatalf("click 重置歌词字号 failed: %v", err)
	}
	tt.Frame()
	if got := a.neInAppLyricFontSize(); got != neInAppLyricDefaultSize {
		t.Fatalf("expected fontSize %.0f after reset, got %.0f", neInAppLyricDefaultSize, got)
	}

	// 确认沉浸态前景按钮未被模糊背景遮挡，可正常点击交互。
	if err := tt.Click("云村热评"); err != nil {
		t.Fatalf("click 云村热评 failed: %v", err)
	}
	tt.Frame()
	if n.npTab != 1 {
		t.Fatalf("expected npTab == 1 after clicking 云村热评, got %d", n.npTab)
	}
	if err := tt.Click("歌词"); err != nil {
		t.Fatalf("click 歌词 failed: %v", err)
	}
	tt.Frame()
	if n.npTab != 0 {
		t.Fatalf("expected npTab == 0 after clicking 歌词, got %d", n.npTab)
	}
	if err := tt.Click("收起播放页"); err != nil {
		t.Fatalf("click 收起播放页 failed: %v", err)
	}
	tt.Frame()
	if n.lyricsOpen {
		t.Fatal("expected lyricsOpen == false after clicking 收起播放页")
	}
}

func TestNEBackButtonDoesNotPanic(t *testing.T) {
	svc := &fakeNEService{
		loggedIn: true,
		session:  netease.Session{UserID: "u1", Nickname: "ss呆_zZWc"},
		quality:  netease.QualityExHigh,
		biling:   true,
		detail: []netease.Song{
			{ID: "1", Name: "Always Online", Artist: "林俊杰", IsVIP: true, HasSQ: true, DurationSec: 223},
		},
	}
	a := withRoots(&app{
		mode:         modeNetease,
		pages:        []*page{stub("推荐", 1)},
		newNEService: func(netease.Config) netease.Service { return svc },
	})
	defer a.neClose()

	n := a.ensureNE()
	n.discoverLoaded = true
	a.neOpenPlaylist(netease.Playlist{
		ID:        "pl-like",
		Name:      "ss呆_zZWc喜欢的音乐",
		Creator:   "ss呆_zZWc",
		CreatorID: "u1",
		PlayCount: 2,
	})
	tt := newTester(a)
	tt.Frame()
	// 自己创建的歌单不应显示「收藏歌单」。
	if containsText(tt.Texts(), "收藏歌单") {
		t.Fatalf("owner playlist should not show 收藏歌单 button: %q", tt.Texts())
	}
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("click 返回 failed: %v", err)
	}
	// 再次渲染绝不能触发空指针崩溃，且应回到根页。
	tt.Frame()
	if len(n.stack) != 0 {
		t.Fatalf("expected empty stack after clicking 返回, got %d", len(n.stack))
	}
}

func TestNEFormatPlayCountAndVIPQualityLabels(t *testing.T) {
	if got := neFormatPlayCount(14307405000); got != "143.1亿" {
		t.Fatalf("neFormatPlayCount(14307405000) = %q, want 143.1亿", got)
	}
	if got := neFormatPlayCount(6544872000); got != "65.4亿" {
		t.Fatalf("neFormatPlayCount(6544872000) = %q, want 65.4亿", got)
	}
	if got := neFormatPlayCount(125000); got != "12.5万" {
		t.Fatalf("neFormatPlayCount(125000) = %q, want 12.5万", got)
	}
	if len(netease.QualityOrder) != 9 {
		t.Fatalf("len(QualityOrder) = %d, want 9", len(netease.QualityOrder))
	}
	if netease.QualityTierOf(netease.QualityJYMaster) != netease.TierSVIP ||
		netease.QualityTierOf(netease.QualitySky) != netease.TierSVIP ||
		netease.QualityTierOf(netease.QualityDolby) != netease.TierSVIP ||
		netease.QualityTierOf(netease.QualityJYEffect) != netease.TierVIP ||
		netease.QualityTierOf(netease.QualityHiRes) != netease.TierVIP ||
		netease.QualityTierOf(netease.QualityLossless) != netease.TierVIP ||
		netease.QualityTierOf(netease.QualityExHigh) != netease.TierVIP ||
		netease.QualityTierOf(netease.QualityHigher) != netease.TierFree ||
		netease.QualityTierOf(netease.QualityStandard) != netease.TierFree {
		t.Fatal("unexpected QualityTierOf classification")
	}
	if !netease.QualityRequiresVIP(netease.QualityJYMaster) ||
		!netease.QualityRequiresVIP(netease.QualityLossless) ||
		!netease.QualityRequiresVIP(netease.QualityExHigh) ||
		netease.QualityRequiresVIP(netease.QualityHigher) ||
		netease.QualityRequiresVIP(netease.QualityStandard) {
		t.Fatal("unexpected QualityRequiresVIP classification")
	}
}

func TestNENonVIPCannotEnableVIPQuality(t *testing.T) {
	svc := &fakeNEService{
		loggedIn: true,
		session:  netease.Session{UserID: "u1", Nickname: "普通用户", IsVIP: false, IsSVIP: false},
		quality:  netease.QualityHigher,
		biling:   true,
	}
	a := withRoots(&app{
		mode:         modeNetease,
		pages:        []*page{stub("推荐", 1)},
		newNEService: func(netease.Config) netease.Service { return svc },
	})
	defer a.neClose()

	n := a.ensureNE()
	n.session = svc.session
	n.signedIn = true

	a.neSwitchQuality(netease.QualityJYMaster)
	if svc.quality != netease.QualityHigher {
		t.Fatalf("non-VIP switched quality to %q, want %q", svc.quality, netease.QualityHigher)
	}
	if !strings.Contains(a.toast, "需开通网易云黑胶 SVIP") {
		t.Fatalf("expected SVIP toast, got %q", a.toast)
	}

	a.toast = ""
	a.neSwitchQuality(netease.QualityExHigh)
	if svc.quality != netease.QualityHigher {
		t.Fatalf("non-VIP switched quality to %q, want %q", svc.quality, netease.QualityHigher)
	}
	if !strings.Contains(a.toast, "需开通网易云黑胶 VIP") {
		t.Fatalf("expected VIP toast, got %q", a.toast)
	}

	// 验证自绘音质浮层完整列出全部 9 档。
	n.player.active = true
	n.player.song = netease.Song{ID: "101", Name: "测试歌曲", Artist: "测试歌手", DurationSec: 180}
	n.player.source = netease.PlaySource{QualityLabel: "192k", DurationSec: 180}
	n.qualityMenuOpen = true
	tt := newTester(a)
	tt.Frame()
	texts := tt.Texts()
	for _, q := range netease.QualityOrder {
		lbl := netease.QualityLabel(q)
		if !containsText(texts, lbl) {
			t.Fatalf("quality popover missing %q, got %q", lbl, texts)
		}
	}

	// 免费档位可正常切换。
	a.neSwitchQuality(netease.QualityStandard)
	if svc.quality != netease.QualityStandard {
		t.Fatalf("expected switch to standard to succeed, got %q", svc.quality)
	}
}

func TestNEDesktopLyricProgressLinesAndView(t *testing.T) {
	lines := []netease.LyricLine{
		{TimeMs: 1000, Text: "第一句", Trans: "Line 1"},
		{TimeMs: 5000, Text: "第二句"},
		{TimeMs: 9000, Text: "末句"},
	}

	// 进度插值与边界保护。
	cases := []struct {
		name      string
		idx       int
		posMs     int
		songDurMs int
		want      float32
	}{
		{"句首前", 0, 500, 20000, 0},
		{"句首", 0, 1000, 20000, 0},
		{"句中", 0, 3000, 20000, 0.5},
		{"句尾", 0, 5000, 20000, 1},
		{"超界", 0, 8000, 20000, 1},
		{"末句半程", 2, 13000, 20000, 0.5}, // span = min(20000, 9000+8000) - 9000 = 8000
		{"末句无总时长", 2, 11500, 0, 0.5},   // span = 5000
		{"非法索引", -1, 1000, 20000, 0},
	}
	for _, tc := range cases {
		got := neDesktopLyricLineProgress(lines, tc.idx, tc.posMs, tc.songDurMs)
		if math.Abs(float64(got-tc.want)) > 0.001 {
			t.Fatalf("%s: got %f, want %f", tc.name, got, tc.want)
		}
	}

	// 窗口尺寸随单双行和字号递增。
	w1, hSingle := neDesktopLyricWindowSize(30, true)
	w2, hDouble := neDesktopLyricWindowSize(30, false)
	_, hDoubleBig := neDesktopLyricWindowSize(40, false)
	if w1 != neDesktopLyricWidth || w2 != neDesktopLyricWidth {
		t.Fatalf("unexpected desktop lyric width: %d, %d", w1, w2)
	}
	if hDouble <= hSingle || hDoubleBig <= hDouble {
		t.Fatalf("expected height growth: single=%d double=%d doubleBig=%d", hSingle, hDouble, hDoubleBig)
	}

	svc := &fakeNEService{
		loggedIn: true,
		session:  netease.Session{UserID: "u1", Nickname: "测试用户"},
		quality:  netease.QualityHigher,
		biling:   true,
	}
	aud := &fakeNEAudio{playing: true, pos: 3 * time.Second, dur: 20 * time.Second}
	a := withRoots(&app{
		mode:         modeNetease,
		pages:        []*page{stub("推荐", 1)},
		newNEService: func(netease.Config) netease.Service { return svc },
	})
	defer a.neClose()

	n := a.ensureNE()
	// 1. 空闲状态。
	mainLine, subLine, prog := neDesktopLyricContent(n)
	if mainLine != "网易云音乐 · 听见好时光" || subLine != "" || prog != 0 {
		t.Fatalf("idle content mismatch: %q / %q / %f", mainLine, subLine, prog)
	}

	// 2. 播歌无歌词。
	n.player.active = true
	n.player.song = netease.Song{ID: "s1", Name: "海屿你", Artist: "马也_Crabbit", DurationSec: 20}
	n.player.audio = aud
	mainLine, subLine, prog = neDesktopLyricContent(n)
	if mainLine != "海屿你" || subLine != "马也_Crabbit" || prog != 0 {
		t.Fatalf("no-lyric content mismatch: %q / %q / %f", mainLine, subLine, prog)
	}

	// 3. 双语译文（双行 + 双语开）。
	n.lyrics.songID = "s1"
	n.lyrics.loaded = true
	n.lyrics.lines = lines
	n.lyrics.activeIdx = 0
	mainLine, subLine, prog = neDesktopLyricContent(n)
	if mainLine != "第一句" || subLine != "Line 1" || math.Abs(float64(prog-0.5)) > 0.001 {
		t.Fatalf("bilingual content mismatch: %q / %q / %f", mainLine, subLine, prog)
	}

	// 4. 单语歌词非末句（双行 → 下一句预告）。
	svc.biling = false
	mainLine, subLine, _ = neDesktopLyricContent(n)
	if mainLine != "第一句" || subLine != "第二句" {
		t.Fatalf("next-line preview mismatch: %q / %q", mainLine, subLine)
	}

	// 5. 单行模式（副行为空）。
	n.desktopLyric.singleLine = true
	mainLine, subLine, _ = neDesktopLyricContent(n)
	if mainLine != "第一句" || subLine != "" {
		t.Fatalf("single-line mismatch: %q / %q", mainLine, subLine)
	}

	// 渲染桌面歌词视图（零 panic 且显示预期文本）。
	n.desktopLyric.singleLine = false
	n.desktopLyric.themeIdx = 2
	dlW, dlH := neDesktopLyricWindowSize(30, false)
	tt := ui.NewTester(a.neDesktopLyricView, dlW, dlH)
	tt.Frame()
	if !containsText(tt.Texts(), "第一句") || !containsText(tt.Texts(), "第二句") {
		t.Fatalf("desktop lyric view missing expected lines: %q", tt.Texts())
	}

	// 验证未悬停态窗口四角像素完全透明（Alpha == 0），杜绝纯白底板回归。
	img := tt.Image()
	corners := [][2]int{{2, 2}, {dlW - 3, 2}, {2, dlH - 3}, {dlW - 3, dlH - 3}}
	for _, pt := range corners {
		px := img.RGBAAt(pt[0], pt[1])
		if px.A != 0 {
			t.Fatalf("desktop lyric corner (%d, %d) expected transparent (A=0), got RGBA=%+v", pt[0], pt[1], px)
		}
	}

	// 验证自绘缩放边界夹紧与左边缘拖拽右边缘锚定不动。
	orig := mygo.Rectangle{X: 200, Y: 500, Width: 860, Height: 140}
	if got := neClampDesktopLyricBounds(orig, -100, 0, 0); got.Width != 960 || got.X+got.Width != orig.X+orig.Width {
		t.Fatalf("drag left widen mismatch: %+v (orig=%+v)", got, orig)
	}
	if got := neClampDesktopLyricBounds(orig, 900, 0, 0); got.Width != neDesktopLyricMinW || got.X+got.Width != orig.X+orig.Width {
		t.Fatalf("drag left min clamp mismatch: %+v", got)
	}
	if got := neClampDesktopLyricBounds(orig, 0, 900, 0); got.Width != neDesktopLyricMaxW || got.X != orig.X {
		t.Fatalf("drag right max clamp mismatch: %+v", got)
	}
	if got := neClampDesktopLyricBounds(orig, 0, 0, -200); got.Height != neDesktopLyricMinH {
		t.Fatalf("drag bottom min clamp mismatch: %+v", got)
	}
	if got := neClampDesktopLyricBounds(orig, 0, 0, 200); got.Height != neDesktopLyricMaxH {
		t.Fatalf("drag bottom max clamp mismatch: %+v", got)
	}

	// 验证统一歌词字体栈优先选用可变字重 Noto Sans SC，且距离渐淡梯度严格递减。
	ff := neLyricFontFamily()
	notoIdx := strings.Index(ff, "Noto Sans SC")
	miIdx := strings.Index(ff, "MiSans")
	if notoIdx < 0 || miIdx < 0 || notoIdx >= miIdx {
		t.Fatalf("expected Noto Sans SC before MiSans in neLyricFontFamily(), got %q", ff)
	}
	if !(neLyricRowAlpha(0) > neLyricRowAlpha(1) &&
		neLyricRowAlpha(1) > neLyricRowAlpha(2) &&
		neLyricRowAlpha(2) > neLyricRowAlpha(3) &&
		neLyricRowAlpha(3) > neLyricRowAlpha(4) &&
		neLyricRowAlpha(4) > 0) {
		t.Fatalf("unexpected neLyricRowAlpha gradient: %.2f %.2f %.2f %.2f %.2f",
			neLyricRowAlpha(0), neLyricRowAlpha(1), neLyricRowAlpha(2), neLyricRowAlpha(3), neLyricRowAlpha(4))
	}
}

func TestNEFilterDetailSongs(t *testing.T) {
	songs := []netease.Song{
		{ID: "1", Name: "Always Online", Artist: "林俊杰", Album: "JJ陆"},
		{ID: "2", Name: "葡萄成熟时", Artist: "陈奕迅", Album: "U87"},
		{ID: "3", Name: "海屿你", Artist: "马也_Crabbit", Album: "海屿你"},
	}
	if got := neFilterDetailSongs(songs, ""); len(got) != 3 {
		t.Fatalf("empty filter len = %d, want 3", len(got))
	}
	if got := neFilterDetailSongs(songs, "online"); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("name filter got %+v, want ID=1", got)
	}
	if got := neFilterDetailSongs(songs, "陈奕迅"); len(got) != 1 || got[0].ID != "2" {
		t.Fatalf("artist filter got %+v, want ID=2", got)
	}
	if got := neFilterDetailSongs(songs, "jj陆"); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("album case-insensitive filter got %+v, want ID=1", got)
	}
	if got := neFilterDetailSongs(songs, "不存在的歌"); len(got) != 0 {
		t.Fatalf("unmatched filter got %d items, want 0", len(got))
	}
}

func containsText(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
