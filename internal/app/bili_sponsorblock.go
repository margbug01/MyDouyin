package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

const (
	biliBSBRequestTimeout = 12 * time.Second
	biliBSBTestTimeout    = 8 * time.Second
	biliBSBUndoTTL        = 5 * time.Second
	biliBSBMergeGap       = 500 * time.Millisecond
	biliBSBSkipTailGuard  = 300 * time.Millisecond
	biliBSBMinSkipAdvance = 150 * time.Millisecond
	biliBSBPOIGuard       = 2 * time.Second
	biliBSBEndClampGuard  = 400 * time.Millisecond
	biliBSBEndClampTarget = 350 * time.Millisecond
	biliBSBMaxWake        = 500 * time.Millisecond
	biliBSBMinWake        = 30 * time.Millisecond
)

type biliSponsorConfig struct {
	enabled   bool
	behaviors map[string]bili.SponsorBehavior
}

func (cfg biliSponsorConfig) behavior(category string) bili.SponsorBehavior {
	if cfg.behaviors != nil {
		if b, ok := cfg.behaviors[category]; ok {
			return bili.NormalizeSponsorBehavior(category, b)
		}
	}
	return bili.NormalizeSponsorBehavior(category, "")
}

type biliSponsorUndo struct {
	from      time.Duration
	to        time.Duration
	category  string
	uuids     []string
	expiresAt time.Time
}

type biliSponsorStepResult struct {
	shouldSeek  bool
	seekTo      time.Duration
	muteChanged bool
}

// biliSponsorState owns per-playback SponsorBlock-compatible segments and the
// skip/mute/prompt state machine for one biliPlayer instance.
type biliSponsorState struct {
	loaded     bool
	loading    bool
	gen        int
	bvid       string
	cid        int64
	singlePart bool
	loadErr    string

	raw []bili.SponsorSegment

	suppressed    map[string]bool
	dismissed     map[string]bool
	mutedUUID     string
	mutedCategory string
	undo          *biliSponsorUndo
	activeManual  *bili.SponsorSegment
	activePOI     *bili.SponsorSegment
}

func (s *biliSponsorState) reset() {
	gen := s.gen + 1
	*s = biliSponsorState{gen: gen}
}

func (s *biliSponsorState) isMuted() bool {
	return s != nil && s.mutedUUID != ""
}

func (s *biliSponsorState) suppress(uuid string) {
	if uuid == "" {
		return
	}
	if s.suppressed == nil {
		s.suppressed = map[string]bool{}
	}
	s.suppressed[uuid] = true
}

func (s *biliSponsorState) dismiss(uuid string) {
	if uuid == "" {
		return
	}
	if s.dismissed == nil {
		s.dismissed = map[string]bool{}
	}
	s.dismissed[uuid] = true
}

// onUserSeek suppresses any skip/mute segment the user intentionally sought into
// so playback does not immediately bounce them back out.
func (s *biliSponsorState) onUserSeek(target time.Duration) {
	s.undo = nil
	for _, seg := range s.raw {
		if seg.Action != bili.SponsorActionSkip && seg.Action != bili.SponsorActionMute {
			continue
		}
		if target >= seg.Start && target < seg.End {
			s.suppress(seg.UUID)
		}
	}
}

