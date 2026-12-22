package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
	"douyin/internal/netease"
)

const (
	neRequestTimeout = 18 * time.Second
	neImageMaxBytes  = 8 << 20
	nePlayerBarH     = 76
	neLyricPadLines  = 5
)

var (
	neIconMusicNote = strokeIcon(`<path d="M9 18V5l12-2v13"/><circle cx="6" cy="18" r="3"/><circle cx="18" cy="16" r="3"/>`)
	neIconHeartFill = fillIcon(`<path d="M12 21.35l-1.45-1.32C5.4 15.36 2 12.28 2 8.5 2 5.42 4.42 3 7.5 3c1.74 0 3.41.81 4.5 2.09C13.09 3.81 14.76 3 16.5 3 19.58 3 22 5.42 22 8.5c0 3.78-3.4 6.86-8.55 11.54L12 21.35z"/>`)
	neIconRepeat    = strokeIcon(`<path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14"/><path d="m7 22-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/>`)
	neIconRepeatOne = strokeIcon(`<path d="m17 2 4 4-4 4"/><path d="M3 11v-1a4 4 0 0 1 4-4h14"/><path d="m7 22-4-4 4-4"/><path d="M21 13v1a4 4 0 0 1-4 4H3"/><path d="M11 10h1v4"/>`)
	neIconQueue     = strokeIcon(`<path d="M8 6h13"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M3 6h.01"/><path d="M3 12h.01"/><path d="M3 18h.01"/>`)
	neIconLyrics    = strokeIcon(`<path d="M4 6h16"/><path d="M4 12h10"/><path d="M4 18h14"/>`)
	neIconDisc      = strokeIcon(`<circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="3"/>`)
	neIconRank      = strokeIcon(`<path d="M18 20V10"/><path d="M12 20V4"/><path d="M6 20v-6"/>`)
	neIconChevronDn = strokeIcon(`<path d="m6 9 6 6 6-6"/>`)
	neIconTrash     = strokeIcon(`<path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>`)
	neVinylTonearm  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 180 180" fill="none"><circle cx="90" cy="90" r="11" fill="rgba(255,255,255,0.22)"/><circle cx="90" cy="90" r="6" fill="currentColor"/><path d="M90 90 L98 134 L120 156" stroke="currentColor" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/><rect x="115" y="150" width="16" height="9" rx="2.5" transform="rotate(42 123 154.5)" fill="currentColor"/></svg>`))
)

type neRootKind uint8

const (
	neRootDiscover neRootKind = iota
	neRootRank
	neRootPlaylist
	neRootMine
	neRootHistory
)

var neRoots = []struct {
	key   string
	icon  *ui.SVG
	label string
	root  neRootKind
}{
	{key: "disc", icon: iconCompass, label: "发现", root: neRootDiscover},
	{key: "rank", icon: neIconRank, label: "榜单", root: neRootRank},
	{key: "pl", icon: iconGrid, label: "歌单", root: neRootPlaylist},
	{key: "mine", icon: iconUser, label: "我的", root: neRootMine},
	{key: "hist", icon: iconHistory, label: "历史", root: neRootHistory},
}

var nePlaylistCats = []string{
	"全部", "华语", "流行", "摇滚", "民谣", "电子", "轻音乐", "ACG", "欧美", "日语", "说唱", "治愈",
}

type neDetailKind uint8

const (
	neDetailPlaylist neDetailKind = iota
	neDetailAlbum
	neDetailArtist
	neDetailDaily
	neDetailCloud
	neDetailFM
)

type nePageKind uint8

const (
	nePageDetail nePageKind = iota
	nePageSearch
)

type nePage struct {
	kind   nePageKind
	title  string
	detail *neDetailState
	search *neSearchState
}

type neDetailState struct {
	kind        neDetailKind
	id          string
	title       string
	creator     string
	coverURL    string
	description string
	playCount   int64
	trackCount  int
	subscribed  bool
	isOwner     bool
	introOpen   bool
	subBusy     bool

	songs       []netease.Song
	filterQuery string
	filterBox   ui.Handle
	loaded      bool
	loading     bool
	err         string
	gen         int
	list        ui.ListState
}

type neSearchTab uint8

const (
	neSearchTabSong neSearchTab = iota
	neSearchTabPlaylist
	neSearchTabAlbum
	neSearchTabArtist
)

type neSearchState struct {
	keyword string
	tab     neSearchTab

	songs     []netease.Song
	playlists []netease.Playlist
	albums    []netease.AlbumDetail
	artists   []netease.ArtistDetail

	page    int
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	list    ui.ListState
}

const (
	neInAppLyricDefaultSize float32 = 22
	neInAppLyricMinSize     float32 = 16
	neInAppLyricMaxSize     float32 = 36
)

type neLyricState struct {
	songID     string
	lines      []netease.LyricLine
	loaded     bool
	loading    bool
	err        string
	gen        int
	activeIdx  int
	lastScroll int
	fontSize   float32
	list       ui.ListState
}

func (a *app) neInAppLyricFontSize() float32 {
	if a.ne == nil || a.ne.lyrics.fontSize <= 0 {
		return neInAppLyricDefaultSize
	}
	sz := a.ne.lyrics.fontSize
	if sz < neInAppLyricMinSize {
		return neInAppLyricMinSize
	}
	if sz > neInAppLyricMaxSize {
		return neInAppLyricMaxSize
	}
	return sz
}

type neCommentState struct {
	songID  string
	items   []netease.Comment
	total   int
	offset  int
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	list    ui.ListState
}

type nePlayerState struct {
	active  bool
	song    netease.Song
	source  netease.PlaySource
	audio   xmAudioPlayer
	loading bool
	paused  bool
	ended   bool
	errMsg  string
	resume    time.Duration
	lastPos   time.Duration
	lastDur   time.Duration
	scrubbing bool
	scrubPos  time.Duration
	loadGen   int
	cancel    context.CancelFunc

	queue    []netease.Song
	queueIdx int
	playMode netease.PlayMode
	bgStop   chan struct{}
}

func (pl *nePlayerState) position() time.Duration {
	if pl.audio != nil {
		if pos := pl.audio.Position(); pos >= 0 {
			pl.lastPos = pos
			return pos
		}
	}
	if pl.lastPos > 0 {
		return pl.lastPos
	}
	return pl.resume
}

func (pl *nePlayerState) duration() time.Duration {
	if pl.audio != nil {
		if dur := pl.audio.Duration(); dur > 0 {
			pl.lastDur = dur
			return dur
		}
	}
	if pl.lastDur > 0 {
		return pl.lastDur
	}
	if pl.source.DurationSec > 0 {
		return time.Duration(pl.source.DurationSec) * time.Second
	}
	if pl.song.DurationSec > 0 {
		return time.Duration(pl.song.DurationSec) * time.Second
	}
	return 0
}

type neApp struct {
	cfg   netease.Config
	svc   netease.Service
	img   *images
	root  neRootKind
	stack []*nePage

	searchBox     ui.Handle
	searchFieldEl ui.Element
	suggestSongs  []netease.Song
	suggestQuery  string

	// 发现页
	discoverLoaded  bool
	discoverLoading bool
	discoverErr     string
	discoverGen     int
	recPlaylists    []netease.Playlist
	toplists        []netease.Playlist
	newSongs        []netease.Song
	discoverList    ui.ListState

	// 榜单页
	rankList ui.ListState

	// 歌单广场
	plCat         string
	plHighQuality bool
	plItems       []netease.Playlist
	plPage        int
	plHasMore     bool
	plLoaded      bool
	plLoading     bool
	plErr         string
	plGen         int
	plList        ui.ListState

	// 我的
	userPlaylists []netease.Playlist
	mineLoaded    bool
	mineLoading   bool
	mineErr       string
	mineGen       int
	mineList      ui.ListState

	// 历史
	recentSongs    []netease.Song
	historyLoaded  bool
	historyLoading bool
	historyErr     string
	historyGen     int
	historyList    ui.ListState

	// 播放与歌词/评论/队列
	player       nePlayerState
	lyricsOpen   bool
	npTab        uint8 // 0=歌词 1=热评
	lyrics       neLyricState
	commentsOpen bool
	comments     neCommentState
	queueOpen       bool
	queueList       ui.ListState
	qualityMenuOpen bool
	desktopLyric    neDesktopLyricState

	// 账号
	signedIn    bool
	session     netease.Session
	accountOpen bool
	logoutBusy  bool
	auth        neAuthState
}

func newNEApp(cfg netease.Config, svc netease.Service) *neApp {
	n := &neApp{
		cfg:   cfg,
		svc:   svc,
		plCat: "全部",
	}
	n.player.playMode = netease.PlayModeLoop
	if svc != nil {
		n.signedIn = svc.LoggedIn()
		n.session = svc.CurrentSession()
		n.player.playMode = svc.PlayMode()
	}
	return n
}

func (n *neApp) initImages(a *app) {
	if n == nil {
		return
	}
	var hc *http.Client
	if n.svc != nil {
		hc = n.svc.MediaClient()
	}
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	im := newImages(func(rawURL string) ([]byte, error) {
		norm := netease.NormalizeImageURL(rawURL, 400)
		u, err := url.Parse(strings.TrimSpace(norm))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, errors.New("netease: invalid image url")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", netease.DefaultUA)
		resp, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("netease: image status %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, neImageMaxBytes))
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "ne-covers")
	}
	im.releasePixels = a.win != nil
	n.img = im
}

func (n *neApp) top() *nePage {
	if len(n.stack) == 0 {
		return nil
	}
	return n.stack[len(n.stack)-1]
}

func (n *neApp) inputFocused(c *ui.Context) bool {
	if c.Focused(n.searchBox) {
		return true
	}
	if n.auth.open && c.Focused(n.auth.cookieBox) {
		return true
	}
	return false
}

func (a *app) nePlaying() bool {
	return a.ne != nil && a.ne.player.active
}

func (a *app) neActivelyPlaying() bool {
	if a.ne == nil {
		return false
	}
	pl := &a.ne.player
	return pl.active && !pl.paused && pl.audio != nil && pl.audio.Playing()
}

func (a *app) neBgActive() bool {
	if a.ne == nil {
		return false
	}
	pl := &a.ne.player
	if !pl.active || pl.paused {
		return false
	}
	if pl.loading {
		return true
	}
	return pl.audio != nil && !pl.ended && (pl.audio.Playing() || pl.audio.Ended())
}

func (a *app) neSyncBgLoop() {
	n := a.ne
	if n == nil {
		return
	}
	want := a.mode != modeNetease && a.neBgActive()
	pl := &n.player
	switch {
	case want && pl.bgStop == nil:
		stop := make(chan struct{})
		pl.bgStop = stop
		go func() {
			t := time.NewTicker(minimizedTick)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					a.post(a.neBgTick)
				}
			}
		}()
	case !want && pl.bgStop != nil:
		close(pl.bgStop)
		pl.bgStop = nil
	}
}

func (a *app) neStopBgLoop() {
	if a.ne == nil || a.ne.player.bgStop == nil {
		return
	}
	close(a.ne.player.bgStop)
	a.ne.player.bgStop = nil
}

func (a *app) neBgTick() {
	if a.mode == modeNetease || !a.neBgActive() {
		a.neSyncBgLoop()
		return
	}
	if a.otherModeAudioPlaying() {
		a.neSetPaused(true)
		return
	}
	a.neTick()
	a.neInvalidateDesktopLyric()
	a.neSyncBgLoop()
}

func (a *app) neSuspendAudio() {
	if a.ne == nil {
		return
	}
	a.neStopBgLoop()
	pl := &a.ne.player
	if pl.cancel != nil {
		pl.cancel()
		pl.cancel = nil
	}
	if pl.audio != nil {
		if !pl.ended {
			pl.resume = pl.position()
		}
		pl.audio.Close()
		pl.audio = nil
	}
	pl.loading = false
}

func (a *app) neStopAudio() {
	if a.ne == nil {
		return
	}
	a.neSuspendAudio()
	a.ne.player.active = false
	a.ne.player.paused = true
	a.ne.lyricsOpen = false
	a.syncNowPlaying()
	a.syncAwake()
	a.syncFollowAway()
}

func (a *app) neEnsureActiveLoaded() {
	n := a.ensureNE()
	if n.svc == nil {
		return
	}
	// 首次进入发现有迁移的 Cookie 但尚未拉取昵称时自动刷新账号信息。
	if n.signedIn && (n.session.Nickname == "" || n.session.UserID == "") {
		a.neRefreshAccountSilent()
	} else if n.signedIn && !n.discoverLoaded {
		a.neLoadLikeList()
	}
	if top := n.top(); top != nil {
		return
	}
	switch n.root {
	case neRootDiscover:
		a.neLoadDiscover(false)
	case neRootRank:
		if len(n.toplists) == 0 && !n.discoverLoading {
			a.neLoadDiscover(false)
		}
	case neRootPlaylist:
		if !n.plLoaded && !n.plLoading {
			a.neLoadPlaylists(true)
		}
	case neRootMine:
		if n.signedIn && !n.mineLoaded && !n.mineLoading {
			a.neLoadMine(false)
		}
	case neRootHistory:
		if n.signedIn && !n.historyLoaded && !n.historyLoading {
			a.neLoadHistory(false)
		}
	}
}

func (a *app) neRefreshAccountSilent() {
	n := a.ne
	if n == nil || n.svc == nil {
		return
	}
	svc := n.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		sess, err := svc.RefreshAccount(ctx)
		if err == nil {
			_ = svc.LoadLikeList(ctx)
		}
		cancel()
		a.post(func() {
			if a.ne != n {
				return
			}
			if err == nil && sess.UserID != "" {
				n.signedIn = true
				n.session = sess
				a.neLoadDiscover(true)
			} else if errors.Is(err, netease.ErrNotLoggedIn) {
				n.signedIn = false
				n.session = netease.Session{}
			}
		})
	}()
}

func (a *app) neLoadLikeList() {
	n := a.ne
	if n == nil || n.svc == nil || !n.signedIn {
		return
	}
	svc := n.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		_ = svc.LoadLikeList(ctx)
		cancel()
		a.post(func() { a.redraw() })
	}()
}

func (a *app) neSelectRoot(root neRootKind) {
	n := a.ensureNE()
	same := len(n.stack) == 0 && !n.lyricsOpen && n.root == root
	n.stack = nil
	n.lyricsOpen = false
	n.root = root
	if same {
		a.neRefreshKey()
		return
	}
	a.neEnsureActiveLoaded()
}

func (a *app) neRefreshKey() {
	n := a.ensureNE()
	if top := n.top(); top != nil {
		if top.kind == nePageDetail && top.detail != nil {
			a.neLoadDetail(top.detail, true)
		} else if top.kind == nePageSearch && top.search != nil {
			a.neLoadSearch(top.search, true)
		}
		return
	}
	switch n.root {
	case neRootDiscover, neRootRank:
		a.neLoadDiscover(true)
	case neRootPlaylist:
		a.neLoadPlaylists(true)
	case neRootMine:
		a.neLoadMine(true)
	case neRootHistory:
		a.neLoadHistory(true)
	}
}

func (a *app) nePop() {
	if a.ne == nil || len(a.ne.stack) == 0 {
		return
	}
	a.ne.stack = a.ne.stack[:len(a.ne.stack)-1]
}

func (a *app) neEscape() bool {
	n := a.ne
	if n == nil {
		return false
	}
	if n.auth.open {
		a.neCloseLogin()
		return true
	}
	if n.accountOpen {
		n.accountOpen = false
		return true
	}
	if n.commentsOpen || n.queueOpen || n.qualityMenuOpen {
		n.commentsOpen = false
		n.queueOpen = false
		n.qualityMenuOpen = false
		return true
	}
	if n.lyricsOpen {
		n.lyricsOpen = false
		return true
	}
	if len(n.stack) > 0 {
		a.nePop()
		return true
	}
	return false
}

