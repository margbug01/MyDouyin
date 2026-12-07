package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

func newBiliSponsorTestApp(t *testing.T, svc bili.Service, srv *httptest.Server) (*app, *ui.Tester, *biliOpenedPlayers) {
	t.Helper()
	a, tt, opened := newBiliTestApp(t, svc)
	if srv != nil {
		a.biliBSBOn = true
		a.biliBSBServer = srv.URL
		a.biliBSBServerDraft = srv.URL
	}
	a.newBiliSponsorBlock = func(cfg bili.SponsorBlockConfig) *bili.SponsorBlockClient {
		if srv != nil {
			cfg.HTTPClient = srv.Client()
		}
		return bili.NewSponsorBlockClient(cfg)
	}
	return a, tt, opened
}

func TestBiliSponsorDefaultOffAndEmptyServerNoRequests(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000000"
	prefix := bili.SponsorHashPrefix(bvid)
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-mute", "cid": "1000", "category": "jumpscare", "actionType": "mute", "segment": []float64{10, 25}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 9, BVID: bvid, CID: 1000, Title: "默认关闭测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 9, BVID: id, CID: 1000, Title: "默认关闭测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 1000, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliTestApp(t, svc)
	a.newBiliSponsorBlock = func(cfg bili.SponsorBlockConfig) *bili.SponsorBlockClient {
		cfg.HTTPClient = srv.Client()
		return bili.NewSponsorBlockClient(cfg)
	}
	if a.biliBSBOn || a.biliBSBServer != "" {
		t.Fatalf("defaults = (on=%v, server=%q), want (false, '')", a.biliBSBOn, a.biliBSBServer)
	}

	a.switchMode(modeBili)
	waitUntil(t, a, tt, "feed ready", func() bool { return tt.HasText("默认关闭测试") })
	if err := tt.Click("默认关闭测试"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "player ready", func() bool {
		return a.bili.player != nil && a.bili.player.pl.vp != nil && a.bili.player.detailLoaded && opened.len() > 0
	})
	if hits.Load() != 0 {
		t.Fatalf("default-off issued %d requests, want 0", hits.Load())
	}

	// Clicking enable from the player menu with no server opens the settings disclosure.
	tt.SetSize(1440, 900)
	bp := a.bili.player
	bp.paused = true // keep player bar pinned so 空降 is visible
	tt.Frame()
	if err := tt.Click("空降"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("空降助手：关（点击开启）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.biliBSBOn {
		t.Fatalf("expected biliBSBOn to stay false when enabling without server URL")
	}
	if !a.settingsOpen || a.settingsPage != settingsChannels || !a.settingsBiliBSBOpen {
		t.Fatalf("settings = (open=%v, page=%v, bsbOpen=%v), want (true, settingsChannels, true)", a.settingsOpen, a.settingsPage, a.settingsBiliBSBOpen)
	}
	a.settingsOpen = false

	// Enabling with empty server URL still issues zero requests and reports unconfigured in menu & test.
	a.biliSetBSBEnabled(true)
	tt.Frame()
	if err := tt.Click("空降"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("未配置空降服务器地址") {
		t.Fatalf("expected 未配置空降服务器地址 in bottom menu when enabled without URL")
	}
	bp.bsbMenuOpen = false
	bp.paused = false
	a.testBiliBSBServer()
	if a.biliBSBTestBusy || a.biliBSBTestMsg != bili.ErrSponsorServerUnconfigured.Error() {
		t.Fatalf("empty server test = (busy=%v, msg=%q), want (false, %q)", a.biliBSBTestBusy, a.biliBSBTestMsg, bili.ErrSponsorServerUnconfigured.Error())
	}
	if hits.Load() != 0 {
		t.Fatalf("empty server issued %d requests, want 0", hits.Load())
	}

	// Applying server URL loads segments; clearing it mid-mute restores audio and resets segments.
	if err := a.applyBiliBSBServer(srv.URL); err != nil {
		t.Fatalf("applyBiliBSBServer: %v", err)
	}
	waitUntil(t, a, tt, "segments loaded", func() bool { return bp.bsb.loaded && len(bp.bsb.raw) == 1 })
	fp := opened.at(opened.len() - 1)
	fp.setPos(12 * time.Second)
	tt.Frame()
	fp.mu.Lock()
	mutedBefore := fp.muted
	fp.mu.Unlock()
	if !mutedBefore {
		t.Fatalf("expected jumpscare mute active after configuring server")
	}
	if err := a.applyBiliBSBServer(""); err != nil {
		t.Fatalf("clear server: %v", err)
	}
	fp.mu.Lock()
	mutedAfter := fp.muted
	fp.mu.Unlock()
	if mutedAfter || len(bp.bsb.raw) != 0 {
		t.Fatalf("after clear server: muted=%v raw=%d, want false, 0", mutedAfter, len(bp.bsb.raw))
	}
}

func openBiliSponsorVideo(t *testing.T, a *app, tt *ui.Tester, opened *biliOpenedPlayers, title string) (*biliPlayer, *fakeHGVideoPlayer) {
	t.Helper()
	a.switchMode(modeBili)
	waitUntil(t, a, tt, "feed ready", func() bool { return tt.HasText(title) })
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "player and sponsor segments ready", func() bool {
		bp := a.bili.player
		return bp != nil && bp.pl.vp != nil && bp.detailLoaded && bp.bsb.loaded && opened.len() > 0
	})
	return a.bili.player, opened.at(opened.len() - 1)
}

func TestBiliSponsorAutoSkipAndUndo(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000001"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{{
				"UUID":       "seg-sponsor-1",
				"cid":        "1001",
				"category":   "sponsor",
				"actionType": "skip",
				"segment":    []float64{20, 35},
				"votes":      12,
			}},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 10, BVID: bvid, CID: 1001, Title: "恰饭跳过测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 10, BVID: id, CID: 1001, Title: "恰饭跳过测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 1001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	bp, fp := openBiliSponsorVideo(t, a, tt, opened, "恰饭跳过测试")

	// Entering [20s, 35s] auto-skips to 35s and shows undo card.
	fp.setPos(21 * time.Second)
	tt.Frame()
	if got := fp.Position(); got != 35*time.Second {
		t.Fatalf("after auto-skip pos = %v, want 35s", got)
	}
	// Clear seeking gate as the media engine settles, then verify undo UI.
	tt.Frame()
	if !tt.HasText("已跳过 赞助广告") || !tt.HasText("撤销") {
		t.Fatalf("expected undo overlay after auto-skip")
	}

	// Clicking 撤销 jumps back to 21s and suppresses re-skipping inside [20s, 35s].
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fp.Position(); got != 21*time.Second {
		t.Fatalf("after undo pos = %v, want 21s", got)
	}
	for _, pos := range []time.Duration{22 * time.Second, 28 * time.Second, 34 * time.Second} {
		fp.setPos(pos)
		tt.Frame()
		if got := fp.Position(); got != pos {
			t.Fatalf("suppressed segment re-skipped at %v -> %v", pos, got)
		}
	}
	if bp.bsb.undo != nil {
		t.Fatalf("expected undo card cleared after clicking 撤销")
	}
}