func (s *biliSponsorState) step(at, dur time.Duration, now time.Time, cfg biliSponsorConfig) biliSponsorStepResult {
	var res biliSponsorStepResult
	if s.undo != nil && !now.Before(s.undo.expiresAt) {
		s.undo = nil
	}
	if !cfg.enabled || len(s.raw) == 0 {
		s.activeManual = nil
		s.activePOI = nil
		if s.mutedUUID != "" {
			s.mutedUUID = ""
			s.mutedCategory = ""
			res.muteChanged = true
		}
		return res
	}

	// 1. Auto-skip: merge adjacent/overlapping auto-skip segments into one seek.
	for i, seg := range s.raw {
		if seg.Action != bili.SponsorActionSkip || cfg.behavior(seg.Category) != bili.SponsorBehaviorAuto {
			continue
		}
		if s.suppressed[seg.UUID] {
			continue
		}
		if at < seg.Start || at >= seg.End-biliBSBSkipTailGuard {
			continue
		}
		mergedEnd := seg.End
		uuids := []string{seg.UUID}
		for j := i + 1; j < len(s.raw); j++ {
			next := s.raw[j]
			if next.Action != bili.SponsorActionSkip || cfg.behavior(next.Category) != bili.SponsorBehaviorAuto {
				continue
			}
			if s.suppressed[next.UUID] {
				continue
			}
			if next.Start > mergedEnd+biliBSBMergeGap {
				break
			}
			if next.End > mergedEnd {
				mergedEnd = next.End
			}
			uuids = append(uuids, next.UUID)
		}
		target := clampSponsorSkipTarget(mergedEnd, dur)
		if target <= at+biliBSBMinSkipAdvance {
			for _, id := range uuids {
				s.suppress(id)
			}
			continue
		}
		for _, id := range uuids {
			s.suppress(id)
		}
		s.undo = &biliSponsorUndo{
			from:      at,
			to:        target,
			category:  seg.Category,
			uuids:     uuids,
			expiresAt: now.Add(biliBSBUndoTTL),
		}
		s.activeManual = nil
		if s.mutedUUID != "" {
			s.mutedUUID = ""
			s.mutedCategory = ""
			res.muteChanged = true
		}
		res.shouldSeek = true
		res.seekTo = target
		return res
	}

	// 2. Mute segments: auto-mute (e.g. jumpscare) plus preserving any active
	// manually-triggered mute until playback leaves that segment.
	var wantMute *bili.SponsorSegment
	for i := range s.raw {
		seg := &s.raw[i]
		if seg.Action != bili.SponsorActionMute {
			continue
		}
		if at < seg.Start || at >= seg.End {
			continue
		}
		if s.suppressed[seg.UUID] {
			continue
		}
		b := cfg.behavior(seg.Category)
		if b == bili.SponsorBehaviorAuto || (b == bili.SponsorBehaviorManual && s.mutedUUID == seg.UUID) {
			wantMute = seg
			break
		}
	}
	if wantMute != nil {
		if s.mutedUUID != wantMute.UUID {
			s.mutedUUID = wantMute.UUID
			s.mutedCategory = wantMute.Category
			res.muteChanged = true
		}
	} else if s.mutedUUID != "" {
		s.mutedUUID = ""
		s.mutedCategory = ""
		res.muteChanged = true
	}

	// 3. Manual skip/mute prompt while inside an active manual segment.
	s.activeManual = nil
	for i := range s.raw {
		seg := s.raw[i]
		if seg.Action != bili.SponsorActionSkip && seg.Action != bili.SponsorActionMute {
			continue
		}
		if cfg.behavior(seg.Category) != bili.SponsorBehaviorManual {
			continue
		}
		if s.suppressed[seg.UUID] || s.dismissed[seg.UUID] || s.mutedUUID == seg.UUID {
			continue
		}
		endGuard := time.Duration(0)
		if seg.Action == bili.SponsorActionSkip {
			endGuard = biliBSBSkipTailGuard
		}
		if at >= seg.Start && at < seg.End-endGuard {
			cp := seg
			s.activeManual = &cp
			break
		}
	}

	// 4. POI highlight jump prompt ahead of the highlight timestamp.
	s.activePOI = nil
	for i := range s.raw {
		seg := s.raw[i]
		if seg.Action != bili.SponsorActionPOI || cfg.behavior(seg.Category) != bili.SponsorBehaviorManual {
			continue
		}
		if s.dismissed[seg.UUID] {
			continue
		}
		if at < seg.Start-biliBSBPOIGuard {
			cp := seg
			s.activePOI = &cp
			break
		}
	}

	return res
}

func clampSponsorSkipTarget(target, dur time.Duration) time.Duration {
	if target < 0 {
		target = 0
	}
	if dur > 2*time.Second && target >= dur-biliBSBEndClampGuard {
		return dur - biliBSBEndClampTarget
	}
	if dur > time.Second && target >= dur {
		return dur - biliBSBEndClampTarget
	}
	return target
}

// nextWake returns a short delay (< 500ms) when an upcoming segment boundary or
// undo expiry requires waking earlier than the stage's default 500ms tick.
func (s *biliSponsorState) nextWake(at time.Duration, speed float64, now time.Time, cfg biliSponsorConfig) time.Duration {
	if speed <= 0 {
		speed = 1
	}
	best := biliBSBMaxWake
	consider := func(wait time.Duration) {
		if wait <= 0 {
			return
		}
		if wait < biliBSBMinWake {
			wait = biliBSBMinWake
		}
		if wait < best {
			best = wait
		}
	}
	if s.undo != nil {
		consider(s.undo.expiresAt.Sub(now))
	}
	if cfg.enabled {
		for _, seg := range s.raw {
			b := cfg.behavior(seg.Category)
			if b != bili.SponsorBehaviorAuto && b != bili.SponsorBehaviorManual {
				continue
			}
			if seg.Action != bili.SponsorActionSkip && seg.Action != bili.SponsorActionMute {
				continue
			}
			if s.suppressed[seg.UUID] {
				continue
			}
			if seg.Start > at {
				consider(time.Duration(float64(seg.Start-at) / speed))
			} else if seg.Action == bili.SponsorActionMute && seg.End > at {
				consider(time.Duration(float64(seg.End-at) / speed))
			}
		}
	}
	if best >= biliBSBMaxWake {
		return 0
	}
	return best
}