func (a *app) neLoadDiscover(force bool) {
	n := a.ensureNE()
	if n.svc == nil || (n.discoverLoading && !force) || (n.discoverLoaded && !force) {
		return
	}
	n.discoverGen++
	gen := n.discoverGen
	n.discoverLoading = true
	n.discoverErr = ""
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		type resT struct {
			rec []netease.Playlist
			top []netease.Playlist
			ns  []netease.Song
			err error
		}
		recCh := make(chan []netease.Playlist, 1)
		topCh := make(chan []netease.Playlist, 1)
		nsCh := make(chan []netease.Song, 1)
		mineCh := make(chan []netease.Playlist, 1)
		errCh := make(chan error, 3)

		wantMine := n.signedIn
		go func() {
			list, err := svc.PersonalizedPlaylists(ctx, 18)
			if err != nil {
				errCh <- err
			}
			recCh <- list
		}()
		go func() {
			list, err := svc.Toplists(ctx)
			if err != nil {
				errCh <- err
			}
			topCh <- list
		}()
		go func() {
			list, err := svc.NewSongs(ctx, 7)
			if err != nil {
				errCh <- err
			}
			nsCh <- list
		}()
		go func() {
			if !wantMine {
				mineCh <- nil
				return
			}
			list, err := svc.UserPlaylists(ctx)
			if err != nil {
				mineCh <- nil
				return
			}
			mineCh <- list
		}()

		rec := <-recCh
		top := <-topCh
		ns := <-nsCh
		mine := <-mineCh
		close(errCh)
		var firstErr error
		for e := range errCh {
			if e != nil && firstErr == nil {
				firstErr = e
			}
		}
		cancel()

		a.post(func() {
			if a.ne != n || n.discoverGen != gen {
				return
			}
			n.discoverLoading = false
			if len(rec) > 0 {
				n.recPlaylists = rec
			}
			if len(top) > 0 {
				n.toplists = top
			}
			if len(ns) > 0 {
				n.newSongs = ns
			}
			if len(mine) > 0 {
				n.userPlaylists = mine
				n.mineLoaded = true
			}
			if len(rec) == 0 && len(top) == 0 && len(ns) == 0 && firstErr != nil {
				n.discoverErr = firstErr.Error()
				return
			}
			n.discoverLoaded = true
		})
	}()
}

func (a *app) neLoadPlaylists(reset bool) {
	n := a.ensureNE()
	if n.svc == nil {
		return
	}
	if reset {
		n.plGen++
		n.plItems = nil
		n.plPage = 0
		n.plHasMore = true
		n.plLoaded = false
		n.plErr = ""
		n.plList = ui.ListState{}
	} else if n.plLoading || !n.plHasMore {
		return
	}
	gen := n.plGen
	nextPage := n.plPage + 1
	cat := n.plCat
	hq := n.plHighQuality
	n.plLoading = true
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		items, more, err := svc.Playlists(ctx, cat, hq, nextPage, 24)
		cancel()
		a.post(func() {
			if a.ne != n || n.plGen != gen {
				return
			}
			n.plLoading = false
			if err != nil {
				n.plErr = err.Error()
				return
			}
			n.plLoaded = true
			n.plPage = nextPage
			n.plHasMore = more
			n.plItems = append(n.plItems, items...)
		})
	}()
}

func (a *app) neLoadMine(force bool) {
	n := a.ensureNE()
	if n.svc == nil || !n.signedIn || (n.mineLoading && !force) || (n.mineLoaded && !force) {
		return
	}
	n.mineGen++
	gen := n.mineGen
	n.mineLoading = true
	n.mineErr = ""
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		pls, err := svc.UserPlaylists(ctx)
		cancel()
		a.post(func() {
			if a.ne != n || n.mineGen != gen {
				return
			}
			n.mineLoading = false
			if err != nil {
				n.mineErr = err.Error()
				return
			}
			n.mineLoaded = true
			n.userPlaylists = pls
		})
	}()
}

func (a *app) neLoadHistory(force bool) {
	n := a.ensureNE()
	if n.svc == nil || !n.signedIn || (n.historyLoading && !force) || (n.historyLoaded && !force) {
		return
	}
	n.historyGen++
	gen := n.historyGen
	n.historyLoading = true
	n.historyErr = ""
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		songs, err := svc.RecentSongs(ctx, 100)
		cancel()
		a.post(func() {
			if a.ne != n || n.historyGen != gen {
				return
			}
			n.historyLoading = false
			if err != nil {
				n.historyErr = err.Error()
				return
			}
			n.historyLoaded = true
			n.recentSongs = songs
		})
	}()
}

func (a *app) neOpenPlaylist(pl netease.Playlist) {
	n := a.ensureNE()
	n.lyricsOpen = false
	d := &neDetailState{
		kind:        neDetailPlaylist,
		id:          pl.ID,
		title:       pl.Name,
		creator:     pl.Creator,
		coverURL:    pl.CoverURL,
		description: pl.Description,
		playCount:   pl.PlayCount,
		trackCount:  pl.TrackCount,
		subscribed:  pl.Subscribed,
		isOwner:     n.session.UserID != "" && pl.CreatorID == n.session.UserID,
	}
	n.stack = append(n.stack, &nePage{kind: nePageDetail, title: pl.Name, detail: d})
	a.neLoadDetail(d, false)
}

func (a *app) neOpenAlbum(id, name, artist, cover string) {
	if strings.TrimSpace(id) == "" || id == "0" {
		return
	}
	n := a.ensureNE()
	n.lyricsOpen = false
	d := &neDetailState{
		kind:     neDetailAlbum,
		id:       id,
		title:    name,
		creator:  artist,
		coverURL: cover,
	}
	n.stack = append(n.stack, &nePage{kind: nePageDetail, title: name, detail: d})
	a.neLoadDetail(d, false)
}

func (a *app) neOpenArtist(id, name, cover string) {
	if strings.TrimSpace(id) == "" || id == "0" {
		return
	}
	n := a.ensureNE()
	n.lyricsOpen = false
	d := &neDetailState{
		kind:     neDetailArtist,
		id:       id,
		title:    name,
		coverURL: cover,
	}
	n.stack = append(n.stack, &nePage{kind: nePageDetail, title: name, detail: d})
	a.neLoadDetail(d, false)
}

func (a *app) neOpenSpecialList(kind neDetailKind, title, desc string) {
	n := a.ensureNE()
	if !n.signedIn && kind != neDetailFM {
		a.neOpenLogin()
		return
	}
	n.lyricsOpen = false
	d := &neDetailState{
		kind:        kind,
		title:       title,
		description: desc,
	}
	n.stack = append(n.stack, &nePage{kind: nePageDetail, title: title, detail: d})
	a.neLoadDetail(d, false)
}

func (a *app) neOpenLikedPlaylist() {
	n := a.ensureNE()
	if !n.signedIn {
		a.neOpenLogin()
		return
	}
	if len(n.userPlaylists) > 0 {
		a.neOpenPlaylist(n.userPlaylists[0])
		return
	}
	svc := n.svc
	if svc == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		pls, err := svc.UserPlaylists(ctx)
		cancel()
		a.post(func() {
			if a.ne != n {
				return
			}
			if err != nil || len(pls) == 0 {
				a.toast = "未找到「我喜欢的音乐」歌单"
				return
			}
			n.userPlaylists = pls
			n.mineLoaded = true
			a.neOpenPlaylist(pls[0])
		})
	}()
}

func (a *app) neLoadDetail(d *neDetailState, force bool) {
	n := a.ensureNE()
	if d == nil || n.svc == nil || (d.loading && !force) {
		return
	}
	d.gen++
	gen := d.gen
	d.loading = true
	d.err = ""
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		defer cancel()
		var (
			songs      []netease.Song
			title      string
			creator    string
			cover      string
			desc       string
			playCount  int64
			subscribed bool
			err        error
		)
		switch d.kind {
		case neDetailPlaylist:
			var pl netease.Playlist
			pl, songs, err = svc.PlaylistDetail(ctx, d.id)
			title, creator, cover, desc = pl.Name, pl.Creator, pl.CoverURL, pl.Description
			playCount, subscribed = pl.PlayCount, pl.Subscribed
		case neDetailAlbum:
			var al netease.AlbumDetail
			al, err = svc.AlbumDetail(ctx, d.id)
			title, creator, cover, desc, songs = al.Name, al.Artist, al.CoverURL, al.Description, al.Songs
		case neDetailArtist:
			var ar netease.ArtistDetail
			ar, err = svc.ArtistTopSongs(ctx, d.id)
			title, cover, desc, songs = ar.Name, ar.CoverURL, ar.BriefDesc, ar.Songs
		case neDetailDaily:
			songs, err = svc.DailySongs(ctx)
			if len(songs) > 0 {
				cover = songs[0].CoverURL
			}
		case neDetailCloud:
			songs, err = svc.CloudSongs(ctx, 200)
			if len(songs) > 0 {
				cover = songs[0].CoverURL
			}
		case neDetailFM:
			songs, err = svc.PersonalFM(ctx)
			if len(songs) > 0 {
				cover = songs[0].CoverURL
			}
		}
		a.post(func() {
			if a.ne != n || d.gen != gen {
				return
			}
			d.loading = false
			if err != nil {
				d.err = err.Error()
				return
			}
			d.loaded = true
			if title != "" {
				d.title = title
			}
			if creator != "" {
				d.creator = creator
			}
			if cover != "" {
				d.coverURL = cover
			}
			if desc != "" {
				d.description = desc
			}
			if playCount > 0 {
				d.playCount = playCount
			}
			if d.kind == neDetailPlaylist {
				d.subscribed = subscribed
			}
			d.songs = songs
			d.trackCount = len(songs)
		})
	}()
}

func (a *app) neSearch(raw string) {
	kw := strings.TrimSpace(raw)
	if kw == "" {
		return
	}
	n := a.ensureNE()
	n.lyricsOpen = false
	a.query = kw
	st := &neSearchState{keyword: kw, tab: neSearchTabSong}
	n.stack = append(n.stack, &nePage{kind: nePageSearch, title: "搜索：" + kw, search: st})
	a.neLoadSearch(st, true)
}

func (a *app) neLoadSearch(st *neSearchState, reset bool) {
	n := a.ensureNE()
	if st == nil || n.svc == nil {
		return
	}
	if reset {
		st.gen++
		st.page = 0
		st.hasMore = true
		st.loaded = false
		st.err = ""
		st.songs = nil
		st.playlists = nil
		st.albums = nil
		st.artists = nil
		st.list = ui.ListState{}
	} else if st.loading || !st.hasMore {
		return
	}
	gen := st.gen
	nextPage := st.page + 1
	typ := netease.SearchSongs
	switch st.tab {
	case neSearchTabPlaylist:
		typ = netease.SearchPlaylists
	case neSearchTabAlbum:
		typ = netease.SearchAlbums
	case neSearchTabArtist:
		typ = netease.SearchArtists
	}
	st.loading = true
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		res, err := svc.Search(ctx, st.keyword, typ, nextPage, 30)
		cancel()
		a.post(func() {
			if a.ne != n || st.gen != gen {
				return
			}
			st.loading = false
			if err != nil {
				st.err = err.Error()
				return
			}
			st.loaded = true
			st.page = nextPage
			st.hasMore = res.HasMore
			switch st.tab {
			case neSearchTabPlaylist:
				st.playlists = append(st.playlists, res.Playlists...)
			case neSearchTabAlbum:
				st.albums = append(st.albums, res.Albums...)
			case neSearchTabArtist:
				st.artists = append(st.artists, res.Artists...)
			default:
				st.songs = append(st.songs, res.Songs...)
			}
		})
	}()
}

// ---------- 播放与控制 ----------

func (a *app) nePlayQueue(songs []netease.Song, idx int) {
	if len(songs) == 0 {
		return
	}
	if idx < 0 || idx >= len(songs) {
		idx = 0
	}
	n := a.ensureNE()
	pl := &n.player
	pl.queue = slices.Clone(songs)
	pl.queueIdx = idx
	a.neOpenSong(songs[idx], 0, false)
}

func (a *app) nePlayFM() {
	n := a.ensureNE()
	if n.svc == nil {
		return
	}
	svc := n.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		songs, err := svc.PersonalFM(ctx)
		cancel()
		a.post(func() {
			if a.ne != n {
				return
			}
			if err != nil || len(songs) == 0 {
				a.toast = "私人漫游加载失败，请先登录或稍后重试"
				return
			}
			a.nePlayQueue(songs, 0)
			a.toast = "已开启私人漫游 FM"
		})
	}()
}

func (a *app) nePlaySimi(songID string) {
	n := a.ensureNE()
	if n.svc == nil || songID == "" {
		return
	}
	svc := n.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		songs, err := svc.SimiSongs(ctx, songID)
		cancel()
		a.post(func() {
			if a.ne != n {
				return
			}
			if err != nil || len(songs) == 0 {
				a.toast = "暂无相似歌曲推荐"
				return
			}
			a.nePlayQueue(songs, 0)
			a.toast = fmt.Sprintf("已切换至 %d 首相似歌曲", len(songs))
		})
	}()
}

func (a *app) neOpenSong(song netease.Song, resume time.Duration, startPaused bool) {
	n := a.ensureNE()
	if n.svc == nil || strings.TrimSpace(song.ID) == "" {
		return
	}
	// 开播时避免和喜马拉雅串音。
	if a.xmBgActive() {
		a.xmSetPaused(true)
	}
	pl := &n.player
	if pl.cancel != nil {
		pl.cancel()
		pl.cancel = nil
	}
	if pl.audio != nil {
		pl.audio.Close()
		pl.audio = nil
	}
	pl.loadGen++
	gen := pl.loadGen
	ctx, cancel := context.WithCancel(context.Background())
	pl.cancel = cancel
	pl.active = true
	pl.song = song
	pl.source = netease.PlaySource{}
	pl.loading = true
	pl.paused = startPaused
	pl.ended = false
	pl.errMsg = ""
	pl.resume = max(0, resume)
	pl.lastPos = max(0, resume)
	pl.scrubbing = false
	pl.scrubPos = 0
	pl.lastDur = time.Duration(max(0, song.DurationSec)) * time.Second

	// 本地最近播放实时置顶。
	n.recentSongs = slices.DeleteFunc(n.recentSongs, func(s netease.Song) bool { return s.ID == song.ID })
	n.recentSongs = append([]netease.Song{song}, n.recentSongs...)

	// 同步加载歌词与评论。
	a.neLoadLyrics(song.ID)
	if n.commentsOpen || (n.lyricsOpen && n.npTab == 1) {
		a.neLoadComments(song.ID, true)
	}

	shouldPauseOnOpen := a.pauseOnOpen()
	svc := n.svc
	preferred := svc.PreferredQuality()
	openFn := a.openNEAudio
	if openFn == nil {
		openFn = openXMAudioStream
	}
	normOn := a.loudnessNorm

	go func() {
		rctx, rcancel := context.WithTimeout(ctx, neRequestTimeout)
		src, err := svc.ResolvePlay(rctx, song.ID, preferred)
		rcancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			a.post(func() {
				if a.ne != n || pl.loadGen != gen {
					return
				}
				pl.loading = false
				pl.errMsg = err.Error()
				a.syncNowPlaying()
				a.neSyncBgLoop()
			})
			return
		}
		opts := media.StreamOptions{
			Headers: map[string]string{
				"User-Agent": netease.DefaultUA,
				"Referer":    "https://music.163.com/",
			},
			Client:       svc.MediaClient(),
			LoudnessNorm: normOn,
		}
		actx, acancel := context.WithTimeout(ctx, neRequestTimeout)
		aud, aerr := openFn(actx, src.URL, opts)
		acancel()
		if ctx.Err() != nil {
			if aud != nil {
				aud.Close()
			}
			return
		}
		a.post(func() {
			if a.ne != n || pl.loadGen != gen || !pl.active {
				if aud != nil {
					aud.Close()
				}
				return
			}
			pl.loading = false
			pl.source = src
			if src.DurationSec > 0 && pl.lastDur <= 0 {
				pl.lastDur = time.Duration(src.DurationSec) * time.Second
			}
			if aerr != nil {
				pl.errMsg = aerr.Error()
				a.syncNowPlaying()
				a.neSyncBgLoop()
				return
			}
			pl.audio = aud
			gain, muted := a.sound(modeNetease)
			aud.SetLoudnessNorm(a.loudnessNorm)
			aud.SetMuted(muted)
			aud.SetVolume(gain)
			aud.SetSpeed(1.0)
			if pl.resume > 0 {
				if dur := pl.duration(); dur <= 0 || pl.resume < dur-2*time.Second {
					aud.Seek(pl.resume)
					pl.lastPos = pl.resume
				}
			}
			if startPaused || pl.paused || shouldPauseOnOpen() || (a.mode != modeNetease && (modeAutoPlaysOnEnter(a.mode) || a.otherModeAudioPlaying())) {
				pl.paused = true
				aud.Pause()
			} else {
				pl.paused = false
				aud.Play()
			}
			a.syncNowPlaying()
			a.neSyncBgLoop()
			a.syncAwake()
			a.syncFollowAway()
		})
	}()
}

func (a *app) neTogglePlay() {
	if a.ne == nil || !a.ne.player.active {
		return
	}
	a.neSetPaused(!a.ne.player.paused)
}

