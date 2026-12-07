package bili

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
)

const (
	defaultSponsorCacheTTL = 10 * time.Minute
	defaultSponsorTimeout  = 6 * time.Second

	maxSponsorBodyBytes    = 2 << 20
	maxSponsorCacheBuckets = 256
	maxSponsorSeconds      = 1e9 // ~31.7 years; prevents int64 time.Duration overflow
	sponsorUserAgent       = "MyDouyin/SponsorBlock"
)

// ErrSponsorServerUnconfigured is returned by CheckHealth when no server URL is configured.
var ErrSponsorServerUnconfigured = errors.New("请先填写空降服务器地址")

// ValidateSponsorServerURL normalizes and validates an optional SponsorBlock-compatible server URL.
// An empty string returns ("", nil) to clear the configured server.
func ValidateSponsorServerURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.Contains(s, "#") {
		return "", fmt.Errorf("空降服务器地址不能包含锚点")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("空降服务器地址无效: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("空降服务器仅支持 http:// 或 https:// 协议")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("空降服务器地址缺少主机名")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("空降服务器地址不能包含认证信息、查询参数或锚点")
	}
	u.Scheme = scheme
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return strings.TrimRight(u.String(), "/"), nil
}

// SponsorAction identifies how a SponsorBlock segment applies to playback.
type SponsorAction string

const (
	SponsorActionSkip SponsorAction = "skip"
	SponsorActionMute SponsorAction = "mute"
	SponsorActionFull SponsorAction = "full"
	SponsorActionPOI  SponsorAction = "poi"
)

// SponsorBehavior configures how the player handles a segment category.
type SponsorBehavior string

const (
	SponsorBehaviorAuto   SponsorBehavior = "auto"
	SponsorBehaviorManual SponsorBehavior = "manual"
	SponsorBehaviorMark   SponsorBehavior = "mark"
	SponsorBehaviorOff    SponsorBehavior = "off"
)

// SponsorCategoryMeta describes a single SponsorBlock category in the UI and policy engine.
type SponsorCategoryMeta struct {
	ID                 string
	Label              string
	Desc               string
	ColorHex           string
	DefaultBehavior    SponsorBehavior
	SupportedBehaviors []SponsorBehavior
	MuteOnly           bool
	FullOnly           bool
	POIOnly            bool
}

// SponsorCategories is the canonical display-ordered registry of SponsorBlock-compatible categories.
var SponsorCategories = []SponsorCategoryMeta{
	{
		ID:                 "sponsor",
		Label:              "赞助广告",
		Desc:               "视频中插入的恰饭、商单或赞助推广",
		ColorHex:           "#00d400",
		DefaultBehavior:    SponsorBehaviorAuto,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "jumpscare",
		Label:              "高能惊吓",
		Desc:               "突然的巨响或惊吓画面（自动静音）",
		ColorHex:           "#e53935",
		DefaultBehavior:    SponsorBehaviorAuto,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
		MuteOnly:           true,
	},
	{
		ID:                 "selfpromo",
		Label:              "自我推广",
		Desc:               "UP 主推广自己的周边、课程或账号",
		ColorHex:           "#ffff00",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "interaction",
		Label:              "三连提醒",
		Desc:               "求点赞、投币、收藏、关注等互动口播",
		ColorHex:           "#cc00ff",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "intro",
		Label:              "片头过场",
		Desc:               "开场动画、静止画面或过场",
		ColorHex:           "#00ffff",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "outro",
		Label:              "片尾鸣谢",
		Desc:               "片尾字幕、致谢名单或推荐画面",
		ColorHex:           "#0202ed",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "preview",
		Label:              "预告回顾",
		Desc:               "精彩预告、前情提要或总结回顾",
		ColorHex:           "#008fd6",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "poi_highlight",
		Label:              "精彩时刻",
		Desc:               "视频核心看点或封面出处（一键空降）",
		ColorHex:           "#ff1684",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
		POIOnly:            true,
	},
	{
		ID:                 "padding",
		Label:              "凑时长",
		Desc:               "凑时长的无意义空白或黑屏片段",
		ColorHex:           "#8e8e93",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "music_offtopic",
		Label:              "音乐非正片",
		Desc:               "MV 中的剧情前奏、旁白等非音乐部分",
		ColorHex:           "#ff9900",
		DefaultBehavior:    SponsorBehaviorManual,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "filler",
		Label:              "闲聊注水",
		Desc:               "与主题无关的闲聊或跑题内容",
		ColorHex:           "#7300ff",
		DefaultBehavior:    SponsorBehaviorMark,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorAuto, SponsorBehaviorManual, SponsorBehaviorMark, SponsorBehaviorOff},
	},
	{
		ID:                 "exclusive_access",
		Label:              "独家抢先",
		Desc:               "整片标注为合作抢先体验或赞助专享",
		ColorHex:           "#008a5c",
		DefaultBehavior:    SponsorBehaviorMark,
		SupportedBehaviors: []SponsorBehavior{SponsorBehaviorMark, SponsorBehaviorOff},
		FullOnly:           true,
	},
}