func (s *biliSponsorState) visibleSegments(cfg biliSponsorConfig) []bili.SponsorSegment {
	if !cfg.enabled || len(s.raw) == 0 {
		return nil
	}
	var out []bili.SponsorSegment
	for _, seg := range s.raw {
		if seg.Action == bili.SponsorActionFull {
			continue
		}
		if cfg.behavior(seg.Category) == bili.SponsorBehaviorOff {
			continue
		}
		out = append(out, seg)
	}
	return out
}

func (s *biliSponsorState) fullBadges(cfg biliSponsorConfig) []bili.SponsorCategoryMeta {
	if !cfg.enabled || len(s.raw) == 0 {
		return nil
	}
	var out []bili.SponsorCategoryMeta
	seen := map[string]bool{}
	for _, seg := range s.raw {
		if seg.Action != bili.SponsorActionFull || seen[seg.Category] {
			continue
		}
		if cfg.behavior(seg.Category) == bili.SponsorBehaviorOff {
			continue
		}
		meta, ok := bili.LookupSponsorCategory(seg.Category)
		if !ok {
			meta = bili.SponsorCategoryMeta{ID: seg.Category, Label: seg.Category, ColorHex: "#00d400"}
		}
		seen[seg.Category] = true
		out = append(out, meta)
	}
	return out
}

func (s *biliSponsorState) hoverLabel(hoverAt, dur time.Duration, cfg biliSponsorConfig) string {
	if !cfg.enabled || len(s.raw) == 0 {
		return ""
	}
	poiTol := time.Second
	if dur > 0 {
		if d := dur / 100; d > poiTol {
			poiTol = d
		}
	}
	for _, seg := range s.raw {
		if seg.Action == bili.SponsorActionFull || cfg.behavior(seg.Category) == bili.SponsorBehaviorOff {
			continue
		}
		if seg.Action == bili.SponsorActionPOI {
			diff := hoverAt - seg.Start
			if diff < 0 {
				diff = -diff
			}
			if diff <= poiTol {
				return sponsorCategoryLabel(seg.Category)
			}
			continue
		}
		if hoverAt >= seg.Start && hoverAt <= seg.End {
			return sponsorCategoryLabel(seg.Category)
		}
	}
	return ""
}

func sponsorCategoryLabel(catID string) string {
	if meta, ok := bili.LookupSponsorCategory(catID); ok {
		return meta.Label
	}
	return catID
}

func sponsorFullBadgeText(meta bili.SponsorCategoryMeta) string {
	switch meta.ID {
	case "sponsor":
		return "含恰饭"
	case "selfpromo":
		return "含自我推广"
	case "exclusive_access":
		return "独家抢先"
	default:
		return meta.Label
	}
}

func biliSponsorColor(catID string) ui.Color {
	if meta, ok := bili.LookupSponsorCategory(catID); ok && meta.ColorHex != "" {
		return ui.Hex(meta.ColorHex)
	}
	return ui.Hex("#00d400")
}

func sponsorBehaviorLabel(cat bili.SponsorCategoryMeta, b bili.SponsorBehavior) string {
	switch b {
	case bili.SponsorBehaviorAuto:
		if cat.MuteOnly {
			return "自动静音"
		}
		return "自动跳过"
	case bili.SponsorBehaviorManual:
		if cat.POIOnly {
			return "手动空降"
		}
		return "手动提示"
	case bili.SponsorBehaviorMark:
		switch {
		case cat.FullOnly:
			return "显示标签"
		case cat.POIOnly:
			return "仅标点"
		default:
			return "仅标色"
		}
	default:
		return "关闭"
	}
}

func (a *app) biliBSBActive() bool {
	return a.biliBSBOn && a.biliBSBServer != ""
}

func (a *app) biliBSBConfig() biliSponsorConfig {
	return biliSponsorConfig{
		enabled:   a.biliBSBActive(),
		behaviors: a.biliBSBCats,
	}
}