func (a *app) neSetPaused(paused bool) {
	n := a.ne
	if n == nil || !n.player.active {
		return
	}
	pl := &n.player
	pl.paused = paused
	if pl.audio == nil {
		if !paused && !pl.loading && pl.song.ID != "" {
			resume := pl.resume
			if pl.ended {
				resume = 0
			}
			a.neOpenSong(pl.song, resume, false)
		}
		a.syncNowPlaying()
		a.neSyncBgLoop()
		return
	}
	if paused {
		pl.audio.Pause()
		pl.resume = pl.position()
	} else {
		if a.xmBgActive() {
			a.xmSetPaused(true)
		}
		if pl.ended {
			pl.ended = false
			pl.audio.Seek(0)
			pl.lastPos = 0
		}
		gain, muted := a.sound(modeNetease)
		pl.audio.SetLoudnessNorm(a.loudnessNorm)
		pl.audio.SetMuted(muted)
		pl.audio.SetVolume(gain)
		pl.audio.Play()
	}
	a.syncNowPlaying()
	a.neSyncBgLoop()
	a.syncAwake()
	a.syncFollowAway()
}

func (a *app) neSeek(target time.Duration) {
	n := a.ne
	if n == nil || !n.player.active {
		return
	}
	pl := &n.player
	if dur := pl.duration(); dur > 0 {
		target = min(dur, target)
	}
	target = max(0, target)
	pl.resume = target
	pl.lastPos = target
	pl.scrubbing = false
	pl.ended = false
	if pl.audio != nil {
		pl.audio.Seek(target)
	}
	a.neUpdateActiveLyric(target, true)
	a.neInvalidateDesktopLyric()
	a.syncNowPlaying()
}

func (a *app) neSeekRelative(delta time.Duration) {
	if a.ne == nil || !a.ne.player.active {
		return
	}
	a.neSeek(a.ne.player.position() + delta)
}

func (a *app) neApplyVolume(gain float64, muted bool) {
	if a.ne == nil || a.ne.player.audio == nil {
		return
	}
	a.ne.player.audio.SetLoudnessNorm(a.loudnessNorm)
	a.ne.player.audio.SetMuted(muted)
	a.ne.player.audio.SetVolume(gain)
}

func (a *app) neStepTrack(delta int) {
	n := a.ne
	if n == nil || !n.player.active || len(n.player.queue) == 0 {
		return
	}
	pl := &n.player
	qLen := len(pl.queue)
	if qLen == 1 {
		a.neSeek(0)
		if pl.paused {
			a.neSetPaused(false)
		}
		return
	}
	var next int
	switch pl.playMode {
	case netease.PlayModeShuffle:
		next = rand.Intn(qLen)
		if next == pl.queueIdx {
			next = (pl.queueIdx + 1) % qLen
		}
	default:
		next = (pl.queueIdx + delta + qLen) % qLen
	}
	pl.queueIdx = next
	a.neOpenSong(pl.queue[next], 0, false)
}

func (a *app) neTick() {
	a.neTickCore(true)
}

func (a *app) neTickCore(invalidateDL bool) {
	n := a.ne
	if n == nil || !n.player.active || n.player.audio == nil {
		return
	}
	pl := &n.player
	aud := pl.audio
	if err := aud.Err(); err != nil && pl.errMsg == "" {
		pl.errMsg = err.Error()
		a.syncNowPlaying()
	}
	pos := pl.position()
	_ = pl.duration()
	a.neUpdateActiveLyric(pos, false)
	if invalidateDL {
		a.neInvalidateDesktopLyric()
	}

	if aud.Ended() && !pl.ended {
		pl.ended = true
		if pl.playMode == netease.PlayModeSingle {
			a.neSeek(0)
			aud.Play()
			return
		}
		a.neStepTrack(1)
		a.neSyncBgLoop()
	}
}

func (a *app) neSwitchQuality(q netease.QualityLevel) {
	n := a.ensureNE()
	if n.svc == nil {
		return
	}
	if !n.session.CanUseQuality(q) {
		tier := "VIP"
		if netease.QualityTierOf(q) == netease.TierSVIP {
			tier = "SVIP"
		}
		a.toast = fmt.Sprintf("「%s」需开通网易云黑胶 %s 才可开启", netease.QualityLabel(q), tier)
		return
	}
	n.qualityMenuOpen = false
	n.svc.SetPreferredQuality(q)
	if n.player.active && n.player.song.ID != "" {
		pos := n.player.position()
		paused := n.player.paused
		a.neOpenSong(n.player.song, pos, paused)
	}
	a.toast = "已切换音质：" + netease.QualityLabel(q)
}

func (a *app) neToggleLike(songID string) {
	n := a.ensureNE()
	if n.svc == nil || songID == "" {
		return
	}
	if !n.signedIn {
		a.neOpenLogin()
		return
	}
	target := !n.svc.IsLiked(songID)
	svc := n.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		err := svc.LikeSong(ctx, songID, target)
		cancel()
		a.post(func() {
			if err != nil {
				a.toast = err.Error()
				return
			}
			if target {
				a.toast = "已添加到我喜欢的音乐"
			} else {
				a.toast = "已取消喜欢"
			}
		})
	}()
}

func (a *app) neToggleSubscribe(d *neDetailState) {
	n := a.ensureNE()
	if n.svc == nil || d == nil || d.kind != neDetailPlaylist || d.subBusy {
		return
	}
	if !n.signedIn {
		a.neOpenLogin()
		return
	}
	d.subBusy = true
	target := !d.subscribed
	svc := n.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		err := svc.SubscribePlaylist(ctx, d.id, target)
		cancel()
		a.post(func() {
			d.subBusy = false
			if err != nil {
				a.toast = err.Error()
				return
			}
			d.subscribed = target
			n.mineLoaded = false
			a.toast = onOff(target, "已收藏歌单", "已取消收藏")
		})
	}()
}

func (a *app) neLoadLyrics(songID string) {
	n := a.ne
	if n == nil || n.svc == nil || songID == "" {
		return
	}
	ly := &n.lyrics
	if ly.songID == songID && (ly.loaded || ly.loading) {
		return
	}
	ly.gen++
	gen := ly.gen
	ly.songID = songID
	ly.lines = nil
	ly.loaded = false
	ly.loading = true
	ly.err = ""
	ly.activeIdx = 0
	ly.lastScroll = -1
	ly.list = ui.ListState{}
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		lines, err := svc.Lyrics(ctx, songID)
		cancel()
		a.post(func() {
			if a.ne != n || ly.gen != gen {
				return
			}
			ly.loading = false
			if err != nil {
				ly.err = err.Error()
				return
			}
			ly.loaded = true
			ly.lines = lines
			a.neUpdateActiveLyric(n.player.position(), true)
		})
	}()
}

func neActiveLyricIndex(lines []netease.LyricLine, posMs int) int {
	if len(lines) == 0 {
		return -1
	}
	idx := 0
	for i := range lines {
		if lines[i].TimeMs <= posMs+120 {
			idx = i
		} else {
			break
		}
	}
	return idx
}

func (a *app) neUpdateActiveLyric(pos time.Duration, forceScroll bool) {
	n := a.ne
	if n == nil || len(n.lyrics.lines) == 0 {
		return
	}
	idx := neActiveLyricIndex(n.lyrics.lines, int(pos.Milliseconds()))
	if idx < 0 {
		return
	}
	changed := idx != n.lyrics.activeIdx
	n.lyrics.activeIdx = idx
	if (changed || forceScroll) && n.lyricsOpen && n.npTab == 0 && n.lyrics.lastScroll != idx {
		n.lyrics.lastScroll = idx
		n.lyrics.list.ScrollTo(idx+neLyricPadLines, ui.Center)
	}
}

func (a *app) neLoadComments(songID string, reset bool) {
	n := a.ne
	if n == nil || n.svc == nil || songID == "" {
		return
	}
	cm := &n.comments
	if cm.songID != songID || reset {
		cm.gen++
		cm.songID = songID
		cm.items = nil
		cm.offset = 0
		cm.hasMore = true
		cm.loaded = false
		cm.loading = false
		cm.err = ""
		cm.list = ui.ListState{}
	}
	if cm.loading || (!cm.hasMore && cm.loaded) {
		return
	}
	gen := cm.gen
	offset := cm.offset
	cm.loading = true
	svc := n.svc

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), neRequestTimeout)
		pg, err := svc.SongComments(ctx, songID, offset, 25)
		cancel()
		a.post(func() {
			if a.ne != n || cm.gen != gen {
				return
			}
			cm.loading = false
			if err != nil {
				cm.err = err.Error()
				return
			}
			cm.loaded = true
			cm.total = pg.Total
			cm.hasMore = pg.HasMore
			cm.offset += len(pg.Items)
			cm.items = append(cm.items, pg.Items...)
		})
	}()
}

func (a *app) neMediaSession() (mediaSession, bool) {
	n := a.ne
	if n == nil {
		return mediaSession{}, false
	}
	pl := &n.player
	if !pl.active || pl.song.ID == "" ||
		(a.mode != modeNetease && (modeAutoPlaysOnEnter(a.mode) || a.otherModeAudioPlaying() || (pl.audio == nil && !pl.loading))) {
		return mediaSession{}, false
	}
	playing := !(pl.paused || pl.loading || pl.ended || pl.audio == nil)
	return mediaSession{
		title:   xmFirstNonEmpty(pl.song.Name, "网易云音乐"),
		artist:  xmFirstNonEmpty(pl.song.Artist, "网易云音乐"),
		album:   pl.song.Album,
		at:      pl.position(),
		dur:     pl.duration(),
		rate:    1.0,
		playing: playing,
		toggle:  func() { a.neSetPaused(playing) },
		stop:    a.neStopAudio,
		step:    a.neStepTrack,
		canPrev: len(pl.queue) > 0,
		canNext: len(pl.queue) > 0,
		seek:    a.neSeek,
	}, true
}

func (a *app) neListW(c *ui.Context) float32 {
	winW, _ := a.roomSize(c)
	return max(320, winW-a.pageLeft())
}

// ---------- 视图渲染 ----------

func (a *app) neView(c *ui.Context) {
	n := a.ensureNE()
	a.neEnsureActiveLoaded()
	a.neTick()
	if a.neActivelyPlaying() {
		if n.lyricsOpen {
			// 黑胶唱片旋转与歌词流动扫色均使用 30fps 平滑刷新。
			c.After(33 * time.Millisecond)
		} else {
			c.After(220 * time.Millisecond)
		}
		a.neInvalidateDesktopLyric()
	}

	immersive := n.lyricsOpen && n.player.active
	_, winH := a.roomSize(c)
	ui.Box(c.Key("ne-root")).Fill().Background(onOff(immersive, ui.Hex("#11131a"), pal.bg)).Clip().Children(func() {
		if immersive {
			// 背景层使用普通流 Fill() 作为最底层，严禁加 Absolute() 以免盖住前景 ne-shell。
			ui.Box(c.Key("ne-np-bg")).Fill().Clip().Children(func() {
				if n.img != nil && strings.TrimSpace(n.player.song.CoverURL) != "" {
					if bmp := n.img.getSized(netease.NormalizeImageURL(n.player.song.CoverURL, 400), coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(-60).Left(-60).Right(-60).Bottom(-60).Fit(ui.Cover).Blur(55)
					}
				}
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Gradient(ui.RGBA(14, 16, 24, 0.68), ui.RGBA(8, 10, 16, 0.86), 160)
			})
		}

		// 前景主壳层置于 ZIndex(10)，始终位于模糊背景之上、topRight(30) 与弹层(50/75)之下。
		shell := ui.Column(c.Key("ne-shell"))
		if immersive {
			shell.Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(10)
		} else {
			shell.Fill()
		}
		shell.Children(func() {
			a.neTopBar(c, n, immersive)
			ui.Column(c.Key("ne-main-body")).Grow(1).MinHeight(0).PaddingStart(onOff[float32](immersive, 0, a.pageLeft())).Children(func() {
				switch {
				case immersive:
					a.neNowPlayingView(c, n)
				case n.top() != nil:
					top := n.top()
					if top.kind == nePageSearch {
						a.neSearchView(c, n, top.search)
					} else {
						a.neDetailView(c, n, top.detail)
					}
				default:
					switch n.root {
					case neRootRank:
						a.neRankView(c, n)
					case neRootPlaylist:
						a.nePlaylistSquareView(c, n)
					case neRootMine:
						a.neMineView(c, n)
					case neRootHistory:
						a.neHistoryView(c, n)
					default:
						a.neDiscoverView(c, n)
					}
				}
			})
			if n.player.active {
				a.nePlayerBar(c, n, immersive)
			}
		})

		if !immersive {
			a.neDock(c, n, winH)
		}
		a.topRight(c)

		if n.commentsOpen || n.queueOpen {
			a.neSideDrawer(c, n)
		}
		if n.qualityMenuOpen && n.player.active {
			a.neQualityPopover(c, n)
		}
	})
}

func (a *app) neDock(c *ui.Context, n *neApp, winH float32) {
	dock, look := a.dockFrame(c, "ne-dock", winH, len(neRoots), 0)
	dock.Children(func() {
		for _, it := range neRoots {
			on := len(n.stack) == 0 && !n.lyricsOpen && n.root == it.root
			if dockRow(c, "ne-dock:"+it.key, it.icon, it.label, on, pal.accent, look, "") {
				a.neSelectRoot(it.root)
			}
		}
	})
}

func (a *app) neTopBar(c *ui.Context, n *neApp, immersive bool) {
	ui.Row(c.Key("ne-topbar")).Height(topBarHeight).Shrink(0).Padding(0, 8, 0, brandBarLeft()).Gap(4).
		AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "ne-top-left", func() {
			switch {
			case n.lyricsOpen:
				btnColor := onOff(immersive, white.Alpha(0.85), pal.muted)
				txtColor := onOff(immersive, white, pal.text)
				if iconButton(c.Key("ne-np-back"), neIconChevronDn, 18, btnColor, "收起播放页").Clicked() {
					n.lyricsOpen = false
				}
				rawText(c, xmFirstNonEmpty(n.player.song.Name, "正在播放")).FontSize(15).FontWeight(600).
					TextColor(txtColor).SingleLine().Shrink(1).MinWidth(0).MaxWidth(240)
			case n.top() != nil:
				// 提前捕获标题，避免点击返回清空 stack 后访问 nil 导致客户端崩溃。
				title := xmFirstNonEmpty(n.top().title, "详情")
				if iconButton(c.Key("ne-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.nePop()
				}
				rawText(c, title).FontSize(15).FontWeight(600).
					TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(240)
			default:
				a.brandSwitcher(c)
			}
		})

		if !immersive {
			left, fieldW := a.searchField(c)
			a.neSearchField(c, n, ui.Row(c.Key("ne-search-field")).Absolute().Top(10).Left(left).Width(fieldW), fieldW >= searchIconW)
		}
	})
}

func (a *app) neSearchField(c *ui.Context, n *neApp, field ui.Element, showLabel bool) {
	focused := c.Focused(n.searchBox)
	field.Height(36).Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
		Background(onOff(focused, pal.searchFocus, pal.searchTint)).
		Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
		Shadow(0, 6, 18, -8, pal.searchShadow)
	n.searchFieldEl = field
	field.Children(func() {
		in := ui.TextInputBase(c.Key("ne-search"), &a.query).Bind(&n.searchBox).Grow(1).MinWidth(0).
			Placeholder(tl("搜索歌曲、歌手、专辑、歌单…")).FontSize(13.5).Label(tl("搜索网易云音乐"))
		if in.Submitted() && !in.Composing() {
			a.neSearch(a.query)
		}
		if a.query != "" {
			if iconButton(c.Key("ne-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
				a.query = ""
			}
		}
		ui.Box(c).Width(1).Height(16).Background(pal.hairline)
		goBtn := ui.ButtonBase(c.Key("ne-go")).Height(30).PaddingX(12).Gap(5).Radius(7).
			AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮"))
		if goBtn.Hovered() {
			goBtn.Background(pal.hover)
		}
		goBtn.Children(func() {
			ui.Icon(c, iconSearch).Size(14, 14).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text))
			if showLabel {
				ui.Text(c, tl("搜索")).FontSize(13).FontWeight(600).
					TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text)).SingleLine()
			}
		})
		if goBtn.Clicked() {
			a.neSearch(a.query)
		}
	})
}