var sponsorCategoryByID = func() map[string]SponsorCategoryMeta {
	m := make(map[string]SponsorCategoryMeta, len(SponsorCategories))
	for _, cat := range SponsorCategories {
		m[cat.ID] = cat
	}
	return m
}()

// LookupSponsorCategory returns the metadata registered for id.
func LookupSponsorCategory(id string) (SponsorCategoryMeta, bool) {
	meta, ok := sponsorCategoryByID[id]
	if !ok {
		return SponsorCategoryMeta{}, false
	}
	meta.SupportedBehaviors = slices.Clone(meta.SupportedBehaviors)
	return meta, true
}

// NormalizeSponsorBehavior returns b when it is supported for category,
// the category default when b is unsupported, or SponsorBehaviorOff for unknown categories.
func NormalizeSponsorBehavior(category string, b SponsorBehavior) SponsorBehavior {
	meta, ok := LookupSponsorCategory(category)
	if !ok {
		return SponsorBehaviorOff
	}
	if slices.Contains(meta.SupportedBehaviors, b) {
		return b
	}
	return meta.DefaultBehavior
}

// SponsorSegment is a validated SponsorBlock annotation for a Bilibili video.
type SponsorSegment struct {
	UUID          string
	CID           int64
	Category      string
	Action        SponsorAction
	Start         time.Duration
	End           time.Duration
	VideoDuration time.Duration
	Votes         int
	Locked        bool
	Description   string
}

// SponsorHashPrefix returns the 4-character lowercase SHA-256 hex prefix of the
// canonical BVID extracted from bvid, or "" if no valid BVID is present.
func SponsorHashPrefix(bvid string) string {
	id := ExtractBVID(bvid)
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:2])
}

// FilterSponsorSegments returns a deterministically sorted copy of segments matching cid.
// When cid <= 0 all segments are kept; when cid > 0 segments matching cid are kept,
// plus legacy cid == 0 segments only when singlePart is true.
func FilterSponsorSegments(all []SponsorSegment, cid int64, singlePart bool) []SponsorSegment {
	var out []SponsorSegment
	for _, seg := range all {
		if cid <= 0 || seg.CID == cid || (seg.CID == 0 && singlePart) {
			out = append(out, seg)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b SponsorSegment) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		if c := cmp.Compare(a.End, b.End); c != 0 {
			return c
		}
		return cmp.Compare(a.UUID, b.UUID)
	})
	return out
}

// SponsorBlockConfig configures a SponsorBlockClient.
type SponsorBlockConfig struct {
	ServerURL  string
	ProxyURL   string
	HTTPClient *http.Client
	CacheTTL   time.Duration
	Timeout    time.Duration
}

type sponsorCacheBucket struct {
	expiresAt time.Time
	videos    map[string][]SponsorSegment
}

// SponsorBlockClient fetches and caches segments via the privacy-preserving
// SponsorBlock-compatible hash-prefix HTTP API against a user-configured server.
type SponsorBlockClient struct {
	proxy    netproxy.Resolver
	http     *http.Client
	cacheTTL time.Duration
	timeout  time.Duration

	mu        sync.Mutex
	serverURL string
	cache     map[string]sponsorCacheBucket
	gen       uint64

	nowFn func() time.Time
}

// NewSponsorBlockClient constructs a SponsorBlockClient using cfg defaults where unset.
// When ServerURL is empty, FetchSegments performs no network requests.
func NewSponsorBlockClient(cfg SponsorBlockConfig) *SponsorBlockClient {
	cacheTTL := cfg.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = defaultSponsorCacheTTL
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultSponsorTimeout
	}

	var serverURL string
	if norm, err := ValidateSponsorServerURL(cfg.ServerURL); err == nil {
		serverURL = norm
	}

	c := &SponsorBlockClient{
		cacheTTL:  cacheTTL,
		timeout:   timeout,
		serverURL: serverURL,
		cache:     make(map[string]sponsorCacheBucket),
	}
	if cfg.ProxyURL != "" {
		_ = c.proxy.Set(cfg.ProxyURL)
	}
	if cfg.HTTPClient != nil {
		c.http = cfg.HTTPClient
	} else {
		c.http = &http.Client{
			Transport: netproxy.NewTransport(c.proxy.Proxy),
		}
	}
	return c
}

func (c *SponsorBlockClient) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