func (a *app) setBiliBSBBehavior(catID string, b bili.SponsorBehavior) {
	meta, ok := bili.LookupSponsorCategory(catID)
	if !ok {
		return
	}
	norm := bili.NormalizeSponsorBehavior(catID, b)
	if norm == meta.DefaultBehavior {
		delete(a.biliBSBCats, catID)
		if len(a.biliBSBCats) == 0 {
			a.biliBSBCats = nil
		}
		return
	}
	if a.biliBSBCats == nil {
		a.biliBSBCats = map[string]bili.SponsorBehavior{}
	}
	a.biliBSBCats[catID] = norm
}

func (a *app) serializedBiliBSBCategories() map[string]string {
	if len(a.biliBSBCats) == 0 {
		return nil
	}
	out := make(map[string]string, len(a.biliBSBCats))
	for id, b := range a.biliBSBCats {
		meta, ok := bili.LookupSponsorCategory(id)
		if !ok {
			continue
		}
		norm := bili.NormalizeSponsorBehavior(id, b)
		if norm != meta.DefaultBehavior {
			out[id] = string(norm)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (a *app) loadBiliBSBCategories(raw map[string]string) {
	a.biliBSBCats = nil
	for id, val := range raw {
		a.setBiliBSBBehavior(id, bili.SponsorBehavior(val))
	}
}

func (a *app) ensureBiliBSB() *bili.SponsorBlockClient {
	b := a.ensureBili()
	if b == nil {
		return nil
	}
	if b.bsb != nil {
		return b.bsb
	}
	cfg := bili.SponsorBlockConfig{
		ServerURL: a.biliBSBServer,
		ProxyURL:  strings.TrimSpace(a.proxyURL),
	}
	if a.newBiliSponsorBlock != nil {
		b.bsb = a.newBiliSponsorBlock(cfg)
	} else {
		b.bsb = bili.NewSponsorBlockClient(cfg)
	}
	return b.bsb
}

func (a *app) applyBiliBSBServer(raw string) error {
	norm, err := bili.ValidateSponsorServerURL(raw)
	if err != nil {
		return err
	}
	changed := a.biliBSBServer != norm
	a.biliBSBServer = norm
	a.biliBSBServerDraft = norm
	if changed {
		a.biliBSBTestMsg = ""
	}
	if a.bili != nil && a.bili.bsb != nil {
		if err := a.bili.bsb.SetServerURL(norm); err != nil {
			return err
		}
	}
	if changed && a.bili != nil && a.bili.player != nil {
		bp := a.bili.player
		if a.biliBSBActive() {
			bp.bsb.loaded = false
			bp.bsb.loading = false
			a.biliLoadSponsorSegments(bp, bp.video.BVID, bp.currentCID())
		} else {
			wasMuted := bp.bsb.isMuted()
			bp.bsb.reset()
			if wasMuted {
				bp.applyVolume(a.sound(modeBili))
			}
		}
	}
	return nil
}

func (a *app) submitBiliBSBServer() {
	if err := a.applyBiliBSBServer(a.biliBSBServerDraft); err != nil {
		a.toast = err.Error()
	} else if a.biliBSBServer == "" {
		a.toast = "空降服务器地址已清空"
	} else {
		a.toast = "空降服务器已应用：" + a.biliBSBServer
	}
}

func (a *app) testBiliBSBServer() {
	if err := a.applyBiliBSBServer(a.biliBSBServerDraft); err != nil {
		a.biliBSBTestMsg = err.Error()
		a.toast = err.Error()
		return
	}
	if a.biliBSBServer == "" {
		a.biliBSBTestMsg = bili.ErrSponsorServerUnconfigured.Error()
		a.toast = a.biliBSBTestMsg
		return
	}
	client := a.ensureBiliBSB()
	if client == nil {
		return
	}
	a.biliBSBTestBusy = true
	a.biliBSBTestGen++
	a.biliBSBTestMsg = "正在测试连接…"
	gen := a.biliBSBTestGen
	go func() {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), biliBSBTestTimeout)
		server, err := client.CheckHealth(ctx)
		cancel()
		elapsed := time.Since(start).Round(time.Millisecond)
		a.post(func() {
			if a.biliBSBTestGen != gen {
				return
			}
			a.biliBSBTestBusy = false
			if err != nil {
				a.biliBSBTestMsg = "连接失败：" + err.Error()
				a.toast = "空降服务器连接失败"
				return
			}
			a.biliBSBTestMsg = fmt.Sprintf("连接正常：%s（%s）", server, elapsed)
			a.toast = a.biliBSBTestMsg
		})
	}()
}

func (a *app) biliSetBSBEnabled(on bool) {
	a.biliBSBOn = on
	if a.bili == nil || a.bili.player == nil {
		return
	}
	bp := a.bili.player
	if !a.biliBSBActive() {
		wasMuted := bp.bsb.isMuted()
		bp.bsb.mutedUUID = ""
		bp.bsb.mutedCategory = ""
		bp.bsb.undo = nil
		bp.bsb.activeManual = nil
		bp.bsb.activePOI = nil
		if wasMuted {
			bp.applyVolume(a.sound(modeBili))
		}
		return
	}
	a.biliLoadSponsorSegments(bp, bp.video.BVID, bp.currentCID())
}

func (a *app) biliLoadSponsorSegments(bp *biliPlayer, bvid string, cid int64) {
	if !a.biliBSBActive() || bp == nil || cid <= 0 {
		return
	}
	canonical := bili.ExtractBVID(bvid)
	if canonical == "" {
		return
	}
	b := a.bili
	if b == nil {
		return
	}
	singlePart := bp.pgc == nil && (!bp.detailLoaded || len(bp.detail.Pages) <= 1)
	if bp.bsb.bvid == canonical && bp.bsb.cid == cid && bp.bsb.singlePart == singlePart && (bp.bsb.loading || bp.bsb.loaded) {
		return
	}
	wasMuted := bp.bsb.isMuted()
	bp.bsb.reset()
	if wasMuted {
		bp.applyVolume(a.sound(modeBili))
	}
	bp.bsb.bvid = canonical
	bp.bsb.cid = cid
	bp.bsb.singlePart = singlePart
	bp.bsb.loading = true
	gen := bp.bsb.gen
	client := a.ensureBiliBSB()
	if client == nil {
		bp.bsb.loading = false
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), biliBSBRequestTimeout)
		segs, err := client.FetchSegments(ctx, canonical, cid, singlePart)
		cancel()
		a.post(func() {
			if a.bili != b || b.player != bp || bp.bsb.gen != gen {
				return
			}
			bp.bsb.loading = false
			bp.bsb.loaded = true
			if err != nil {
				bp.bsb.loadErr = err.Error()
				return
			}
			bp.bsb.loadErr = ""
			bp.bsb.raw = segs
		})
	}()
}