func (a *app) neSearchList(c *ui.Context) {
	n := a.ne
	if n == nil {
		return
	}
	q := strings.TrimSpace(a.query)
	if q == "" && len(n.newSongs) == 0 {
		return
	}
	left, width, top := a.searchDropdownPosition(c, n.searchFieldEl)
	ui.Column(c.Key("ne-sug-list")).Absolute().Top(top).Left(left).Width(width).Padding(8, 6).Gap(4).Radius(10).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
		if q == "" && len(n.newSongs) > 0 {
			ui.Text(c, tl("新歌热搜")).FontSize(11.5).FontWeight(600).TextColor(pal.faint).Padding(2, 8, 2, 8)
			ui.Row(c.Key("ne-hot-chips")).Padding(2, 8, 6, 8).Gap(6).Wrap().Children(func() {
				limit := min(8, len(n.newSongs))
				for i := range limit {
					w := strings.TrimSpace(n.newSongs[i].Name)
					if w == "" {
						continue
					}
					chip := ui.Box(c.Key(fmt.Sprintf("ne-hot:%d:%s", i, w))).Height(26).PaddingX(10).Radius(13).
						Center().Cursor(ui.CursorPointer).Label(rawStr(w)).KeepFocus()
					chip.Background(onOff(chip.Hovered(), pal.tabHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
					chip.HandleInput(func(ev ui.InputEvent) bool {
						if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
							a.neSearch(w)
							return true
						}
						return false
					})
					chip.Children(func() {
						rawText(c, w).FontSize(12).TextColor(pal.text).SingleLine()
					})
				}
			})
		}
		if a.hub != nil {
			a.hubEverywhereRow(c, q)
		}
	})
}

func neFormatPlayCount(n int64) string {
	if n <= 0 {
		return ""
	}
	if n >= 100000000 {
		return fmt.Sprintf("%.1f亿", float64(n)/100000000.0)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000.0)
	}
	return fmt.Sprintf("%d", n)
}

func (a *app) neDiscoverView(c *ui.Context, n *neApp) {
	winW := a.neListW(c)
	inset := xmPageInset(winW)
	cols := xmAlbumCols(winW, inset)

	// 严格按列数向下取整，避免最后一行孤零零挂一两张卡片留白。
	mineShow := 0
	if n.signedIn && len(n.userPlaylists) > 0 {
		mineShow = len(n.userPlaylists)
		if mineShow > cols {
			mineShow = cols
		}
	}
	recShow := len(n.recPlaylists)
	if recShow > cols*2 {
		recShow = cols * 2
	} else if recShow > cols {
		recShow = (recShow / cols) * cols
	}
	// 前 4 个核心官方榜若附带热门预览曲目，采用 2 列横向大卡片（对标原版）。
	officialCount := 0
	for i := 0; i < len(n.toplists) && i < 4; i++ {
		if len(n.toplists[i].PreviewTracks) > 0 {
			officialCount++
		}
	}
	useOfficialCards := officialCount >= 2
	topShow := len(n.toplists)
	if !useOfficialCards && topShow > cols {
		topShow = cols
	}
	newShow := min(12, len(n.newSongs))

	type discRow struct {
		kind    uint8 // 0=header, 1=quick, 2=shelfTitle, 3=playlistRow, 4=newSong, 5=officialPair
		title   string
		moreLbl string
		onMore  func()
		pls     []netease.Playlist
		songIdx int
	}
	var rows []discRow
	rows = append(rows, discRow{kind: 0})
	rows = append(rows, discRow{kind: 1})

	if mineShow > 0 {
		rows = append(rows, discRow{kind: 2, title: "我的歌单", moreLbl: "查看全部", onMore: func() { a.neSelectRoot(neRootMine) }})
		rows = append(rows, discRow{kind: 3, pls: n.userPlaylists[:mineShow]})
	}
	if recShow > 0 {
		rows = append(rows, discRow{kind: 2, title: "推荐歌单", moreLbl: "歌单广场", onMore: func() { a.neSelectRoot(neRootPlaylist) }})
		for i := 0; i < recShow; i += cols {
			rows = append(rows, discRow{kind: 3, pls: n.recPlaylists[i:min(i+cols, recShow)]})
		}
	}
	if topShow > 0 {
		rows = append(rows, discRow{kind: 2, title: "热门官方榜单", moreLbl: "查看全部", onMore: func() { a.neSelectRoot(neRootRank) }})
		if useOfficialCards {
			for i := 0; i < officialCount; i += 2 {
				rows = append(rows, discRow{kind: 5, pls: n.toplists[i:min(i+2, officialCount)]})
			}
		} else {
			rows = append(rows, discRow{kind: 3, pls: n.toplists[:topShow]})
		}
	}
	if newShow > 0 {
		rows = append(rows, discRow{kind: 2, title: "热门新歌"})
		for i := range newShow {
			rows = append(rows, discRow{kind: 4, songIdx: i})
		}
	}

	total := len(rows) + 1
	n.discoverList.KeepOffset = true
	n.discoverList.Key = func(row int) any {
		if row == len(rows) {
			return "ne-disc-foot"
		}
		r := rows[row]
		switch r.kind {
		case 0:
			return "ne-disc-hdr"
		case 1:
			return "ne-disc-quick"
		case 2:
			return "ne-sh:" + r.title
		case 3:
			return fmt.Sprintf("ne-pl:%d:%d:%s", cols, row, r.pls[0].ID)
		case 5:
			return fmt.Sprintf("ne-off:%d:%s", row, r.pls[0].ID)
		default:
			return "ne-ns:" + n.newSongs[r.songIdx].ID
		}
	}

	ui.List(c.Key("ne-disc-list"), &n.discoverList, total, func(row int) {
		if row == len(rows) {
			a.fqListFooter(c, "ne-disc", n.discoverLoading, n.discoverLoaded, len(rows)-2, false, n.discoverErr, "暂无推荐内容", nil, func() {
				a.neLoadDiscover(true)
			})
			return
		}
		r := rows[row]
		switch r.kind {
		case 0:
			ui.Row(c).Padding(10, inset+barGutter, 8, inset).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("发现音乐")).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
				ui.Spacer(c)
				if refreshIconButton(c.Key("ne-disc-refresh"), 14, pal.muted, "刷新推荐").Clicked() {
					a.neLoadDiscover(true)
				}
			})
		case 1:
			a.neQuickStrip(c, n, inset)
		case 2:
			ui.Row(c).Padding(14, inset+barGutter, 8, inset).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(3.5).Height(15).Radius(2).Background(pal.accent)
				ui.Text(c, tl(r.title)).FontSize(16).FontWeight(700).TextColor(pal.strong).SingleLine()
				ui.Spacer(c)
				if r.moreLbl != "" && r.onMore != nil {
					mb := ui.ButtonBase(c.Key("ne-more:"+r.title)).Height(26).PaddingX(8).Radius(6).AlignItems(ui.Center).FocusRing(false)
					mb.Children(func() {
						ui.Text(c, tl(r.moreLbl+" >")).FontSize(12).TextColor(onOff(mb.Hovered(), pal.accent, pal.muted)).SingleLine()
					})
					if mb.Clicked() {
						r.onMore()
					}
				}
			})
		case 3:
			ui.Row(c).Padding(4, inset+barGutter, 16, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					if j < len(r.pls) {
						pl := r.pls[j]
						a.nePlaylistCard(c.Key(fmt.Sprintf("disc:%d:%d:%s", row, j, pl.ID)), n, pl).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		case 5:
			ui.Row(c).Padding(4, inset+barGutter, 12, inset).Gap(14).AlignItems(ui.Stretch).Children(func() {
				for j := range 2 {
					if j < len(r.pls) {
						pl := r.pls[j]
						a.neOfficialToplistCard(c.Key(fmt.Sprintf("doff:%d:%s", j, pl.ID)), n, pl).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		case 4:
			a.neSongRow(c, n, n.newSongs, r.songIdx, inset, true)
		}
	}).Grow(1)
}

func (a *app) neQuickStrip(c *ui.Context, n *neApp, inset float32) {
	used := map[string]bool{}
	pickCover := func(cands ...string) string {
		first := ""
		for _, u := range cands {
			u = strings.TrimSpace(u)
			if u == "" {
				continue
			}
			if first == "" {
				first = u
			}
			if !used[u] {
				used[u] = true
				return u
			}
		}
		return first
	}
	plCover := func(list []netease.Playlist, idx int) string {
		if idx >= 0 && idx < len(list) {
			return list[idx].CoverURL
		}
		return ""
	}
	songCover := func(list []netease.Song, idx int) string {
		if idx >= 0 && idx < len(list) {
			return list[idx].CoverURL
		}
		return ""
	}

	items := []struct {
		key, title, sub, cover string
		from, to               ui.Color
		icon                   *ui.SVG
		fn                     func()
	}{
		{
			key: "daily", title: "每日推荐", sub: "根据口味每日更新的专属歌单",
			cover: pickCover(songCover(n.newSongs, 0), plCover(n.recPlaylists, 0), plCover(n.toplists, 0)),
			from:  ui.Hex("#b83b3b"), to: ui.Hex("#6b1d24"),
			icon: neIconDisc,
			fn:   func() { a.neOpenSpecialList(neDetailDaily, "每日推荐", "每天 6:00 更新的专属歌单") },
		},
		{
			key: "like", title: "我喜欢的音乐", sub: "你的红心歌曲一键播放",
			cover: pickCover(plCover(n.userPlaylists, 0), plCover(n.recPlaylists, 1)),
			from:  ui.Hex("#d4536b"), to: ui.Hex("#7a2841"),
			icon: neIconHeartFill,
			fn:   func() { a.neOpenLikedPlaylist() },
		},
		{
			key: "fm", title: "私人漫游", sub: "随心听懂你口味的相似好歌",
			cover: pickCover(plCover(n.recPlaylists, 1), songCover(n.newSongs, 1), plCover(n.toplists, 1)),
			from:  ui.Hex("#2e5f8a"), to: ui.Hex("#162c47"),
			icon: iconShuffle,
			fn:   func() { a.nePlayFM() },
		},
		{
			key: "simi", title: "相似歌曲", sub: "从你喜欢的歌延伸好音乐",
			cover: pickCover(plCover(n.recPlaylists, 2), songCover(n.newSongs, 2), plCover(n.toplists, 2)),
			from:  ui.Hex("#5a3f8c"), to: ui.Hex("#281d45"),
			icon: neIconMusicNote,
			fn: func() {
				seed := ""
				switch {
				case n.player.song.ID != "":
					seed = n.player.song.ID
				case len(n.recentSongs) > 0:
					seed = n.recentSongs[0].ID
				case len(n.newSongs) > 0:
					seed = n.newSongs[0].ID
				}
				if seed != "" {
					a.nePlaySimi(seed)
				} else {
					a.nePlayFM()
				}
			},
		},
		{
			key: "cloud", title: "音乐云盘", sub: "我的云端私藏曲目随时听",
			cover: pickCover(plCover(n.recPlaylists, 3), songCover(n.newSongs, 3), plCover(n.toplists, 3)),
			from:  ui.Hex("#9c6a34"), to: ui.Hex("#4b3016"),
			icon: neIconRank,
			fn:   func() { a.neOpenSpecialList(neDetailCloud, "音乐云盘", "已上传至网易云盘的私人歌曲") },
		},
	}

	ui.Row(c.Key("ne-quick")).Padding(4, inset+barGutter, 10, inset).Gap(12).Children(func() {
		for _, it := range items {
			item := it
			btn := ui.ButtonBase(c.Key("ne-q:"+item.key)).Height(184).Radius(14).Clip().
				Grow(1).Basis(0).MinWidth(0).FocusRing(false).Label(tl(item.title))
			hovered := btn.Hovered()
			hasCover := item.cover != ""
			btn.AnimatePose(ui.Pose{Y: onOff(hovered, float32(-3), 0)}, ui.Snappy).
				Border(1, onOff(hovered, pal.accent.Alpha(0.55), ui.RGBA(255, 255, 255, 0.14)))
			if hovered {
				btn.Shadow(0, 12, 28, -10, pal.cardShadow)
			}
			btn.Children(func() {
				// 底层普通流容器：放完整封面或专属双色渐变，避免 Absolute 遮挡前景。
				ui.Box(c).Fill().Clip().Children(func() {
					if hasCover {
						ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Children(func() {
							a.neCoverImage(c, n, item.cover, item.title, coverEdge)
						})
						ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(56).
							Gradient(ui.RGBA(10, 12, 18, 0.58), ui.RGBA(10, 12, 18, 0), 180)
						ui.Box(c).Absolute().Bottom(0).Left(0).Right(0).Height(78).
							Gradient(ui.RGBA(10, 12, 18, 0), ui.RGBA(10, 12, 18, 0.88), 180)
					} else {
						ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Gradient(item.from, item.to, 155)
					}
				})

				// 前景层：ZIndex(2) 固定在封面之上，中间留白让封面完整展示。
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(2).Padding(12).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, item.icon).Size(15, 15).TextColor(white).Shrink(0)
						rawText(c, item.title).FontSize(15.5).FontWeight(700).TextColor(white).
							SingleLine().Shrink(1).MinWidth(0).
							TextShadow(0, 1, 6, ui.RGBA(0, 0, 0, 0.6))
					})
					ui.Spacer(c)
					ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
						ui.Text(c, tl(item.sub)).FontSize(11.5).FontWeight(500).
							TextColor(white.Alpha(0.90)).LineHeight(1.38).MaxLines(2).
							Grow(1).MinWidth(0).TextShadow(0, 1, 4, ui.RGBA(0, 0, 0, 0.55))
						if hovered {
							ui.Box(c).Size(32, 32).Radius(16).Center().Shrink(0).
								Background(pal.accent).Shadow(0, 4, 12, -2, ui.RGBA(0, 0, 0, 0.45)).Children(func() {
								ui.Icon(c, iconPlay).Size(12, 12).TextColor(white)
							})
						}
					})
				})
			})
			if btn.Clicked() {
				item.fn()
			}
		}
	})
}