// SetProxy updates the HTTP proxy override; "" reverts to system/environment proxy detection.
func (c *SponsorBlockClient) SetProxy(raw string) error {
	if err := c.proxy.Set(raw); err != nil {
		return err
	}
	if c.http != nil {
		if tr, ok := c.http.Transport.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
	return nil
}

// SetServerURL sets or clears (when empty) the SponsorBlock-compatible server URL.
// When the URL changes, the segment cache is cleared.
func (c *SponsorBlockClient) SetServerURL(raw string) error {
	norm, err := ValidateSponsorServerURL(raw)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.serverURL == norm {
		return nil
	}
	c.serverURL = norm
	clear(c.cache)
	c.gen++
	return nil
}

func (c *SponsorBlockClient) activeServer() (string, uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.serverURL, c.gen
}

// FetchSegments returns segments for bvid filtered for cid and sorted by time.
// Repeated calls for the same hash prefix (including other parts/CIDs) are served from cache.
// Returns (nil, nil) without making network requests when no server URL is configured.
func (c *SponsorBlockClient) FetchSegments(ctx context.Context, bvid string, cid int64, singlePart bool) ([]SponsorSegment, error) {
	id := ExtractBVID(bvid)
	if id == "" {
		return nil, nil
	}
	base, gen := c.activeServer()
	if base == "" {
		return nil, nil
	}
	prefix := SponsorHashPrefix(id)

	if videos, ok := c.getCachedBucket(prefix); ok {
		return FilterSponsorSegments(videos[id], cid, singlePart), nil
	}

	videos, err := c.fetchPrefixFromServer(ctx, base, prefix)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	c.putCachedBucket(prefix, videos, gen)
	return FilterSponsorSegments(videos[id], cid, singlePart), nil
}

// CheckHealth probes GET {base}/api/ready on the configured server and returns
// its normalized base URL when it responds with HTTP 200.
func (c *SponsorBlockClient) CheckHealth(ctx context.Context) (string, error) {
	base, _ := c.activeServer()
	if base == "" {
		return "", ErrSponsorServerUnconfigured
	}
	if err := c.probeServer(ctx, base); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return base, nil
}

func (c *SponsorBlockClient) getCachedBucket(prefix string) (map[string][]SponsorSegment, bool) {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()

	bucket, ok := c.cache[prefix]
	if !ok {
		return nil, false
	}
	if !now.Before(bucket.expiresAt) {
		delete(c.cache, prefix)
		return nil, false
	}
	return bucket.videos, true
}

func (c *SponsorBlockClient) putCachedBucket(prefix string, videos map[string][]SponsorSegment, gen uint64) {
	now := c.now()
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.gen != gen {
		return
	}
	c.cache[prefix] = sponsorCacheBucket{
		expiresAt: now.Add(c.cacheTTL),
		videos:    videos,
	}
	if len(c.cache) <= maxSponsorCacheBuckets {
		return
	}
	for k, b := range c.cache {
		if !now.Before(b.expiresAt) {
			delete(c.cache, k)
		}
	}
	for len(c.cache) > maxSponsorCacheBuckets {
		var oldestKey string
		var oldestExp time.Time
		first := true
		for k, b := range c.cache {
			if first || b.expiresAt.Before(oldestExp) || (b.expiresAt.Equal(oldestExp) && k < oldestKey) {
				oldestKey = k
				oldestExp = b.expiresAt
				first = false
			}
		}
		delete(c.cache, oldestKey)
	}
}

func (c *SponsorBlockClient) fetchPrefixFromServer(ctx context.Context, base, prefix string) (map[string][]SponsorSegment, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, base+"/api/skipSegments/"+prefix, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", sponsorUserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sponsorblock %s: %w", base, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSponsorBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("sponsorblock %s read: %w", base, err)
	}

	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, nil
	case http.StatusOK:
		if len(body) > maxSponsorBodyBytes {
			return nil, fmt.Errorf("sponsorblock %s: response exceeds %d bytes", base, maxSponsorBodyBytes)
		}
		videos, err := parseSponsorBucket(body)
		if err != nil {
			return nil, fmt.Errorf("sponsorblock %s decode: %w", base, err)
		}
		return videos, nil
	default:
		return nil, fmt.Errorf("sponsorblock %s: HTTP %d", base, resp.StatusCode)
	}
}

func (c *SponsorBlockClient) probeServer(ctx context.Context, base string) error {
	attemptCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, base+"/api/ready", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", sponsorUserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("sponsorblock %s ready: %w", base, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sponsorblock %s ready: HTTP %d", base, resp.StatusCode)
	}
	return nil
}

type rawSponsorVideo struct {
	VideoID  string            `json:"videoID"`
	Segments []json.RawMessage `json:"segments"`
}