// biliJumpNoUserSeek performs a programmatic SponsorBlock jump without firing
// onUserSeek (which would clear undo state or alter suppression).
func (a *app) biliJumpNoUserSeek(bp *biliPlayer, target time.Duration) {
	if bp == nil || bp.pl.vp == nil {
		return
	}
	dur := bp.duration()
	target = clampSponsorSkipTarget(target, dur)
	bp.jump(target)
	bp.dm = dmField{}
}

func (a *app) biliTickSponsor(bp *biliPlayer, at, dur time.Duration) bool {
	if bp == nil {
		return false
	}
	res := bp.bsb.step(at, dur, time.Now(), a.biliBSBConfig())
	if res.muteChanged {
		bp.applyVolume(a.sound(modeBili))
	}
	if res.shouldSeek {
		a.biliJumpNoUserSeek(bp, res.seekTo)
		return true
	}
	return false
}

func (a *app) biliUndoSponsorSkip(bp *biliPlayer) {
	if bp == nil || bp.bsb.undo == nil {
		return
	}
	target := bp.bsb.undo.from
	bp.bsb.undo = nil
	a.biliJumpNoUserSeek(bp, target)
}

func (a *app) biliUnmuteSponsor(bp *biliPlayer) {
	if bp == nil || bp.bsb.mutedUUID == "" {
		return
	}
	bp.bsb.suppress(bp.bsb.mutedUUID)
	bp.bsb.mutedUUID = ""
	bp.bsb.mutedCategory = ""
	bp.applyVolume(a.sound(modeBili))
}

func (a *app) biliManualSponsorAction(bp *biliPlayer, seg bili.SponsorSegment) {
	if bp == nil {
		return
	}
	switch seg.Action {
	case bili.SponsorActionSkip:
		from := bp.currentPos()
		target := clampSponsorSkipTarget(seg.End, bp.duration())
		bp.bsb.suppress(seg.UUID)
		bp.bsb.activeManual = nil
		bp.bsb.undo = &biliSponsorUndo{
			from:      from,
			to:        target,
			category:  seg.Category,
			uuids:     []string{seg.UUID},
			expiresAt: time.Now().Add(biliBSBUndoTTL),
		}
		a.biliJumpNoUserSeek(bp, target)
	case bili.SponsorActionMute:
		bp.bsb.activeManual = nil
		bp.bsb.mutedUUID = seg.UUID
		bp.bsb.mutedCategory = seg.Category
		bp.applyVolume(a.sound(modeBili))
	case bili.SponsorActionPOI:
		bp.bsb.dismiss(seg.UUID)
		bp.bsb.activePOI = nil
		a.biliJumpNoUserSeek(bp, seg.Start)
	}
}