func (a *app) neRankView(c *ui.Context, n *neApp) {
	winW := a.neListW(c)
	inset := xmPageInset(winW)
	cols := xmAlbumCols(winW, inset)

	ui.Row(c.Key("ne-rank-hdr")).Padding(10, inset+barGutter, 8, inset).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("排行榜")).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
		ui.Spacer(c)
		if refreshIconButton(c.Key("ne-rank-refresh"), 14, pal.muted, "刷新榜单").Clicked() {
			a.neLoadDiscover(true)
		}
	})

	officialCount := 0
	for i := 0; i < len(n.toplists) && i < 4; i++ {
		if len(n.toplists[i].PreviewTracks) > 0 {
			officialCount++
		}
	}
	type rankRow struct {
		kind  uint8 // 0=heading, 1=officialPair, 2=gridRow
		title string
		pls   []netease.Playlist
	}
	var rows []rankRow
	if officialCount > 0 {
		rows = append(rows, rankRow{kind: 0, title: "官方榜"})
		for i := 0; i < officialCount; i += 2 {
			rows = append(rows, rankRow{kind: 1, pls: n.toplists[i:min(i+2, officialCount)]})
		}
	}
	rest := n.toplists[officialCount:]
	if len(rest) > 0 {
		rows = append(rows, rankRow{kind: 0, title: "全球与特色榜"})
		for i := 0; i < len(rest); i += cols {
			rows = append(rows, rankRow{kind: 2, pls: rest[i:min(i+cols, len(rest))]})
		}
	}
	n.rankList.KeepOffset = true
	ui.List(c.Key("ne-rank-grid"), &n.rankList, len(rows)+1, func(row int) {
		if row == len(rows) {
			a.fqListFooter(c, "ne-rank", n.discoverLoading, n.discoverLoaded, len(n.toplists), false, n.discoverErr, "暂无榜单数据", nil, func() {
				a.neLoadDiscover(true)
			})
			return
		}
		r := rows[row]
		switch r.kind {
		case 0:
			ui.Row(c).Padding(12, inset+barGutter, 8, inset).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(3.5).Height(15).Radius(2).Background(pal.accent)
				ui.Text(c, tl(r.title)).FontSize(16).FontWeight(700).TextColor(pal.strong).SingleLine()
			})
		case 1:
			ui.Row(c).Padding(4, inset+barGutter, 12, inset).Gap(14).AlignItems(ui.Stretch).Children(func() {
				for j := range 2 {
					if j < len(r.pls) {
						pl := r.pls[j]
						a.neOfficialToplistCard(c.Key(fmt.Sprintf("roff:%d:%s", j, pl.ID)), n, pl).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		default:
			ui.Row(c).Padding(4, inset+barGutter, 18, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					if j < len(r.pls) {
						pl := r.pls[j]
						a.nePlaylistCard(c.Key(fmt.Sprintf("rk:%d:%s", row*cols+j, pl.ID)), n, pl).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		}
	}).Grow(1)
}

func (a *app) nePlaylistSquareView(c *ui.Context, n *neApp) {
	winW := a.neListW(c)
	inset := xmPageInset(winW)
	cols := xmAlbumCols(winW, inset)

	ui.Row(c.Key("ne-pl-hdr")).Padding(10, inset+barGutter, 6, inset).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("歌单广场")).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
		ui.Spacer(c)
		if fqFilterChip(c, "ne-pl-hot", "热门", !n.plHighQuality, false).Clicked() && n.plHighQuality {
			n.plHighQuality = false
			a.neLoadPlaylists(true)
		}
		if fqFilterChip(c, "ne-pl-hq", "精品", n.plHighQuality, false).Clicked() && !n.plHighQuality {
			n.plHighQuality = true
			a.neLoadPlaylists(true)
		}
	})

	ui.Row(c.Key("ne-pl-cats")).Padding(2, inset+barGutter, 10, inset).Gap(6).Wrap().Children(func() {
		for _, cat := range nePlaylistCats {
			cc := cat
			if fqFilterChip(c, "ne-cat:"+cc, cc, n.plCat == cc, true).Clicked() && n.plCat != cc {
				n.plCat = cc
				a.neLoadPlaylists(true)
			}
		}
	})

	nRows := 0
	if len(n.plItems) > 0 {
		nRows = (len(n.plItems) + cols - 1) / cols
	}
	more := func() { a.neLoadPlaylists(false) }
	loadOnListEnd(&n.plList, len(n.plItems) > 0 && n.plHasMore && !n.plLoading && n.plErr == "", more)
	n.plList.KeepOffset = true
	ui.List(c.Key("ne-pl-grid"), &n.plList, nRows+1, func(row int) {
		if row == nRows {
			a.fqListFooter(c, "ne-pl", n.plLoading, n.plLoaded, len(n.plItems), n.plHasMore, n.plErr, "暂无歌单", more, func() {
				a.neLoadPlaylists(true)
			})
			return
		}
		start := row * cols
		ui.Row(c).Padding(4, inset+barGutter, 18, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				idx := start + j
				if idx < len(n.plItems) {
					pl := n.plItems[idx]
					a.nePlaylistCard(c.Key(fmt.Sprintf("pl:%d:%s", idx, pl.ID)), n, pl).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1)
}

func (a *app) neMineView(c *ui.Context, n *neApp) {
	if !n.signedIn {
		ui.Column(c.Key("ne-mine-login")).Grow(1).Center().Gap(12).Padding(32).Children(func() {
			ui.Box(c).Size(64, 64).Radius(20).Center().Background(pal.accent.Alpha(0.12)).Children(func() {
				ui.Icon(c, neIconMusicNote).Size(28, 28).TextColor(pal.accent)
			})
			ui.Text(c, tl("登录网易云音乐")).FontSize(17).FontWeight(700).TextColor(pal.strong)
			ui.Text(c, tl("同步你的红心歌单、每日推荐、音乐云盘与黑胶 VIP 音质")).FontSize(13).TextColor(pal.muted)
			btn := ui.ButtonBase(c.Key("ne-mine-go-login")).Row().Height(36).PaddingX(20).Radius(18).Center().Background(pal.accent).Label(tl("扫码 / Cookie 登录"))
			btn.Children(func() {
				ui.Text(c, tl("扫码 / Cookie 登录")).FontSize(13.5).FontWeight(600).TextColor(white)
			})
			if btn.Clicked() {
				a.neOpenLogin()
			}
		})
		return
	}

	winW := a.neListW(c)
	inset := xmPageInset(winW)
	cols := xmAlbumCols(winW, inset)

	var created, collected []netease.Playlist
	for _, pl := range n.userPlaylists {
		if n.session.UserID != "" && pl.CreatorID != "" && pl.CreatorID != n.session.UserID {
			collected = append(collected, pl)
		} else {
			created = append(created, pl)
		}
	}

	type mineRow struct {
		kind  uint8 // 0=hdr, 1=quick, 2=heading, 3=grid
		title string
		pls   []netease.Playlist
	}
	var rows []mineRow
	rows = append(rows, mineRow{kind: 0})
	rows = append(rows, mineRow{kind: 1})
	if len(created) > 0 {
		rows = append(rows, mineRow{kind: 2, title: fmt.Sprintf("我创建的歌单（%d）", len(created))})
		for i := 0; i < len(created); i += cols {
			rows = append(rows, mineRow{kind: 3, pls: created[i:min(i+cols, len(created))]})
		}
	}
	if len(collected) > 0 {
		rows = append(rows, mineRow{kind: 2, title: fmt.Sprintf("我收藏的歌单（%d）", len(collected))})
		for i := 0; i < len(collected); i += cols {
			rows = append(rows, mineRow{kind: 3, pls: collected[i:min(i+cols, len(collected))]})
		}
	}
	n.mineList.KeepOffset = true
	ui.List(c.Key("ne-mine-list"), &n.mineList, len(rows)+1, func(row int) {
		if row == len(rows) {
			a.fqListFooter(c, "ne-mine", n.mineLoading, n.mineLoaded, len(n.userPlaylists), false, n.mineErr, "暂无歌单", nil, func() {
				a.neLoadMine(true)
			})
			return
		}
		r := rows[row]
		switch r.kind {
		case 0:
			ui.Row(c).Padding(10, inset+barGutter, 8, inset).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("我的音乐")).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
				ui.Spacer(c)
				if refreshIconButton(c.Key("ne-mine-refresh"), 14, pal.muted, "刷新歌单").Clicked() {
					a.neLoadMine(true)
				}
			})
		case 1:
			a.neQuickStrip(c, n, inset)
		case 2:
			ui.Row(c).Padding(14, inset+barGutter, 8, inset).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(3.5).Height(15).Radius(2).Background(pal.accent)
				rawText(c, r.title).FontSize(16).FontWeight(700).TextColor(pal.strong).SingleLine()
			})
		default:
			ui.Row(c).Padding(6, inset+barGutter, 18, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					if j < len(r.pls) {
						pl := r.pls[j]
						a.nePlaylistCard(c.Key(fmt.Sprintf("mine:%d:%s", row*cols+j, pl.ID)), n, pl).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		}
	}).Grow(1)
}

func (a *app) neHistoryView(c *ui.Context, n *neApp) {
	winW := a.neListW(c)
	inset := xmPageInset(winW)

	ui.Row(c.Key("ne-hist-hdr")).Padding(10, inset+barGutter, 8, inset).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("最近播放")).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
		if len(n.recentSongs) > 0 {
			ui.Text(c, tl(fmt.Sprintf("共 %d 首", len(n.recentSongs)))).FontSize(12.5).TextColor(pal.muted).SingleLine()
		}
		ui.Spacer(c)
		if len(n.recentSongs) > 0 {
			pb := ui.ButtonBase(c.Key("ne-hist-playall")).Row().Height(30).PaddingX(12).Gap(5).Radius(15).
				AlignItems(ui.Center).Background(pal.accent).Label(tl("播放全部"))
			pb.Children(func() {
				ui.Icon(c, iconPlay).Size(11, 11).TextColor(white)
				ui.Text(c, tl("播放全部")).FontSize(12).FontWeight(600).TextColor(white)
			})
			if pb.Clicked() {
				a.nePlayQueue(n.recentSongs, 0)
			}
		}
		if n.signedIn {
			if refreshIconButton(c.Key("ne-hist-refresh"), 14, pal.muted, "刷新").Clicked() {
				a.neLoadHistory(true)
			}
		}
	})

	if !n.signedIn && len(n.recentSongs) == 0 {
		ui.Column(c.Key("ne-hist-empty")).Grow(1).Center().Gap(10).Children(func() {
			ui.Text(c, tl("登录后可同步云端最近播放记录")).FontSize(13.5).TextColor(pal.muted)
			if ui.Button(c.Key("ne-hist-login"), tl("立即登录")).Clicked() {
				a.neOpenLogin()
			}
		})
		return
	}

	n.historyList.KeepOffset = true
	ui.List(c.Key("ne-hist-list"), &n.historyList, len(n.recentSongs)+1, func(row int) {
		if row == len(n.recentSongs) {
			a.fqListFooter(c, "ne-hist", n.historyLoading, n.historyLoaded, len(n.recentSongs), false, n.historyErr, "暂无播放记录", nil, func() {
				a.neLoadHistory(true)
			})
			return
		}
		a.neSongRow(c, n, n.recentSongs, row, inset, true)
	}).Grow(1)
}

func neFilterDetailSongs(songs []netease.Song, query string) []netease.Song {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return songs
	}
	out := make([]netease.Song, 0, len(songs))
	for _, s := range songs {
		if strings.Contains(strings.ToLower(s.Name), q) ||
			strings.Contains(strings.ToLower(s.Artist), q) ||
			strings.Contains(strings.ToLower(s.Album), q) {
			out = append(out, s)
		}
	}
	return out
}

func (a *app) neDetailView(c *ui.Context, n *neApp, d *neDetailState) {
	if d == nil {
		return
	}
	winW := a.neListW(c)
	inset := xmPageInset(winW)
	wide := winW >= 780
	shown := neFilterDetailSongs(d.songs, d.filterQuery)

	const headRows = 3
	total := headRows + len(shown) + 1
	d.list.KeepOffset = true
	d.list.Key = func(row int) any {
		switch {
		case row == 0:
			return "ne-hero:" + d.id
		case row == 1:
			return "ne-fbar:" + d.id
		case row == 2:
			return "ne-th:" + d.id
		case row == headRows+len(shown):
			return "ne-foot:" + d.id
		default:
			return fmt.Sprintf("ne-s:%d:%s", row-headRows, shown[row-headRows].ID)
		}
	}

	ui.List(c.Key("ne-detail:"+d.id+":"+d.title), &d.list, total, func(row int) {
		switch {
		case row == 0:
			a.neDetailHero(c, n, d, inset)
		case row == 1:
			ui.Row(c.Key("ne-det-fbar")).Height(38).Padding(2, inset+barGutter, 4, inset).Gap(10).AlignItems(ui.Center).Children(func() {
				countText := fmt.Sprintf("歌曲 %d", len(d.songs))
				if strings.TrimSpace(d.filterQuery) != "" {
					countText = fmt.Sprintf("匹配 %d / %d", len(shown), len(d.songs))
				}
				ui.Text(c, rawStr(countText)).FontSize(13).FontWeight(600).TextColor(pal.strong).SingleLine()
				ui.Spacer(c)
				if len(d.songs) > 0 {
					focused := c.Focused(d.filterBox)
					box := ui.Row(c.Key("ne-det-filter")).Width(188).Height(28).Padding(0, 6, 0, 10).Gap(5).Radius(14).
						AlignItems(ui.Center).Background(onOff(focused, pal.searchFocus, pal.searchTint)).
						Border(1, onOff(focused, pal.focusBorder, pal.searchBorder))
					box.Children(func() {
						ui.Icon(c, iconSearch).Size(12, 12).TextColor(pal.faint).Shrink(0)
						ui.TextInputBase(c.Key("ne-det-filter-in"), &d.filterQuery).Bind(&d.filterBox).
							Grow(1).MinWidth(0).Placeholder(tl("搜索歌单内歌曲")).FontSize(12).Label(tl("搜索歌单内歌曲"))
						if d.filterQuery != "" {
							if iconButton(c.Key("ne-det-filter-clr"), iconClose, 11, pal.muted, "清空筛选").Clicked() {
								d.filterQuery = ""
							}
						}
					})
				}
			})
		case row == 2:
			a.neSongTableHeader(c, inset, wide)
		case row == headRows+len(shown):
			ui.Column(c).Padding(16, inset+barGutter, 32, inset).AlignItems(ui.Center).Gap(8).Children(func() {
				switch {
				case d.loading:
					ui.Text(c, tl("正在加载曲目…")).FontSize(12.5).TextColor(pal.faint)
				case d.err != "":
					a.fqErrorBanner(c, "ne-det", d.err, func() { a.neLoadDetail(d, true) })
				case len(d.songs) > 0 && len(shown) == 0:
					ui.Text(c, tl("未找到匹配的歌曲")).FontSize(13).TextColor(pal.faint)
				case d.loaded && len(d.songs) == 0:
					ui.Text(c, tl("暂无可播放歌曲")).FontSize(13).TextColor(pal.faint)
				}
			})
		default:
			a.neSongRow(c, n, shown, row-headRows, inset, wide)
		}
	}).Grow(1)
}

func (a *app) neDetailHero(c *ui.Context, n *neApp, d *neDetailState, inset float32) {
	ui.Column(c).Padding(12, inset+barGutter, 10, inset).Children(func() {
		ui.Row(c).Padding(18).Gap(20).Radius(16).AlignItems(ui.Start).
			Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
			cov := ui.Box(c).Size(140, 140).Radius(12).Clip().Background(pal.well).Border(1, pal.cardBorder).Shrink(0)
			cov.Children(func() {
				a.neCoverImage(c, n, d.coverURL, d.title, coverEdge)
			})
			ui.Column(c).Gap(9).Grow(1).MinWidth(0).Children(func() {
				rawText(c, xmFirstNonEmpty(d.title, "歌单详情")).FontSize(21).FontWeight(700).TextColor(pal.strong).LineHeight(1.25)
				ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
					if d.creator != "" {
						rawText(c, d.creator).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine()
					}
					if d.playCount > 0 {
						ui.Text(c, rawStr(neFormatPlayCount(d.playCount)+"次播放")).FontSize(12.5).TextColor(pal.muted).SingleLine()
					}
					if d.trackCount > 0 {
						ui.Text(c, tl(fmt.Sprintf("共 %d 首", d.trackCount))).FontSize(12.5).TextColor(pal.muted).SingleLine()
					}
				})
				if desc := strings.TrimSpace(d.description); desc != "" {
					txt := rawText(c, desc).FontSize(12.5).LineHeight(1.5).TextColor(pal.muted)
					if !d.introOpen {
						txt.MaxLines(2)
					}
				}
				ui.Row(c).Gap(10).Margin(4, 0, 0, 0).AlignItems(ui.Center).Wrap().Children(func() {
					playAll := ui.ButtonBase(c.Key("ne-det-play")).Row().Height(34).PaddingX(16).Gap(6).Radius(17).
						AlignItems(ui.Center).FocusRing(false).Background(pal.accent).Disabled(len(d.songs) == 0).Label(tl("播放全部"))
					playAll.Children(func() {
						ui.Icon(c, iconPlay).Size(12, 12).TextColor(white)
						ui.Text(c, tl("播放全部")).FontSize(13).FontWeight(600).TextColor(white)
					})
					if playAll.Clicked() && len(d.songs) > 0 {
						a.nePlayQueue(d.songs, 0)
					}

					shuf := ui.ButtonBase(c.Key("ne-det-shuffle")).Row().Height(34).PaddingX(14).Gap(6).Radius(17).
						AlignItems(ui.Center).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Disabled(len(d.songs) == 0).Label(tl("随机播放"))
					shuf.Children(func() {
						ui.Icon(c, iconShuffle).Size(13, 13).TextColor(pal.text)
						ui.Text(c, tl("随机播放")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
					})
					if shuf.Clicked() && len(d.songs) > 0 {
						n.player.playMode = netease.PlayModeShuffle
						if n.svc != nil {
							n.svc.SetPlayMode(netease.PlayModeShuffle)
						}
						a.nePlayQueue(d.songs, rand.Intn(len(d.songs)))
					}

					if d.kind == neDetailPlaylist && !d.isOwner {
						subLbl := onOff(d.subscribed, "已收藏", "收藏歌单")
						subIcon := onOff(d.subscribed, iconCheck, fqIconPlus)
						if fqActionPill(c, "ne-det-sub", subIcon, subLbl, d.subscribed).Disabled(d.subBusy).Clicked() {
							a.neToggleSubscribe(d)
						}
					}
				})
			})
		})
	})
}

func (a *app) neSongTableHeader(c *ui.Context, inset float32, showAlbum bool) {
	ui.Row(c).Height(32).Padding(0, inset+barGutter+14, 0, inset+14).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "#").FontSize(11.5).TextColor(pal.faint).Width(30).TextAlign(ui.Center)
		ui.Box(c).Width(36)
		ui.Text(c, tl("歌曲")).FontSize(11.5).TextColor(pal.faint).Grow(2).Basis(0).MinWidth(0)
		ui.Text(c, tl("歌手")).FontSize(11.5).TextColor(pal.faint).Grow(1).Basis(0).MinWidth(0)
		if showAlbum {
			ui.Text(c, tl("专辑")).FontSize(11.5).TextColor(pal.faint).Grow(1).Basis(0).MinWidth(0)
		}
		ui.Box(c).Width(28)
		ui.Text(c, tl("时长")).FontSize(11.5).TextColor(pal.faint).Width(44).TextAlign(ui.End)
	})
	ui.Box(c).Height(1).Margin(0, inset+barGutter, 2, inset).Background(pal.hairline)
}