type rawSponsorSegment struct {
	UUID          string      `json:"UUID"`
	CID           flexInt64   `json:"cid"`
	Category      string      `json:"category"`
	ActionType    string      `json:"actionType"`
	Segment       []*float64  `json:"segment"`
	VideoDuration float64     `json:"videoDuration"`
	Votes         flexInt64   `json:"votes"`
	Locked        sponsorBool `json:"locked"`
	Description   string      `json:"description"`
}

type sponsorBool bool

func (b *sponsorBool) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*b = false
		return nil
	}
	if bytes.Equal(raw, []byte("true")) {
		*b = true
		return nil
	}
	if bytes.Equal(raw, []byte("false")) {
		*b = false
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "1", "true":
			*b = true
		default:
			*b = false
		}
		return nil
	}
	n, err := strconv.ParseFloat(string(raw), 64)
	if err != nil {
		return err
	}
	*b = n != 0
	return nil
}

func parseSponsorBucket(body []byte) (map[string][]SponsorSegment, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, errors.New("expected JSON array")
	}
	var rawVideos []rawSponsorVideo
	if err := json.Unmarshal(trimmed, &rawVideos); err != nil {
		return nil, err
	}
	if len(rawVideos) == 0 {
		return nil, nil
	}
	videos := make(map[string][]SponsorSegment, len(rawVideos))
	for _, rv := range rawVideos {
		videoID := ExtractBVID(rv.VideoID)
		if videoID == "" {
			continue
		}
		for _, rawSeg := range rv.Segments {
			if seg, ok := parseSponsorSegment(rawSeg); ok {
				videos[videoID] = append(videos[videoID], seg)
			}
		}
	}
	return videos, nil
}

func parseSponsorSegment(raw json.RawMessage) (SponsorSegment, bool) {
	var r rawSponsorSegment
	if err := json.Unmarshal(raw, &r); err != nil {
		return SponsorSegment{}, false
	}
	uuid := strings.TrimSpace(r.UUID)
	category := strings.ToLower(strings.TrimSpace(r.Category))
	if uuid == "" || category == "" {
		return SponsorSegment{}, false
	}
	action, ok := parseSponsorAction(r.ActionType)
	if !ok {
		return SponsorSegment{}, false
	}
	start, end, ok := parseSponsorBounds(action, r.Segment)
	if !ok {
		return SponsorSegment{}, false
	}
	cid := int64(r.CID)
	if cid < 0 {
		cid = 0
	}
	var videoDur time.Duration
	if !math.IsNaN(r.VideoDuration) && !math.IsInf(r.VideoDuration, 0) &&
		r.VideoDuration > 0 && r.VideoDuration <= maxSponsorSeconds {
		videoDur = secondsToDuration(r.VideoDuration)
	}
	return SponsorSegment{
		UUID:          uuid,
		CID:           cid,
		Category:      category,
		Action:        action,
		Start:         start,
		End:           end,
		VideoDuration: videoDur,
		Votes:         int(r.Votes),
		Locked:        bool(r.Locked),
		Description:   strings.TrimSpace(r.Description),
	}, true
}

func parseSponsorAction(raw string) (SponsorAction, bool) {
	switch SponsorAction(strings.ToLower(strings.TrimSpace(raw))) {
	case SponsorActionSkip:
		return SponsorActionSkip, true
	case SponsorActionMute:
		return SponsorActionMute, true
	case SponsorActionFull:
		return SponsorActionFull, true
	case SponsorActionPOI:
		return SponsorActionPOI, true
	default:
		return "", false
	}
}

func parseSponsorBounds(action SponsorAction, bounds []*float64) (time.Duration, time.Duration, bool) {
	var startSec, endSec float64
	switch len(bounds) {
	case 1:
		if action != SponsorActionPOI || bounds[0] == nil {
			return 0, 0, false
		}
		startSec = *bounds[0]
		endSec = startSec
	case 2:
		if bounds[0] == nil || bounds[1] == nil {
			return 0, 0, false
		}
		startSec = *bounds[0]
		endSec = *bounds[1]
	default:
		return 0, 0, false
	}
	if math.IsNaN(startSec) || math.IsInf(startSec, 0) ||
		math.IsNaN(endSec) || math.IsInf(endSec, 0) {
		return 0, 0, false
	}
	if startSec < 0 || endSec < startSec || endSec > maxSponsorSeconds {
		return 0, 0, false
	}
	if action != SponsorActionPOI && action != SponsorActionFull && endSec <= startSec {
		return 0, 0, false
	}
	start := secondsToDuration(startSec)
	end := secondsToDuration(endSec)
	if action != SponsorActionPOI && action != SponsorActionFull && end <= start {
		return 0, 0, false
	}
	return start, end, true
}

func secondsToDuration(sec float64) time.Duration {
	return time.Duration(math.Round(sec * float64(time.Second)))
}