func biliSponsorProgressDraw(p *ui.Painter, r ui.Rect, y, h float32, dur time.Duration, segs []bili.SponsorSegment) {
	if dur <= 0 || len(segs) == 0 || r.W <= 0 {
		return
	}
	durF := float64(dur)
	for _, seg := range segs {
		col := biliSponsorColor(seg.Category)
		if seg.Action == bili.SponsorActionPOI {
			if seg.Start < 0 || seg.Start > dur {
				continue
			}
			x := r.X + r.W*float32(float64(seg.Start)/durF) - 1.5
			x = max(r.X, min(r.X+r.W-3, x))
			p.Fill(ui.Rect{X: x, Y: y - 2, W: 3, H: h + 4}, col, 1.5)
			continue
		}
		start := max(0, min(seg.Start, dur))
		end := max(start, min(seg.End, dur))
		if end <= start {
			continue
		}
		x1 := r.X + r.W*float32(float64(start)/durF)
		x2 := r.X + r.W*float32(float64(end)/durF)
		w := max(float32(2), x2-x1)
		if x1+w > r.X+r.W {
			w = max(0, r.X+r.W-x1)
		}
		if w > 0 {
			p.Fill(ui.Rect{X: x1, Y: y, W: w, H: h}, col.Alpha(0.85), h/2)
		}
	}
}

func (a *app) biliSponsorHeaderBadges(c *ui.Context, bp *biliPlayer) {
	if bp == nil || !a.biliBSBActive() {
		return
	}
	badges := bp.bsb.fullBadges(a.biliBSBConfig())
	for _, meta := range badges {
		col := biliSponsorColor(meta.ID)
		ui.Row(c.Key("bili-bsb-full:"+meta.ID)).Height(19).PaddingX(7).Radius(4).AlignItems(ui.Center).
			Background(col.Alpha(0.18)).Border(1, col.Alpha(0.55)).Children(func() {
			ui.Text(c, tl(sponsorFullBadgeText(meta))).FontSize(11).FontWeight(600).TextColor(col).SingleLine()
		})
	}
}