func (a *app) neSongRow(c *ui.Context, n *neApp, queue []netease.Song, idx int, inset float32, showAlbum bool) {
	s := queue[idx]
	isCur := n.player.active && n.player.song.ID != "" && n.player.song.ID == s.ID
	liked := n.svc != nil && n.svc.IsLiked(s.ID)

	ui.Box(c).Padding(1, inset+barGutter, 1, inset).Children(func() {
		row := ui.Row(c.Key(fmt.Sprintf("ne-row:%d:%s", idx, s.ID))).Height(50).Padding(0, 14).Gap(12).Radius(10).AlignItems(ui.Center)
		switch {
		case isCur:
			row.Background(onOff(row.Hovered(), pal.accent.Alpha(0.14), pal.raised)).
				Border(1, pal.accent.Alpha(0.28)).
				Shadow(0, 4, 14, -8, pal.cardShadow)
		case row.Hovered():
			row.Background(pal.hover)
		}

		row.Children(func() {
			// 点击主区域播放歌曲。
			main := ui.ButtonBase(c.Key("play")).Row().Gap(12).AlignItems(ui.Center).Grow(1).MinWidth(0).FocusRing(false).Label(rawStr(s.Name))
			main.Children(func() {
				if isCur {
					ui.Box(c).Width(30).Center().Shrink(0).Children(func() {
						ui.Icon(c, onOff(n.player.paused, iconPause, iconPlay)).Size(12, 12).TextColor(pal.accent)
					})
				} else {
					ui.Text(c, fmt.Sprintf("%02d", idx+1)).FontSize(12).FontFeatures("tnum").TextColor(pal.faint).Width(30).TextAlign(ui.Center).SingleLine()
				}
				cov := ui.Box(c).Size(36, 36).Radius(6).Clip().Background(pal.well).Border(1, pal.cardBorder).Shrink(0)
				cov.Children(func() {
					a.neCoverImage(c, n, s.CoverURL, s.Name, thumbEdge)
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(2).Basis(0).MinWidth(0).Children(func() {
					rawText(c, xmFirstNonEmpty(s.Name, "未知歌曲")).FontSize(13.5).
						FontWeight(onOff(isCur, 600, 400)).
						TextColor(onOff(isCur, pal.accent, pal.text)).
						SingleLine().Shrink(1).MinWidth(0)
					if s.HasHiRes {
						neTinyTag(c, "Hi-Res", ui.Hex("#9b59b6"))
					} else if s.HasSQ {
						neTinyTag(c, "SQ", ui.Hex("#d4941a"))
					}
					if s.IsVIP {
						neTinyTag(c, "VIP", pal.accent)
						if !n.session.IsVIP && !n.session.IsSVIP {
							neTinyTag(c, "试听", ui.Hex("#e67e22"))
						}
					} else if s.IsPaid {
						neTinyTag(c, "付费", ui.Hex("#e67e22"))
					}
				})
				rawText(c, s.Artist).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Basis(0).MinWidth(0)
				if showAlbum {
					rawText(c, s.Album).FontSize(12).TextColor(pal.faint).SingleLine().Grow(1).Basis(0).MinWidth(0)
				}
			})
			if main.Clicked() {
				if isCur {
					a.neTogglePlay()
				} else {
					a.nePlayQueue(queue, idx)
				}
			}

			likeIcon := onOff(liked, neIconHeartFill, iconHeart)
			likeColor := onOff(liked, pal.accent, pal.faint)
			if iconButton(c.Key("like"), likeIcon, 14, likeColor, onOff(liked, "取消喜欢", "喜欢")).Clicked() {
				a.neToggleLike(s.ID)
			}

			durText := "--:--"
			if s.DurationSec > 0 {
				durText = xmDurationClock(s.DurationSec)
			}
			ui.Text(c, rawStr(durText)).FontSize(12).FontFeatures("tnum").TextColor(onOff(isCur, pal.accent, pal.faint)).Width(44).TextAlign(ui.End).SingleLine()
		})
	})
}

func (a *app) neSearchView(c *ui.Context, n *neApp, st *neSearchState) {
	if st == nil {
		return
	}
	winW := a.neListW(c)
	inset := xmPageInset(winW)
	cols := xmAlbumCols(winW, inset)

	ui.Row(c.Key("ne-s-hdr")).Padding(10, inset+barGutter, 8, inset).Gap(10).AlignItems(ui.Center).Children(func() {
		rawText(c, st.keyword).FontSize(18).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
		ui.Spacer(c)
		for _, tb := range []struct {
			tab   neSearchTab
			label string
		}{
			{neSearchTabSong, "单曲"},
			{neSearchTabPlaylist, "歌单"},
			{neSearchTabAlbum, "专辑"},
			{neSearchTabArtist, "歌手"},
		} {
			cur := tb.tab
			if fqFilterChip(c, fmt.Sprintf("ne-stab:%d", cur), tb.label, st.tab == cur, false).Clicked() && st.tab != cur {
				st.tab = cur
				a.neLoadSearch(st, true)
			}
		}
	})

	more := func() { a.neLoadSearch(st, false) }
	switch st.tab {
	case neSearchTabSong:
		loadOnListEnd(&st.list, len(st.songs) > 0 && st.hasMore && !st.loading && st.err == "", more)
		ui.List(c.Key("ne-s-songs:"+st.keyword), &st.list, len(st.songs)+1, func(row int) {
			if row == len(st.songs) {
				a.fqListFooter(c, "ne-ss", st.loading, st.loaded, len(st.songs), st.hasMore, st.err, "未找到相关歌曲", more, func() { a.neLoadSearch(st, true) })
				return
			}
			a.neSongRow(c, n, st.songs, row, inset, winW >= 780)
		}).Grow(1)
	case neSearchTabPlaylist:
		nRows := (len(st.playlists) + cols - 1) / cols
		loadOnListEnd(&st.list, len(st.playlists) > 0 && st.hasMore && !st.loading && st.err == "", more)
		ui.List(c.Key("ne-s-pls:"+st.keyword), &st.list, nRows+1, func(row int) {
			if row == nRows {
				a.fqListFooter(c, "ne-sp", st.loading, st.loaded, len(st.playlists), st.hasMore, st.err, "未找到相关歌单", more, func() { a.neLoadSearch(st, true) })
				return
			}
			start := row * cols
			ui.Row(c).Padding(4, inset+barGutter, 18, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					idx := start + j
					if idx < len(st.playlists) {
						a.nePlaylistCard(c.Key(fmt.Sprintf("spl:%d:%s", idx, st.playlists[idx].ID)), n, st.playlists[idx]).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		}).Grow(1)
	case neSearchTabAlbum:
		nRows := (len(st.albums) + cols - 1) / cols
		loadOnListEnd(&st.list, len(st.albums) > 0 && st.hasMore && !st.loading && st.err == "", more)
		ui.List(c.Key("ne-s-als:"+st.keyword), &st.list, nRows+1, func(row int) {
			if row == nRows {
				a.fqListFooter(c, "ne-sa", st.loading, st.loaded, len(st.albums), st.hasMore, st.err, "未找到相关专辑", more, func() { a.neLoadSearch(st, true) })
				return
			}
			start := row * cols
			ui.Row(c).Padding(4, inset+barGutter, 18, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					idx := start + j
					if idx < len(st.albums) {
						al := st.albums[idx]
						a.neSimpleCard(c.Key(fmt.Sprintf("sal:%d:%s", idx, al.ID)), n, al.CoverURL, al.Name, al.Artist, func() {
							a.neOpenAlbum(al.ID, al.Name, al.Artist, al.CoverURL)
						}).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		}).Grow(1)
	case neSearchTabArtist:
		nRows := (len(st.artists) + cols - 1) / cols
		loadOnListEnd(&st.list, len(st.artists) > 0 && st.hasMore && !st.loading && st.err == "", more)
		ui.List(c.Key("ne-s-ars:"+st.keyword), &st.list, nRows+1, func(row int) {
			if row == nRows {
				a.fqListFooter(c, "ne-sr", st.loading, st.loaded, len(st.artists), st.hasMore, st.err, "未找到相关歌手", more, func() { a.neLoadSearch(st, true) })
				return
			}
			start := row * cols
			ui.Row(c).Padding(4, inset+barGutter, 18, inset).Gap(xmCardGap).AlignItems(ui.Start).Children(func() {
				for j := range cols {
					idx := start + j
					if idx < len(st.artists) {
						ar := st.artists[idx]
						a.neSimpleCard(c.Key(fmt.Sprintf("sar:%d:%s", idx, ar.ID)), n, ar.CoverURL, ar.Name, "歌手", func() {
							a.neOpenArtist(ar.ID, ar.Name, ar.CoverURL)
						}).Grow(1).Basis(0).MinWidth(0)
					} else {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					}
				}
			})
		}).Grow(1)
	}
}

// ---------- 沉浸播放页（整页高清同步滚动歌词 + 热评） ----------

func (a *app) neNowPlayingView(c *ui.Context, n *neApp) {
	pl := &n.player
	song := pl.song
	liked := n.svc != nil && n.svc.IsLiked(song.ID)
	bilingual := n.svc == nil || n.svc.BilingualLyric()
	winW := a.neListW(c)
	pos := pl.position()
	rotDeg := float32(math.Mod(pos.Seconds()*15.0, 360.0))

	glassPill := func(key string, icon *ui.SVG, label string, on bool) ui.Element {
		b := ui.ButtonBase(c.Key(key)).Row().Height(32).PaddingX(14).Gap(6).Radius(16).
			AlignItems(ui.Center).FocusRing(false).Label(tl(label))
		bg := ui.RGBA(255, 255, 255, 0.12)
		bd := ui.RGBA(255, 255, 255, 0.20)
		fg := white.Alpha(0.92)
		if on {
			bg = pal.accent.Alpha(0.28)
			bd = pal.accent.Alpha(0.65)
			fg = white
		} else if b.Hovered() {
			bg = ui.RGBA(255, 255, 255, 0.20)
		}
		b.Background(bg).Border(1, bd).Children(func() {
			if icon != nil {
				ui.Icon(c, icon).Size(14, 14).TextColor(onOff(on, pal.accent, fg))
			}
			ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
		})
		return b
	}

	ui.Box(c.Key("ne-np-wrap")).Grow(1).MinHeight(0).FillWidth().Center().Padding(4, 32, 14, 32).Children(func() {
		ui.Row(c.Key("ne-np")).Fill().MaxWidth(1160).Gap(52).AlignItems(ui.Stretch).Children(func() {
			// 左栏：纯粹黑胶唱片 + 极简白色唱针 + 试听提示 + 操作胶囊（对照原版桌面端）
			ui.Column(c.Key("ne-np-left")).Width(min(float32(400), max(280, winW*0.40))).Center().Gap(18).Shrink(0).Children(func() {
				ui.Box(c.Key("ne-vinyl-stage")).Size(304, 340).Children(func() {
					// 外圈半透光环 + 黑胶唱片 + 圆形封面
					ui.Box(c.Key("ne-vinyl-halo")).Absolute().Top(36).Left(2).Size(300, 300).Radius(150).Center().
						Background(ui.RGBA(255, 255, 255, 0.08)).Border(1, ui.RGBA(255, 255, 255, 0.12)).Children(func() {
						disc := ui.Box(c.Key("ne-vinyl-disc")).Size(278, 278).Radius(139).Center().
							Background(ui.Hex("#141519")).Border(2, ui.RGBA(255, 255, 255, 0.10)).
							Shadow(0, 20, 52, -10, ui.RGBA(0, 0, 0, 0.68))
						if a.neActivelyPlaying() || pos > 0 {
							disc.Rotate(rotDeg)
						}
						disc.Children(func() {
							ui.Box(c).Size(242, 242).Radius(121).Center().Border(1, ui.RGBA(255, 255, 255, 0.05)).Children(func() {
								ui.Box(c).Size(212, 212).Radius(106).Center().Border(1, ui.RGBA(255, 255, 255, 0.06)).Children(func() {
									cov := ui.Box(c).Size(186, 186).Radius(93).Clip().Background(ui.Hex("#20222a")).
										Border(2, ui.RGBA(255, 255, 255, 0.12))
									cov.Children(func() {
										a.neCoverImage(c, n, song.CoverURL, song.Name, coverEdge)
									})
								})
							})
						})
					})
					// 极简白色唱针：播放时落盘，暂停时抬起
					ui.Box(c.Key("ne-vinyl-arm")).Absolute().Top(-52).Left(78).Size(148, 148).Center().IgnoreInput(true).
						AnimatePose(ui.Pose{Rotate: onOff[float32](a.neActivelyPlaying(), 6, -20)}, ui.Smooth).Children(func() {
						ui.Icon(c, neVinylTonearm).Size(148, 148).TextColor(white.Alpha(0.94))
					})
				})

				if pl.source.IsTrial {
					ui.Row(c.Key("ne-np-trial")).Height(24).PaddingX(12).Radius(12).AlignItems(ui.Center).
						Background(ui.RGBA(0, 0, 0, 0.36)).Border(1, ui.RGBA(255, 255, 255, 0.12)).Children(func() {
						ui.Text(c, tl("正在试听 VIP 片段")).FontSize(11.5).FontWeight(500).TextColor(ui.Hex("#f5c26b")).SingleLine()
					})
				}

				ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Justify(ui.Center).Children(func() {
					if glassPill("ne-np-like", onOff(liked, neIconHeartFill, iconHeart), onOff(liked, "已喜欢", "喜欢"), liked).Clicked() {
						a.neToggleLike(song.ID)
					}
					if glassPill("ne-np-simi", iconShuffle, "相似漫游", false).Clicked() {
						a.nePlaySimi(song.ID)
					}
					if glassPill("ne-np-dl", neIconLyrics, onOff(n.desktopLyric.open, "关闭桌词", "桌面歌词"), n.desktopLyric.open).Clicked() {
						a.neToggleDesktopLyric()
					}
				})
			})

			// 右栏：原版歌名元信息头 + 分段切换 + 流动歌词 / 云村热评
			ui.Column(c.Key("ne-np-right")).Font(neLyricFontFamily()).Grow(1).MinWidth(0).MinHeight(0).Padding(12, 0, 4, 0).Gap(10).Children(func() {
				// 歌名 + 标签 + 可点击专辑/歌手
				ui.Column(c.Key("ne-np-meta")).PaddingX(16).Gap(6).Shrink(0).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						rawText(c, xmFirstNonEmpty(song.Name, "正在播放")).FontSize(26).FontWeight(700).
							TextColor(white).SingleLine().Shrink(1).MinWidth(0).
							TextShadow(0, 2, 10, ui.RGBA(0, 0, 0, 0.35))
						if song.IsVIP {
							neTinyTag(c, "VIP", ui.Hex("#e6a23c"))
						}
						if pl.source.IsTrial {
							neTinyTag(c, "试听", ui.Hex("#f59e0b"))
						}
						if pl.source.QualityLabel != "" {
							neTinyTag(c, pl.source.QualityLabel, white.Alpha(0.86))
						}
					})
					ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
						if song.Album != "" {
							alBtn := ui.ButtonBase(c.Key("ne-np-album")).FocusRing(false)
							alBtn.Children(func() {
								rawText(c, "专辑："+song.Album).FontSize(13).
									TextColor(onOff(alBtn.Hovered(), white, white.Alpha(0.68))).SingleLine().MaxWidth(260)
							})
							if alBtn.Clicked() && song.AlbumID != "" {
								a.neOpenAlbum(song.AlbumID, song.Album, song.Artist, song.CoverURL)
							}
						}
						artBtn := ui.ButtonBase(c.Key("ne-np-artist")).FocusRing(false)
						artBtn.Children(func() {
							rawText(c, "歌手："+xmFirstNonEmpty(song.Artist, "未知歌手")).FontSize(13).
								TextColor(onOff(artBtn.Hovered(), white, white.Alpha(0.68))).SingleLine()
						})
						if artBtn.Clicked() && song.ArtistID != "" {
							a.neOpenArtist(song.ArtistID, song.Artist, song.CoverURL)
						}
					})
				})

				ui.Row(c).PaddingX(16).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
					if glassPill("ne-np-tab:lrc", nil, "歌词", n.npTab == 0).Clicked() {
						n.npTab = 0
						a.neUpdateActiveLyric(pos, true)
					}
					if glassPill("ne-np-tab:cm", nil, "云村热评", n.npTab == 1).Clicked() {
						n.npTab = 1
						a.neLoadComments(song.ID, false)
					}
					ui.Spacer(c)
					if n.npTab == 0 {
						curSize := a.neInAppLyricFontSize()
						// 紧凑暗玻璃歌词字号调节：A- / 当前字号复位 / A+
						ui.Row(c.Key("ne-np-lrc-size")).Height(32).Padding(0, 4).Gap(2).Radius(16).
							AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.10)).
							Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
							sizeBtn := func(key, text, label string, w float32, enabled bool) ui.Element {
								b := ui.ButtonBase(c.Key(key)).Width(w).Height(24).Radius(12).Center().
									FocusRing(false).Disabled(!enabled).Label(tl(label))
								if b.Hovered() && enabled {
									b.Background(ui.RGBA(255, 255, 255, 0.16))
								}
								b.Children(func() {
									rawText(c, text).FontSize(12).FontWeight(600).
										TextColor(onOff(enabled, white.Alpha(0.92), white.Alpha(0.35))).SingleLine()
								})
								return b
							}
							if sizeBtn("ne-np-lrc-smaller", "A-", "减小歌词字号", 28, curSize > neInAppLyricMinSize).Clicked() {
								n.lyrics.fontSize = max(neInAppLyricMinSize, curSize-2)
							}
							if sizeBtn("ne-np-lrc-reset", fmt.Sprintf("%.0f", curSize), "重置歌词字号", 28, true).Clicked() {
								n.lyrics.fontSize = neInAppLyricDefaultSize
							}
							if sizeBtn("ne-np-lrc-larger", "A+", "增大歌词字号", 28, curSize < neInAppLyricMaxSize).Clicked() {
								n.lyrics.fontSize = min(neInAppLyricMaxSize, curSize+2)
							}
						})
					}
					if n.npTab == 0 && n.svc != nil {
						lbl := onOff(bilingual, "双语：开", "双语：关")
						if glassPill("ne-np-bilingual", nil, lbl, bilingual).Clicked() {
							n.svc.SetBilingualLyric(!bilingual)
						}
					}
				})

				if n.npTab == 1 {
					ui.Box(c).Grow(1).MinHeight(0).Radius(14).Background(ui.RGBA(0, 0, 0, 0.25)).Clip().Children(func() {
						a.neCommentsList(c, n, "np")
					})
					return
				}

				ly := &n.lyrics
				if ly.loading {
					ui.Column(c).Grow(1).Center().Children(func() {
						ui.Text(c, tl("正在加载歌词…")).FontSize(15).TextColor(white.Alpha(0.6))
					})
					return
				}
				if ly.loaded && len(ly.lines) == 0 {
					ui.Column(c).Grow(1).Center().Children(func() {
						ui.Text(c, tl("纯音乐，请欣赏")).FontSize(18).TextColor(white.Alpha(0.75))
					})
					return
				}
				if ly.err != "" && len(ly.lines) == 0 {
					ui.Column(c).Grow(1).Center().Children(func() {
						a.fqErrorBanner(c, "ne-lrc", ly.err, func() {
							ly.songID = ""
							a.neLoadLyrics(song.ID)
						})
					})
					return
				}

				total := len(ly.lines) + neLyricPadLines*2
				ly.list.KeepOffset = true
				curSize := a.neInAppLyricFontSize()
				inactiveSize := max(float32(13), curSize*0.79)
				transActiveSize := max(float32(12), curSize*0.66)
				transInactiveSize := max(float32(11), curSize*0.60)
				padActive := max(float32(10), curSize*0.62)
				padInactive := max(float32(8), curSize*0.48)
				activeProg := neDesktopLyricLineProgress(ly.lines, ly.activeIdx, int(pos.Milliseconds()), int(pl.duration().Milliseconds()))
				black := ui.RGB(0, 0, 0)
				fade := []ui.GradientStop{
					{Color: ui.Transparent, At: 0},
					{Color: black, At: 0.12},
					{Color: black, At: 0.88},
					{Color: ui.Transparent, At: 1},
				}
				ui.List(c.Key("ne-lrc-list:"+ly.songID), &ly.list, total, func(row int) {
					if row < neLyricPadLines || row >= neLyricPadLines+len(ly.lines) {
						ui.Box(c).Height(56)
						return
					}
					idx := row - neLyricPadLines
					ln := ly.lines[idx]
					active := idx == ly.activeIdx
					dist := idx - ly.activeIdx
					if dist < 0 {
						dist = -dist
					}
					baseAlpha := neLyricRowAlpha(dist)
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("lrc:%d", idx))).Column().Gap(4).AlignItems(ui.Start).
						Padding(onOff(active, padActive, padInactive), 16).Radius(10).FocusRing(false).Label(rawStr(ln.Text))
					hovered := btn.Hovered()
					if hovered {
						btn.Background(ui.RGBA(255, 255, 255, 0.08))
					}
					btn.Children(func() {
						if active {
							ui.Box(c.Key(fmt.Sprintf("lrc-hi-wrap:%d", idx))).Children(func() {
								rawText(c, ln.Text).
									FontSize(curSize).
									FontWeight(600).
									LetterSpacing(0.5).
									TextColor(white.Alpha(0.42)).
									LineHeight(1.42)
								if activeProg > 0.001 {
									rightInset := (1 - activeProg) * 100
									ui.Box(c.Key(fmt.Sprintf("lrc-hi:%d", idx))).Absolute().Top(0).Left(0).Right(0).Bottom(0).
										ClipInsetPercent(0, rightInset, 0, 0, 0).Children(func() {
										rawText(c, ln.Text).
											FontSize(curSize).
											FontWeight(600).
											LetterSpacing(0.5).
											TextColor(white).
											LineHeight(1.42).
											TextShadow(0, 1, 10, ui.RGBA(0, 0, 0, 0.36))
									})
								}
							})
						} else {
							rawText(c, ln.Text).
								FontSize(inactiveSize).
								FontWeight(400).
								LetterSpacing(0.4).
								TextColor(onOff(hovered, white.Alpha(0.90), white.Alpha(baseAlpha))).
								LineHeight(1.42)
						}
						if bilingual && ln.Trans != "" {
							rawText(c, ln.Trans).
								FontSize(onOff(active, transActiveSize, transInactiveSize)).
								FontWeight(400).
								LetterSpacing(0.3).
								TextColor(onOff(active, white.Alpha(0.80), white.Alpha(baseAlpha*0.78))).
								LineHeight(1.38)
						}
					})
					if btn.Clicked() {
						a.neSeek(time.Duration(ln.TimeMs) * time.Millisecond)
					}
				}).Grow(1).MinHeight(0).MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: fade})
			})
		})
	})
}