func TestBiliSponsorAdjacentAutoSkipMergesIntoOneSeek(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000002"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-a", "cid": "2001", "category": "sponsor", "actionType": "skip", "segment": []float64{10, 20}},
				{"UUID": "seg-b", "cid": "2001", "category": "sponsor", "actionType": "skip", "segment": []float64{20.3, 30}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 11, BVID: bvid, CID: 2001, Title: "相邻合并测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 11, BVID: id, CID: 2001, Title: "相邻合并测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 2001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	_, fp := openBiliSponsorVideo(t, a, tt, opened, "相邻合并测试")

	fp.setPos(11 * time.Second)
	tt.Frame()

	fp.mu.Lock()
	seeks := append([]time.Duration(nil), fp.seeks...)
	fp.mu.Unlock()
	if len(seeks) != 1 || seeks[0] != 30*time.Second {
		t.Fatalf("merged seeks = %v, want single seek to 30s", seeks)
	}
}

func TestBiliSponsorJumpscareAutoMutePreservesGlobalMuted(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000003"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-jump-1", "cid": "3001", "category": "jumpscare", "actionType": "mute", "segment": []float64{15, 20}},
				{"UUID": "seg-jump-2", "cid": "3001", "category": "jumpscare", "actionType": "mute", "segment": []float64{40, 45}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 12, BVID: bvid, CID: 3001, Title: "高能静音测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 12, BVID: id, CID: 3001, Title: "高能静音测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 3001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	_, fp := openBiliSponsorVideo(t, a, tt, opened, "高能静音测试")

	playerMuted := func() bool {
		fp.mu.Lock()
		defer fp.mu.Unlock()
		return fp.muted
	}

	// Entering jumpscare mutes playback without changing global a.muted.
	fp.setPos(16 * time.Second)
	tt.Frame()
	if !playerMuted() {
		t.Fatalf("expected player muted inside jumpscare segment")
	}
	if a.muted {
		t.Fatalf("global a.muted was mutated by temporary SponsorBlock mute")
	}
	if !tt.HasText("已静音 高能惊吓") {
		t.Fatalf("expected muted overlay for jumpscare segment")
	}

	// Leaving restores unmuted playback.
	fp.setPos(21 * time.Second)
	tt.Frame()
	if playerMuted() {
		t.Fatalf("expected player unmuted after leaving jumpscare segment")
	}

	// Entering second jumpscare and clicking 取消静音 unmutes for the rest of that segment.
	fp.setPos(41 * time.Second)
	tt.Frame()
	if !playerMuted() {
		t.Fatalf("expected player muted inside second jumpscare segment")
	}
	if err := tt.Click("取消静音"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if playerMuted() {
		t.Fatalf("expected player unmuted after clicking 取消静音")
	}
	fp.setPos(43 * time.Second)
	tt.Frame()
	if playerMuted() {
		t.Fatalf("cancelled jumpscare mute re-engaged inside same segment")
	}

	// If global mute is active when leaving a muted segment, player must stay muted.
	a.bili.player.bsb.suppressed = nil
	fp.setPos(16 * time.Second)
	tt.Frame()
	a.setVolume(1, true)
	fp.setPos(21 * time.Second)
	tt.Frame()
	if !playerMuted() {
		t.Fatalf("expected global mute to stay active after leaving SponsorBlock mute segment")
	}
}

func TestBiliSponsorManualSkipPOIAndFullBadge(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000004"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-full", "cid": "4001", "category": "sponsor", "actionType": "full", "segment": []float64{0, 180}},
				{"UUID": "seg-self", "cid": "4001", "category": "selfpromo", "actionType": "skip", "segment": []float64{40, 55}},
				{"UUID": "seg-poi", "cid": "4001", "category": "poi_highlight", "actionType": "poi", "segment": []float64{90, 90}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 13, BVID: bvid, CID: 4001, Title: "手动空降测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 13, BVID: id, CID: 4001, Title: "手动空降测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 4001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	bp, fp := openBiliSponsorVideo(t, a, tt, opened, "手动空降测试")

	// Classic header shows full-video sponsor badge.
	if !tt.HasText("含恰饭") {
		t.Fatalf("expected full-video 含恰饭 badge in watch header")
	}

	// Immersive mode shows full-video badge inside the 详情 drawer tab.
	a.biliWatchLayout = "immersive"
	bp.drawerOpen = true
	bp.drawerTab = biliDrawerTabDetail
	tt.Frame()
	if !tt.HasText("含恰饭") {
		t.Fatalf("expected full-video 含恰饭 badge in immersive 详情 tab")
	}
	a.biliWatchLayout = ""
	tt.Frame()

	// Inside manual selfpromo [40s, 55s]: does not auto-skip, shows manual skip button.
	fp.setPos(42 * time.Second)
	tt.Frame()
	if got := fp.Position(); got != 42*time.Second {
		t.Fatalf("manual selfpromo auto-skipped to %v", got)
	}
	if !tt.HasText("跳过 自我推广") {
		t.Fatalf("expected manual skip prompt 跳过 自我推广")
	}
	if err := tt.Click("跳过 自我推广"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fp.Position(); got != 55*time.Second {
		t.Fatalf("after clicking manual skip pos = %v, want 55s", got)
	}

	// Dismiss undo card so POI highlight prompt becomes visible, then click POI jump.
	a.bili.player.bsb.undo = nil
	fp.setPos(56 * time.Second)
	tt.Frame()
	if !tt.HasText("空降 精彩时刻 01:30") {
		t.Fatalf("expected POI prompt 空降 精彩时刻 01:30")
	}
	if err := tt.Click("空降 精彩时刻 01:30"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fp.Position(); got != 90*time.Second {
		t.Fatalf("after clicking POI jump pos = %v, want 90s", got)
	}
}

func TestBiliSponsorMultiPartReusesHashBucketCache(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000005"
	prefix := bili.SponsorHashPrefix(bvid)
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-p1", "cid": "5001", "category": "sponsor", "actionType": "skip", "segment": []float64{10, 20}},
				{"UUID": "seg-p2", "cid": "5002", "category": "sponsor", "actionType": "skip", "segment": []float64{50, 65}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 14, BVID: bvid, CID: 5001, Title: "多分P缓存测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 14, BVID: id, CID: 5001, Title: "多分P缓存测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{
				Video: v,
				Pages: []bili.Page{
					{CID: 5001, Index: 1, Part: "上", Duration: 3 * time.Minute},
					{CID: 5002, Index: 2, Part: "下", Duration: 3 * time.Minute},
				},
			}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	bp, _ := openBiliSponsorVideo(t, a, tt, opened, "多分P缓存测试")
	if len(bp.bsb.raw) != 1 || bp.bsb.raw[0].UUID != "seg-p1" {
		t.Fatalf("P1 segments = %+v, want only seg-p1", bp.bsb.raw)
	}

	// Switch to P2: loads P2's CID segment from the already-cached hash bucket.
	a.biliPlayPart(1)
	waitUntil(t, a, tt, "P2 ready with sponsor segment", func() bool {
		return bp.partIdx == 1 && bp.pl.vp != nil && bp.bsb.loaded && bp.bsb.cid == 5002 && opened.len() >= 2
	})
	if len(bp.bsb.raw) != 1 || bp.bsb.raw[0].UUID != "seg-p2" {
		t.Fatalf("P2 segments = %+v, want only seg-p2", bp.bsb.raw)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("BSB server hits across P1->P2 = %d, want 1 (cache reuse)", got)
	}

	fp2 := opened.at(opened.len() - 1)
	fp2.setPos(51 * time.Second)
	tt.Frame()
	if got := fp2.Position(); got != 65*time.Second {
		t.Fatalf("P2 auto-skip pos = %v, want 65s", got)
	}
}

func TestBiliSponsorUserSeekIntoSegmentSuppressesReskip(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000006"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-seek-in", "cid": "6001", "category": "sponsor", "actionType": "skip", "segment": []float64{20, 35}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 15, BVID: bvid, CID: 6001, Title: "拖进片段测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 15, BVID: id, CID: 6001, Title: "拖进片段测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 6001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	bp, fp := openBiliSponsorVideo(t, a, tt, opened, "拖进片段测试")

	// User seeks directly inside [20s, 35s]; playback should stay inside without bouncing to 35s.
	a.biliSeek(bp, 25*time.Second)
	tt.Frame() // clears seeking
	fp.setPos(26 * time.Second)
	tt.Frame()
	if got := fp.Position(); got != 26*time.Second {
		t.Fatalf("user seek into sponsor segment bounced to %v, want 26s", got)
	}
}

func TestBiliSponsorSettingsPersistenceCustomServerAndDisable(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000007"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ready":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
		case "/api/skipSegments/" + prefix:
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"videoID": bvid,
				"segments": []map[string]any{
					{"UUID": "seg-jump", "cid": "7001", "category": "jumpscare", "actionType": "mute", "segment": []float64{10, 20}},
				},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 16, BVID: bvid, CID: 7001, Title: "设置与关闭测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 16, BVID: id, CID: 7001, Title: "设置与关闭测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 7001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "settings.json")

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	a.settingsFile = cfgPath
	_, fp := openBiliSponsorVideo(t, a, tt, opened, "设置与关闭测试")

	// Opening via deep-link lands on settingsChannels with the SponsorBlock disclosure expanded.
	a.openBiliSponsorSettings()
	tt.Frame()
	if a.settingsPage != settingsChannels || !a.settingsBiliBSBOpen {
		t.Fatalf("openBiliSponsorSettings = (page=%v, open=%v), want (settingsChannels, true)", a.settingsPage, a.settingsBiliBSBOpen)
	}
	if !tt.HasText("哔哩哔哩空降助手") || !tt.HasText("启用空降助手") {
		t.Fatalf("expected SponsorBlock disclosure rows inside settingsChannels")
	}
	a.settingsOpen = false
	tt.Frame()

	// Disable mid-mute -> immediately restores audio.
	fp.setPos(12 * time.Second)
	tt.Frame()
	fp.mu.Lock()
	mutedBefore := fp.muted
	fp.mu.Unlock()
	if !mutedBefore {
		t.Fatalf("expected muted before disabling BSB")
	}
	a.biliSetBSBEnabled(false)
	fp.mu.Lock()
	mutedAfter := fp.muted
	fp.mu.Unlock()
	if mutedAfter {
		t.Fatalf("expected audio restored immediately after disabling BSB")
	}

	// Re-enable, validate server URL, check health, and verify settings round-trip.
	a.biliBSBOn = true
	if err := a.applyBiliBSBServer("ftp://bad.example"); err == nil {
		t.Fatalf("expected ftp:// server URL to be rejected")
	}
	a.biliBSBServerDraft = srv.URL + "/"
	a.testBiliBSBServer()
	waitUntil(t, a, tt, "health test finished", func() bool { return !a.biliBSBTestBusy && strings.Contains(a.biliBSBTestMsg, "连接正常") })

	a.setBiliBSBBehavior("intro", bili.SponsorBehaviorAuto)
	if err := a.flushSettings(); err != nil {
		t.Fatalf("flushSettings: %v", err)
	}

	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	reloaded.loadSettings(cfgPath)
	if !reloaded.biliBSBOn {
		t.Fatalf("reloaded biliBSBOn = false, want true")
	}
	if reloaded.biliBSBServer != srv.URL {
		t.Fatalf("reloaded biliBSBServer = %q, want %q", reloaded.biliBSBServer, srv.URL)
	}
	if got := reloaded.biliBSBConfig().behavior("intro"); got != bili.SponsorBehaviorAuto {
		t.Fatalf("reloaded intro behavior = %q, want auto", got)
	}
	if got := reloaded.biliBSBConfig().behavior("sponsor"); got != bili.SponsorBehaviorAuto {
		t.Fatalf("reloaded default sponsor behavior = %q, want auto", got)
	}
}

func TestBiliSponsorAutoSkipsInPipAndHidesStageOverlay(t *testing.T) {
	t.Parallel()
	const bvid = "BV1bsb000008"
	prefix := bili.SponsorHashPrefix(bvid)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/skipSegments/"+prefix {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"videoID": bvid,
			"segments": []map[string]any{
				{"UUID": "seg-pip", "cid": "8001", "category": "sponsor", "actionType": "skip", "segment": []float64{15, 30}},
			},
		}})
	}))
	defer srv.Close()

	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 17, BVID: bvid, CID: 8001, Title: "小窗空降测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, id string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 17, BVID: id, CID: 8001, Title: "小窗空降测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 8001, Index: 1, Part: "P1", Duration: 3 * time.Minute}}}, nil
		},
	}

	a, tt, opened := newBiliSponsorTestApp(t, svc, srv)
	bp, fp := openBiliSponsorVideo(t, a, tt, opened, "小窗空降测试")
	a.pipOn = true
	fp.setPos(16 * time.Second)
	a.biliTick(bp, fp.Position(), bp.duration())
	if got := fp.Position(); got != 30*time.Second {
		t.Fatalf("in-pip auto-skip pos = %v, want 30s", got)
	}
	tt.Frame()
	if tt.HasText("已跳过 赞助广告") {
		t.Fatalf("expected main-stage SponsorBlock overlay hidden while 小窗 is active")
	}
}