func (a *app) biliSponsorBarOverlay(c *ui.Context, bp *biliPlayer, controlsVisible bool) bool {
	if a.clear || !a.biliBSBActive() || bp == nil {
		return false
	}
	bottom := float32(20)
	right := float32(16)
	if controlsVisible {
		bottom = 68
		if a.videoRotation.player != nil {
			right = a.rotationButtonRight() + rotationButtonSize + 10
		}
	}

	var (
		key   string
		catID string
		body  func()
	)
	switch {
	case bp.bsb.undo != nil:
		u := bp.bsb.undo
		key = "bili-bsb-undo"
		catID = u.category
		label := sponsorCategoryLabel(u.category)
		body = func() {
			ui.Text(c, tl("已跳过 "+label)).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
			undoBtn := ui.ButtonBase(c.Key("bili-bsb-undo-btn")).Height(24).PaddingX(9).Radius(6).Center().
				FocusRing(false).Label(tl("撤销"))
			undoBtn.Background(onOff(undoBtn.Hovered(), ui.RGBA(255, 255, 255, 0.28), ui.RGBA(255, 255, 255, 0.16))).Children(func() {
				ui.Text(c, tl("撤销")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
			if undoBtn.Clicked() {
				a.biliUndoSponsorSkip(bp)
			}
			if iconButton(c.Key("bili-bsb-undo-close"), iconClose, 12, ui.RGBA(255, 255, 255, 0.72), "关闭提示").Clicked() {
				bp.bsb.undo = nil
			}
		}
	case bp.bsb.mutedUUID != "":
		key = "bili-bsb-muted"
		catID = bp.bsb.mutedCategory
		label := sponsorCategoryLabel(bp.bsb.mutedCategory)
		body = func() {
			ui.Text(c, tl("已静音 "+label)).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
			unmuteBtn := ui.ButtonBase(c.Key("bili-bsb-unmute-btn")).Height(24).PaddingX(9).Radius(6).Center().
				FocusRing(false).Label(tl("取消静音"))
			unmuteBtn.Background(onOff(unmuteBtn.Hovered(), ui.RGBA(255, 255, 255, 0.28), ui.RGBA(255, 255, 255, 0.16))).Children(func() {
				ui.Text(c, tl("取消静音")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
			if unmuteBtn.Clicked() {
				a.biliUnmuteSponsor(bp)
			}
		}
	case bp.bsb.activeManual != nil:
		seg := *bp.bsb.activeManual
		key = "bili-bsb-manual:" + seg.UUID
		catID = seg.Category
		text := "跳过 " + sponsorCategoryLabel(seg.Category)
		if seg.Action == bili.SponsorActionMute {
			text = "静音 " + sponsorCategoryLabel(seg.Category)
		}
		body = func() {
			actBtn := ui.ButtonBase(c.Key("bili-bsb-manual-btn")).Height(26).PaddingX(10).Radius(6).Center().
				FocusRing(false).Label(tl(text))
			actBtn.Background(onOff(actBtn.Hovered(), pal.accent.Alpha(0.92), pal.accent)).Children(func() {
				ui.Text(c, tl(text)).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
			if actBtn.Clicked() {
				a.biliManualSponsorAction(bp, seg)
			}
			if iconButton(c.Key("bili-bsb-manual-close"), iconClose, 12, ui.RGBA(255, 255, 255, 0.72), "忽略提示").Clicked() {
				bp.bsb.dismiss(seg.UUID)
				bp.bsb.activeManual = nil
			}
		}
	case bp.bsb.activePOI != nil:
		seg := *bp.bsb.activePOI
		key = "bili-bsb-poi:" + seg.UUID
		catID = seg.Category
		text := fmt.Sprintf("空降 %s %s", sponsorCategoryLabel(seg.Category), biliClock(seg.Start))
		body = func() {
			actBtn := ui.ButtonBase(c.Key("bili-bsb-poi-btn")).Height(26).PaddingX(10).Radius(6).Center().
				FocusRing(false).Label(tl(text))
			actBtn.Background(onOff(actBtn.Hovered(), biliSponsorColor(seg.Category).Alpha(0.92), biliSponsorColor(seg.Category))).Children(func() {
				ui.Text(c, tl(text)).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
			if actBtn.Clicked() {
				a.biliManualSponsorAction(bp, seg)
			}
			if iconButton(c.Key("bili-bsb-poi-close"), iconClose, 12, ui.RGBA(255, 255, 255, 0.72), "忽略提示").Clicked() {
				bp.bsb.dismiss(seg.UUID)
				bp.bsb.activePOI = nil
			}
		}
	default:
		return false
	}

	pill := ui.Row(c.Key(key)).Absolute().Right(right).Bottom(bottom).Height(38).Padding(0, 8, 0, 12).Gap(8).
		Radius(10).AlignItems(ui.Center).Background(ui.RGBA(18, 18, 22, 0.84)).
		Border(1, ui.RGBA(255, 255, 255, 0.14)).ZIndex(19)
	pill.Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(biliSponsorColor(catID))
		body()
	})
	return pill.Hovered()
}

func (a *app) biliSponsorMenu(c *ui.Context, bp *biliPlayer) {
	cfg := a.biliBSBConfig()
	vis := bp.bsb.visibleSegments(cfg)
	active := a.biliBSBActive()
	label := "空降"
	if active && len(vis) > 0 {
		label = fmt.Sprintf("空降 %d", len(vis))
	}
	btn := chip(c.Key("bili-bsb"), label, active && len(vis) > 0)
	btn.Label(tl("空降助手"))
	if btn.Clicked() {
		bp.bsbMenuOpen = !bp.bsbMenuOpen
		if bp.bsbMenuOpen {
			bp.qualityOpen, bp.speedOpen, bp.volumeOpen, bp.dmSettingsOpen, bp.subtitleOpen, bp.coinOpen = false, false, false, false, false, false
		}
	}
	barMenu(c, "bili-bsb-menu", btn, &bp.bsbMenuOpen, 236, func() {
		if choice(c, onOff(a.biliBSBOn, "空降助手：开", "空降助手：关（点击开启）"), a.biliBSBOn).Clicked() {
			if !a.biliBSBOn && a.biliBSBServer == "" {
				bp.bsbMenuOpen = false
				a.toast = bili.ErrSponsorServerUnconfigured.Error()
				a.openBiliSponsorSettings()
			} else {
				a.biliSetBSBEnabled(!a.biliBSBOn)
			}
		}
		ui.Box(c).Height(1).Margin(4, 6).Background(ui.RGBA(255, 255, 255, 0.12))
		switch {
		case !a.biliBSBOn:
			ui.Text(c, tl("已关闭空降助手")).FontSize(12).TextColor(vid.muted).Padding(4, 10)
		case a.biliBSBServer == "":
			ui.Text(c, tl("未配置空降服务器地址")).FontSize(12).TextColor(vid.muted).Padding(4, 10)
		case bp.bsb.loading:
			ui.Text(c, tl("正在获取空降片段…")).FontSize(12).TextColor(vid.muted).Padding(4, 10)
		case bp.bsb.loadErr != "":
			ui.Text(c, tl("空降服务器暂不可用")).FontSize(12).TextColor(vid.muted).Padding(4, 10)
		case len(vis) == 0:
			ui.Text(c, tl("当前视频暂无空降标注")).FontSize(12).TextColor(vid.muted).Padding(4, 10)
		default:
			limit := min(len(vis), 6)
			for i := range limit {
				seg := vis[i]
				segText := fmt.Sprintf("%s  %s-%s", sponsorCategoryLabel(seg.Category), biliClock(seg.Start), biliClock(seg.End))
				if seg.Action == bili.SponsorActionPOI {
					segText = fmt.Sprintf("%s  %s", sponsorCategoryLabel(seg.Category), biliClock(seg.Start))
				}
				if choice(c, segText, false).Clicked() {
					bp.bsbMenuOpen = false
					if seg.Action == bili.SponsorActionSkip {
						a.biliManualSponsorAction(bp, seg)
					} else {
						a.biliSeek(bp, seg.Start)
					}
				}
			}
			if len(vis) > limit {
				ui.Text(c, tl(fmt.Sprintf("还有 %d 个片段", len(vis)-limit))).FontSize(11.5).TextColor(vid.muted).Padding(2, 10)
			}
		}
		ui.Box(c).Height(1).Margin(4, 6).Background(ui.RGBA(255, 255, 255, 0.12))
		if choice(c, "空降设置…", false).Clicked() {
			bp.bsbMenuOpen = false
			a.openBiliSponsorSettings()
		}
	})
}

func (a *app) biliSponsorSettingsRows(c *ui.Context, row func(string, string, func())) {
	on := a.biliBSBOn
	row("启用空降助手", "按哈希前缀获取社区标注，在进度条标色并跳过广告或静音高能片段", func() {
		if ui.Switch(c.Key("biliBSB"), &on).Label(tl("空降助手开关")).Changed() {
			a.biliSetBSBEnabled(on)
		}
	})
	note := "需自行填写兼容 SponsorBlock HTTP 协议的服务端地址；请求遵循海外代理或系统代理"
	if a.biliBSBTestMsg != "" {
		note = a.biliBSBTestMsg
	}
	row("服务器地址", note, func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("biliBSBServer-wrap")).Width(186).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, onOff(c.Focused(a.biliBSBServerBox), pal.focusBorder, pal.searchBorder)).Children(func() {
				in := ui.TextInputBase(c.Key("biliBSBServer"), &a.biliBSBServerDraft).Bind(&a.biliBSBServerBox).
					Grow(1).Placeholder(tl("https://example.com")).FontSize(12.5).Label(tl("空降服务器地址"))
				if in.Submitted() {
					a.submitBiliBSBServer()
				}
			})
			if ui.Button(c.Key("biliBSBApply"), tl("应用")).Clicked() {
				a.submitBiliBSBServer()
			}
			testBtn := ui.Button(c.Key("biliBSBTest"), tl(onOff(a.biliBSBTestBusy, "测试中…", "测试")))
			if a.biliBSBTestBusy {
				testBtn.Disabled(true)
			} else if testBtn.Clicked() {
				a.testBiliBSBServer()
			}
		})
	})

	cfg := a.biliBSBConfig()
	for _, cat := range bili.SponsorCategories {
		cat := cat
		cur := cfg.behavior(cat.ID)
		labels := make([]string, len(cat.SupportedBehaviors))
		curLabel := sponsorBehaviorLabel(cat, cur)
		for i, b := range cat.SupportedBehaviors {
			labels[i] = sponsorBehaviorLabel(cat, b)
		}
		row(cat.Label, cat.Desc, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(9, 9).Radius(4.5).Background(biliSponsorColor(cat.ID))
				if trSelect(c.Key("biliBSBCat:"+cat.ID), &curLabel, labels).Width(112).Label(tl(cat.Label + "处理方式")).Changed() {
					if idx := slices.Index(labels, curLabel); idx >= 0 {
						a.setBiliBSBBehavior(cat.ID, cat.SupportedBehaviors[idx])
					}
				}
			})
		})
	}
	row("恢复默认策略", "赞助广告自动跳过、高能惊吓自动静音，其余分类标色与手动提示", func() {
		btn := ui.Button(c.Key("biliBSBReset"), tl("恢复默认"))
		if len(a.biliBSBCats) == 0 {
			btn.Disabled(true)
		} else if btn.Clicked() {
			a.biliBSBCats = nil
			a.toast = "已恢复空降助手默认策略"
		}
	})
}