// ---------- 底部常驻迷你播控条 ----------

func (a *app) nePlayerBar(c *ui.Context, n *neApp, immersive bool) {
	pl := &n.player
	pos := pl.position()
	dur := pl.duration()
	winW, _ := a.roomSize(c)
	compact := winW < 1020
	liked := n.svc != nil && n.svc.IsLiked(pl.song.ID)

	barBg := onOff(immersive, ui.RGBA(12, 14, 20, 0.72), pal.raised)
	barBorder := onOff(immersive, ui.RGBA(255, 255, 255, 0.12), pal.cardBorder)
	fgMain := onOff(immersive, white, pal.strong)
	fgSub := onOff(immersive, white.Alpha(0.68), pal.muted)
	fgIcon := onOff(immersive, white.Alpha(0.88), pal.text)

	ui.Column(c.Key("ne-player-bar-wrap")).Shrink(0).ZIndex(40).Background(barBg).Children(func() {
		ui.Box(c).Height(1).Background(barBorder)
		ui.Row(c.Key("ne-player-bar")).Height(nePlayerBarH).Padding(0, 16, 0, onOff[float32](immersive, 18, a.pageLeft()+14)).Gap(onOff[float32](compact, 8, 12)).
			AlignItems(ui.Center).Children(func() {
			// 左：当前单曲封面 + 信息 + 红心
			infoBtn := ui.ButtonBase(c.Key("ne-bar-song")).Row().Gap(10).Padding(5, 8).Radius(10).
				Width(onOff[float32](compact, 180, 240)).Shrink(1).MinWidth(130).
				AlignItems(ui.Center).FocusRing(false).Tooltip(tl("展开/收起歌词"))
			if infoBtn.Hovered() {
				infoBtn.Background(onOff(immersive, ui.RGBA(255, 255, 255, 0.10), pal.hover))
			}
			infoBtn.Children(func() {
				cov := ui.Box(c).Size(46, 46).Radius(8).Clip().Background(pal.well).Border(1, barBorder).Shrink(0)
				cov.Children(func() {
					a.neCoverImage(c, n, pl.song.CoverURL, pl.song.Name, thumbEdge)
				})
				ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						rawText(c, xmFirstNonEmpty(pl.song.Name, "准备播放…")).
							FontSize(13.5).FontWeight(600).TextColor(fgMain).SingleLine().Shrink(1).MinWidth(0)
						if pl.source.IsTrial {
							ui.Row(c).Height(16).PaddingX(4).Radius(4).AlignItems(ui.Center).Background(pal.accent.Alpha(0.22)).Shrink(0).Children(func() {
								ui.Text(c, tl("试听")).FontSize(9.5).FontWeight(700).TextColor(pal.accent).SingleLine()
							})
						} else if pl.source.QualityLabel != "" && !compact {
							ui.Row(c).Height(16).PaddingX(4).Radius(4).AlignItems(ui.Center).
								Background(onOff(immersive, ui.RGBA(255, 255, 255, 0.14), pal.hover)).Shrink(0).Children(func() {
								rawText(c, pl.source.QualityLabel).FontSize(9.5).FontWeight(600).TextColor(fgSub).SingleLine()
							})
						}
					})
					if pl.errMsg != "" {
						rawText(c, pl.errMsg).FontSize(11).TextColor(pal.accent).SingleLine()
					} else if pl.loading {
						ui.Text(c, tl("正在解析音频…")).FontSize(11.5).TextColor(fgSub).SingleLine()
					} else {
						rawText(c, xmFirstNonEmpty(pl.song.Artist, pl.song.Album)).FontSize(11.5).TextColor(fgSub).SingleLine()
					}
				})
			})
			if infoBtn.Clicked() {
				n.lyricsOpen = !n.lyricsOpen
				if n.lyricsOpen {
					a.neUpdateActiveLyric(pos, true)
				}
			}

			if iconButton(c.Key("ne-bar-like"), onOff(liked, neIconHeartFill, iconHeart), 15, onOff(liked, pal.accent, fgSub), onOff(liked, "取消喜欢", "喜欢")).Clicked() {
				a.neToggleLike(pl.song.ID)
			}

			// 中：播控按钮 + 进度条
			ui.Row(c.Key("ne-bar-transport")).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
				if iconButton(c.Key("ne-prev"), xmIconPrevTrack, 16, fgIcon, "上一首").Clicked() {
					a.neStepTrack(-1)
				}
				playBtn := ui.ButtonBase(c.Key("ne-play-toggle")).Size(38, 38).Radius(19).Center().
					FocusRing(false).Background(pal.accent).Label(tl(onOff(pl.paused, "播放", "暂停")))
				if playBtn.Hovered() {
					playBtn.Opacity(0.9)
				}
				playBtn.Children(func() {
					ui.Icon(c, onOff(pl.paused, iconPlay, iconPause)).Size(15, 15).TextColor(white)
				})
				if playBtn.Clicked() {
					a.neTogglePlay()
				}
				if iconButton(c.Key("ne-next"), xmIconNextTrack, 16, fgIcon, "下一首").Clicked() {
					a.neStepTrack(1)
				}
			})

			ui.Row(c.Key("ne-bar-progress")).Grow(1).MinWidth(110).Gap(8).AlignItems(ui.Center).Children(func() {
				displayPos := pos
				if pl.scrubbing {
					displayPos = pl.scrubPos
				}
				ui.Text(c, rawStr(fmtClock(displayPos))).FontSize(11.5).FontFeatures("tnum").TextColor(fgSub).SingleLine().Shrink(0)
				maxSec := max(1.0, dur.Seconds())
				sec := min(maxSec, max(0.0, displayPos.Seconds()))
				slider := ui.Slider(c.Key("ne-seek"), &sec, 0, maxSec).Step(1).Grow(1).MinWidth(60).
					Disabled(dur <= 0).Label(tl("播放进度"))
				pressed := slider.Pressed()
				changed := slider.Changed()
				switch {
				case pressed:
					pl.scrubbing = true
					if changed {
						pl.scrubPos = time.Duration(sec * float64(time.Second))
						a.neUpdateActiveLyric(pl.scrubPos, true)
						a.neInvalidateDesktopLyric()
					}
				case pl.scrubbing:
					target := pl.scrubPos
					if changed {
						target = time.Duration(sec * float64(time.Second))
					}
					a.neSeek(target)
				case changed:
					a.neSeek(time.Duration(sec * float64(time.Second)))
				}
				ui.Text(c, rawStr(fmtClock(dur))).FontSize(11.5).FontFeatures("tnum").TextColor(onOff(immersive, white.Alpha(0.5), pal.faint)).SingleLine().Shrink(0)
			})

			// 右：循环模式、完整 6 档音质（含 VIP 标注）、词、桌词、评、队列、音量
			modeIcon := neIconRepeat
			switch pl.playMode {
			case netease.PlayModeSingle:
				modeIcon = neIconRepeatOne
			case netease.PlayModeShuffle:
				modeIcon = iconShuffle
			}
			if iconButton(c.Key("ne-playmode"), modeIcon, 15, onOff(pl.playMode != netease.PlayModeLoop, pal.accent, fgSub), pl.playMode.Label()).Clicked() {
				pl.playMode = pl.playMode.Next()
				if n.svc != nil {
					n.svc.SetPlayMode(pl.playMode)
				}
				a.toast = "播放模式：" + pl.playMode.Label()
			}

			if n.svc != nil && !compact {
				curQ := n.svc.PreferredQuality()
				qBtn := ui.ButtonBase(c.Key("ne-quality-btn")).Row().Height(28).PaddingX(10).Gap(5).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("音质")).Tooltip(tl("选择播放音质"))
				qBg := onOff(immersive, ui.RGBA(255, 255, 255, 0.12), pal.pillBg)
				qBd := onOff(immersive, ui.RGBA(255, 255, 255, 0.20), pal.pillBorder)
				if n.qualityMenuOpen || qBtn.Hovered() {
					qBg = onOff(immersive, ui.RGBA(255, 255, 255, 0.20), pal.hover)
				}
				qBtn.Background(qBg).Border(1, qBd).Children(func() {
					rawText(c, netease.QualityLabel(curQ)).FontSize(12).FontWeight(500).TextColor(fgIcon).SingleLine()
					ui.Icon(c, neIconChevronDn).Size(12, 12).TextColor(fgSub)
				})
				if qBtn.Clicked() {
					n.commentsOpen = false
					n.queueOpen = false
					n.qualityMenuOpen = !n.qualityMenuOpen
				}
			}

			if fqActionPill(c, "ne-btn-lrc", neIconLyrics, "词", n.lyricsOpen).Clicked() {
				n.lyricsOpen = !n.lyricsOpen
				if n.lyricsOpen {
					n.npTab = 0
					a.neUpdateActiveLyric(pos, true)
				}
			}
			if fqActionPill(c, "ne-btn-dl", neIconLyrics, "桌词", n.desktopLyric.open).Clicked() {
				a.neToggleDesktopLyric()
			}
			if n.desktopLyric.open && n.desktopLyric.locked {
				if iconButton(c.Key("ne-dl-unlock"), neIconUnlock, 15, pal.accent, "解锁桌面歌词").Clicked() {
					a.neSetDesktopLyricLocked(false)
				}
			}
			if fqActionPill(c, "ne-btn-cm", iconChat, "评论", n.commentsOpen).Clicked() {
				n.queueOpen = false
				n.commentsOpen = !n.commentsOpen
				if n.commentsOpen {
					a.neLoadComments(pl.song.ID, false)
				}
			}
			if fqActionPill(c, "ne-btn-q", neIconQueue, "队列", n.queueOpen).Clicked() {
				n.commentsOpen = false
				n.queueOpen = !n.queueOpen
			}

			if !compact {
				silent := a.muted || a.volume <= 0.001
				if iconButton(c.Key("ne-mute"), onOff(silent, iconMuted, iconVolume), 15, fgSub, onOff(silent, "取消静音", "静音")).Clicked() {
					if silent {
						v := a.volume
						if v <= 0.01 {
							v = 0.7
						}
						a.setVolume(v, false)
					} else {
						a.setVolume(a.volume, true)
					}
				}
				vol := a.loudness()
				if ui.Slider(c.Key("ne-vol"), &vol, 0, a.maxVolume()).Step(0.02).Width(68).Label(tl("音量")).Changed() {
					a.setVolume(vol, vol <= 0.001)
				}
			}
		})
	})
}

// ---------- 完整 9 档音质选择浮层 ----------

func (a *app) neQualityPopover(c *ui.Context, n *neApp) {
	ui.Box(c.Key("ne-q-backdrop")).Absolute().Fill().ZIndex(70).
		Background(ui.RGBA(0, 0, 0, 0.14)).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				n.qualityMenuOpen = false
				return true
			}
			return false
		})

	curQ := netease.QualityHigher
	if n.svc != nil {
		curQ = n.svc.PreferredQuality()
	}

	ui.Column(c.Key("ne-q-popover")).Absolute().Right(140).Bottom(nePlayerBarH+10).Width(308).Padding(10).Gap(3).
		Radius(14).Background(pal.popover).Border(1, pal.popoverBd).
		Shadow(0, 18, 44, -10, pal.cardShadow).ZIndex(75).Children(func() {
		ui.Row(c).Padding(4, 10, 6, 10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("播放音质")).FontSize(13.5).FontWeight(700).TextColor(pal.strong).Grow(1)
			tierText := "普通账号"
			if n.session.IsSVIP {
				tierText = "黑胶 SVIP"
			} else if n.session.IsVIP {
				tierText = "黑胶 VIP"
			}
			ui.Text(c, rawStr(tierText)).FontSize(11).TextColor(onOff(n.session.IsVIP || n.session.IsSVIP, pal.accent, pal.faint))
		})
		ui.Box(c).Height(1).Margin(0, 6, 3, 6).Background(pal.hairline)

		for _, q := range netease.QualityOrder {
			lv := q
			tier := netease.QualityTierOf(lv)
			allowed := n.session.CanUseQuality(lv)
			selected := curQ == lv && allowed

			row := ui.ButtonBase(c.Key("ne-qopt:"+string(lv))).Row().Padding(8, 10).Gap(8).Radius(9).
				AlignItems(ui.Center).FocusRing(false).Label(rawStr(netease.QualityLabel(lv)))
			if selected {
				row.Background(pal.accent.Alpha(0.12))
			} else if row.Hovered() {
				row.Background(pal.hover)
			}
			row.Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						txtColor := pal.text
						if selected {
							txtColor = pal.accent
						} else if !allowed {
							txtColor = pal.muted
						}
						rawText(c, netease.QualityLabel(lv)).FontSize(13).
							FontWeight(onOff(selected, 700, 500)).TextColor(txtColor).SingleLine()
						switch tier {
						case netease.TierSVIP:
							neTinyTag(c, "SVIP", ui.Hex("#d4a017"))
						case netease.TierVIP:
							neTinyTag(c, "VIP", pal.accent)
						}
					})
					rawText(c, netease.QualityDesc(lv)).FontSize(11).TextColor(pal.faint).SingleLine()
				})
				switch {
				case selected:
					ui.Icon(c, iconCheck).Size(15, 15).TextColor(pal.accent).Shrink(0)
				case !allowed:
					ui.Icon(c, neIconLock).Size(13.5, 13.5).TextColor(pal.faint).Shrink(0)
				}
			})
			if row.Clicked() {
				a.neSwitchQuality(lv)
			}
		}
	})
}

// ---------- 右侧轻量抽屉（评论 / 播放队列） ----------

func (a *app) neSideDrawer(c *ui.Context, n *neApp) {
	winW, _ := a.roomSize(c)
	bottomOffset := float32(0)
	if n.player.active {
		bottomOffset = nePlayerBarH
	}
	drawerW := min(float32(400), max(300, winW-a.pageLeft()-24))

	ui.Box(c.Key("ne-drawer-backdrop")).Absolute().Top(topBarHeight).Left(0).Right(0).Bottom(bottomOffset).ZIndex(48).
		Background(ui.RGBA(0, 0, 0, 0.2)).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				n.commentsOpen = false
				n.queueOpen = false
				return true
			}
			return false
		})

	ui.Column(c.Key("ne-side-drawer")).Absolute().Top(topBarHeight+8).Right(14).Bottom(bottomOffset+10).Width(drawerW).
		Radius(16).Clip().Background(pal.popover).Border(1, pal.popoverBd).
		Shadow(0, 20, 48, -12, pal.cardShadow).ZIndex(50).Children(func() {
		if n.commentsOpen {
			ui.Row(c).Height(46).Padding(0, 12, 0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconChat).Size(15, 15).TextColor(pal.accent)
				ui.Text(c, tl("云村评论")).FontSize(14.5).FontWeight(700).TextColor(pal.strong).Grow(1).SingleLine()
				if iconButton(c.Key("ne-cm-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
					n.commentsOpen = false
				}
			})
			ui.Box(c).Height(1).Background(pal.hairline)
			a.neCommentsList(c, n, "drawer")
			return
		}

		// 播放队列
		ui.Row(c).Height(46).Padding(0, 12, 0, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, neIconQueue).Size(15, 15).TextColor(pal.accent)
			ui.Text(c, tl(fmt.Sprintf("播放队列（%d）", len(n.player.queue)))).FontSize(14.5).FontWeight(700).TextColor(pal.strong).Grow(1).SingleLine()
			if len(n.player.queue) > 0 {
				if iconButton(c.Key("ne-q-clear"), neIconTrash, 14, pal.muted, "清空队列").Clicked() {
					n.player.queue = nil
					n.player.queueIdx = 0
				}
			}
			if iconButton(c.Key("ne-q-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
				n.queueOpen = false
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)
		ui.List(c.Key("ne-q-list"), &n.queueList, len(n.player.queue), func(row int) {
			s := n.player.queue[row]
			cur := n.player.song.ID == s.ID
			btn := ui.ButtonBase(c.Key(fmt.Sprintf("nq:%d:%s", row, s.ID))).Row().Height(46).Padding(0, 14).Gap(10).
				AlignItems(ui.Center).FocusRing(false).Label(rawStr(s.Name))
			switch {
			case cur:
				btn.Background(pal.accent.Alpha(0.12))
			case btn.Hovered():
				btn.Background(pal.hover)
			}
			btn.Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					rawText(c, s.Name).FontSize(13).FontWeight(onOff(cur, 600, 400)).TextColor(onOff(cur, pal.accent, pal.text)).SingleLine()
					rawText(c, s.Artist).FontSize(11).TextColor(pal.muted).SingleLine()
				})
				if s.DurationSec > 0 {
					ui.Text(c, rawStr(xmDurationClock(s.DurationSec))).FontSize(11.5).FontFeatures("tnum").TextColor(pal.faint).SingleLine()
				}
			})
			if btn.Clicked() {
				n.player.queueIdx = row
				a.neOpenSong(s, 0, false)
			}
		}).Grow(1)
	})
}

func (a *app) neCommentsList(c *ui.Context, n *neApp, scope string) {
	cm := &n.comments
	more := func() { a.neLoadComments(cm.songID, false) }
	loadOnListEnd(&cm.list, len(cm.items) > 0 && cm.hasMore && !cm.loading && cm.err == "", more)
	ui.List(c.Key("ne-cm-list:"+scope+":"+cm.songID), &cm.list, len(cm.items)+1, func(row int) {
		if row == len(cm.items) {
			a.fqListFooter(c, "ne-cm-"+scope, cm.loading, cm.loaded, len(cm.items), cm.hasMore, cm.err, "暂无评论", more, more)
			return
		}
		item := cm.items[row]
		ui.Column(c).Padding(10, 14, 0, 14).Gap(5).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.neAvatar(c, n, item.AvatarURL, item.User, 26)
				rawText(c, xmFirstNonEmpty(item.User, "云村听友")).FontSize(12.5).FontWeight(600).TextColor(pal.muted).SingleLine().Grow(1).MinWidth(0)
				if item.Likes > 0 {
					ui.Text(c, tl(count(int(item.Likes)))).FontSize(11).TextColor(pal.faint).SingleLine()
				}
			})
			rawText(c, item.Content).FontSize(13).LineHeight(1.5).TextColor(pal.text)
			if item.RepliedContent != "" {
				ui.Box(c).Padding(6, 10).Radius(6).Background(pal.hover).Children(func() {
					rep := item.RepliedContent
					if item.RepliedUser != "" {
						rep = "@" + item.RepliedUser + "：" + rep
					}
					rawText(c, rep).FontSize(12).TextColor(pal.muted).LineHeight(1.4)
				})
			}
			if item.CreatedAt > 0 {
				ts := time.UnixMilli(item.CreatedAt)
				meta := ago(ts, time.Now())
				if item.Location != "" {
					meta += " · " + item.Location
				}
				ui.Text(c, rawStr(meta)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
			ui.Box(c).Height(1).Margin(4, 0, 0, 0).Background(pal.hairline)
		})
	}).Grow(1)
}

// ---------- 卡片与通用图片 ----------

func (a *app) nePlaylistCard(c *ui.Context, n *neApp, pl netease.Playlist) ui.Element {
	meta := pl.Creator
	if meta == "" && pl.TrackCount > 0 {
		meta = fmt.Sprintf("%d 首", pl.TrackCount)
	}
	if pl.UpdateFreq != "" {
		meta = pl.UpdateFreq
	}
	btn := ui.ButtonBase(c).Column().AlignItems(ui.Stretch).Justify(ui.Start).
		Gap(7).FocusRing(false).Label(rawStr(pl.Name))
	hovered := btn.Hovered()
	btn.Children(func() {
		cover := ui.Box(c).AspectRatio(1.0).Radius(12).Clip().Background(pal.well).
			Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder)).
			AnimatePose(ui.Pose{Y: onOff(hovered, float32(-2), 0)}, ui.Snappy)
		if hovered {
			cover.Shadow(0, 10, 24, -8, pal.cardShadow)
		}
		cover.Children(func() {
			a.neCoverImage(c, n, pl.CoverURL, pl.Name, coverEdge)
			if pl.PlayCount > 0 {
				ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(7).Gap(3).Radius(10).
					AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.46)).Children(func() {
					ui.Icon(c, iconPlay).Size(8, 8).TextColor(white.Alpha(0.92))
					ui.Text(c, rawStr(neFormatPlayCount(pl.PlayCount))).FontSize(10).FontWeight(600).TextColor(white).SingleLine()
				})
			}
			if hovered {
				ui.Box(c).Absolute().Right(8).Bottom(8).Size(32, 32).Radius(16).Center().
					Background(pal.accent).Shadow(0, 4, 12, -2, ui.RGBA(0, 0, 0, 0.4)).Children(func() {
					ui.Icon(c, iconPlay).Size(12, 12).TextColor(white)
				})
			}
		})
		ui.Column(c).Gap(2).Children(func() {
			rawText(c, pl.Name).FontSize(13).FontWeight(600).LineHeight(1.32).
				TextColor(onOff(hovered, pal.accent, pal.text)).MaxLines(2)
			if meta != "" {
				rawText(c, meta).FontSize(11.5).TextColor(pal.muted).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.neOpenPlaylist(pl)
	}
	return btn
}

func neTinyTag(c *ui.Context, label string, clr ui.Color) {
	ui.Row(c).Height(16).PaddingX(4.5).Radius(3.5).AlignItems(ui.Center).
		Border(1, clr.Alpha(0.60)).Background(clr.Alpha(0.08)).Shrink(0).Children(func() {
		rawText(c, label).FontSize(9.5).FontWeight(600).TextColor(clr).SingleLine()
	})
}

func (a *app) neOfficialToplistCard(c *ui.Context, n *neApp, pl netease.Playlist) ui.Element {
	btn := ui.ButtonBase(c).Row().Padding(14).Gap(16).Radius(14).AlignItems(ui.Center).
		FocusRing(false).Label(rawStr(pl.Name))
	hovered := btn.Hovered()
	btn.Background(onOff(hovered, pal.hover, pal.raised)).
		Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder))
	if hovered {
		btn.Shadow(0, 10, 24, -10, pal.cardShadow)
	}
	btn.Children(func() {
		// 精致叠层封面视觉（对照原版桌面端榜单精选）
		covWrap := ui.Box(c).Size(102, 92).Shrink(0)
		covWrap.Children(func() {
			ui.Box(c).Absolute().Left(22).Top(12).Size(70, 70).Radius(8).Background(pal.well).Border(1, pal.cardBorder).Opacity(0.55)
			ui.Box(c).Absolute().Left(11).Top(6).Size(80, 80).Radius(9).Background(pal.well).Border(1, pal.cardBorder).Opacity(0.80)
			cov := ui.Box(c).Absolute().Left(0).Top(0).Size(92, 92).Radius(10).Clip().Background(pal.well).
				Border(1, pal.cardBorder)
			cov.Children(func() {
				a.neCoverImage(c, n, pl.CoverURL, pl.Name, coverEdge)
				if hovered {
					ui.Box(c).Absolute().Right(6).Bottom(6).Size(28, 28).Radius(14).Center().
						Background(pal.accent).Shadow(0, 4, 10, -2, ui.RGBA(0, 0, 0, 0.4)).Children(func() {
						ui.Icon(c, iconPlay).Size(11, 11).TextColor(white)
					})
				}
			})
		})
		ui.Column(c).Gap(6).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				rawText(c, pl.Name).FontSize(16).FontWeight(700).
					TextColor(onOff(hovered, pal.accent, pal.strong)).SingleLine().Shrink(1).MinWidth(0)
				ui.Spacer(c)
				if pl.UpdateFreq != "" {
					rawText(c, pl.UpdateFreq).FontSize(11).TextColor(pal.faint).SingleLine().Shrink(0)
				}
			})
			for i := 0; i < len(pl.PreviewTracks) && i < 3; i++ {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf("%d", i+1)).FontSize(12).FontWeight(700).
						TextColor(onOff(i == 0, pal.accent, pal.muted)).Width(12).SingleLine()
					rawText(c, pl.PreviewTracks[i]).FontSize(12.5).
						TextColor(onOff(i == 0, pal.text, pal.muted)).SingleLine().Grow(1).MinWidth(0)
				})
			}
		})
	})
	if btn.Clicked() {
		a.neOpenPlaylist(pl)
	}
	return btn
}

func (a *app) neSimpleCard(c *ui.Context, n *neApp, coverURL, title, sub string, onClick func()) ui.Element {
	btn := ui.ButtonBase(c).Column().AlignItems(ui.Stretch).Justify(ui.Start).
		Gap(7).FocusRing(false).Label(rawStr(title))
	hovered := btn.Hovered()
	btn.Children(func() {
		cover := ui.Box(c).AspectRatio(1.0).Radius(12).Clip().Background(pal.well).
			Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder))
		cover.Children(func() {
			a.neCoverImage(c, n, coverURL, title, coverEdge)
		})
		ui.Column(c).Gap(2).Children(func() {
			rawText(c, title).FontSize(13).FontWeight(600).TextColor(onOff(hovered, pal.accent, pal.text)).MaxLines(2)
			if sub != "" {
				rawText(c, sub).FontSize(11.5).TextColor(pal.muted).SingleLine()
			}
		})
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
	return btn
}

func (a *app) neCoverImage(c *ui.Context, n *neApp, coverURL, title string, maxEdge int) {
	if n != nil && n.img != nil && strings.TrimSpace(coverURL) != "" {
		if bmp := n.img.getSized(netease.NormalizeImageURL(coverURL, 400), maxEdge); bmp != nil {
			ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			return
		}
	}
	ui.Column(c).Fill().Center().Gap(4).Padding(6).Children(func() {
		ui.Icon(c, neIconMusicNote).Size(20, 20).TextColor(pal.faint)
	})
}

func (a *app) neAvatar(c *ui.Context, n *neApp, avatarURL, name string, size float32) {
	ui.Box(c).Size(size, size).Radius(size/2).Clip().Center().Background(pal.accent.Alpha(0.16)).Shrink(0).Children(func() {
		if n != nil && n.img != nil && strings.TrimSpace(avatarURL) != "" {
			if bmp := n.img.getSized(netease.NormalizeImageURL(avatarURL, 160), int(size*2)); bmp != nil {
				ui.Image(c, bmp).Fill().Fit(ui.Cover)
				return
			}
		}
		initial := "云"
		for _, r := range strings.TrimSpace(name) {
			initial = string(r)
			break
		}
		rawText(c, initial).FontSize(size*0.48).FontWeight(700).TextColor(pal.accent)
	})
}
