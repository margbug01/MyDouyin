package netease

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultAPIBase = "https://interface.music.163.com"
	webBase        = "https://music.163.com"
	DefaultUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	appOS          = "pc"
	appVer         = "3.0.18.203152"
	appChannel     = "netease"
)

type cacheEntry struct {
	data    any
	expires time.Time
}

// Client 纯 Go 网易云音乐直连 HTTP 客户端。
type Client struct {
	cfg            Config
	http           *http.Client
	mu             sync.RWMutex
	session        Session
	prefs          Prefs
	migratedLegacy bool
	likedSet       map[string]bool
	likesLoaded    bool

	cacheMu sync.RWMutex
	cache   map[string]cacheEntry
}

// New 创建网易云音乐客户端并尝试加载本地会话（支持自动迁移旧插件会话）。
func New(cfg Config) *Client {
	tr := &http.Transport{
		Proxy:                 nil, // 国内直连，避免被系统代理干扰
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
	}
	bilingual := true
	c := &Client{
		cfg: cfg,
		http: &http.Client{
			Transport: tr,
			Timeout:   15 * time.Second,
		},
		prefs: Prefs{
			PreferredQuality: QualityHigher,
			BilingualLyric:   &bilingual,
			PlayMode:         PlayModeLoop,
		},
		likedSet: map[string]bool{},
		cache:    map[string]cacheEntry{},
	}
	c.loadState()
	return c
}

// MediaClient 返回供音频播放与封面加载复用的直连客户端。
func (c *Client) MediaClient() *http.Client {
	return c.http
}

// Close 释放空闲 HTTP 连接。
func (c *Client) Close() error {
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
	return nil
}

// PreferredQuality 返回当前账号实际权限范围内生效的偏好音质。
func (c *Client) PreferredQuality() QualityLevel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	q := ParseQuality(string(c.prefs.PreferredQuality))
	if !c.session.CanUseQuality(q) {
		return QualityHigher
	}
	return q
}

// SetPreferredQuality 保存偏好音质。
func (c *Client) SetPreferredQuality(q QualityLevel) {
	c.mu.Lock()
	c.prefs.PreferredQuality = ParseQuality(string(q))
	_ = c.saveStateLocked()
	c.mu.Unlock()
}

// BilingualLyric 返回是否显示双语歌词。
func (c *Client) BilingualLyric() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.prefs.BilingualLyric == nil {
		return true
	}
	return *c.prefs.BilingualLyric
}

// SetBilingualLyric 保存双语歌词开关。
func (c *Client) SetBilingualLyric(on bool) {
	c.mu.Lock()
	v := on
	c.prefs.BilingualLyric = &v
	_ = c.saveStateLocked()
	c.mu.Unlock()
}

// PlayMode 返回当前循环/随机播放模式。
func (c *Client) PlayMode() PlayMode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.prefs.PlayMode
}

// SetPlayMode 保存循环/随机播放模式。
func (c *Client) SetPlayMode(m PlayMode) {
	c.mu.Lock()
	c.prefs.PlayMode = m
	_ = c.saveStateLocked()
	c.mu.Unlock()
}

func (c *Client) apiBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.cfg.BaseURL), "/")
	if b != "" {
		return b
	}
	return defaultAPIBase
}

func (c *Client) cookieHeader() string {
	c.mu.RLock()
	raw := c.session.Cookie
	c.mu.RUnlock()
	m := ParseCookiePairs(raw)
	if m["os"] == "" {
		m["os"] = appOS
	}
	if m["appver"] == "" {
		m["appver"] = appVer
	}
	if m["channel"] == "" {
		m["channel"] = appChannel
	}
	return serializeCookieMap(m)
}

func (c *Client) buildEapiHeader() string {
	var buf [2]byte
	_, _ = rand.Read(buf[:])
	hdr := map[string]string{
		"os":        appOS,
		"appver":    appVer,
		"channel":   appChannel,
		"requestId": fmt.Sprintf("%d_%s", time.Now().UnixMilli(), hex.EncodeToString(buf[:])),
	}
	b, _ := json.Marshal(hdr)
	return string(b)
}

func (c *Client) eapiJSON(ctx context.Context, apiPath string, data map[string]any, out any) error {
	payload := make(map[string]any, len(data)+1)
	for k, v := range data {
		payload[k] = v
	}
	if _, ok := payload["header"]; !ok {
		payload["header"] = c.buildEapiHeader()
	}
	params, err := EapiEncrypt(apiPath, payload)
	if err != nil {
		return err
	}
	eapiPath := strings.Replace(apiPath, "/api/", "/eapi/", 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiBase()+eapiPath, strings.NewReader("params="+params))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", DefaultUA)
	req.Header.Set("Referer", webBase+"/")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	return c.doJSON(req, out)
}

func (c *Client) webGetJSON(ctx context.Context, path string, query url.Values, out any) error {
	u := webBase + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", DefaultUA)
	req.Header.Set("Referer", webBase+"/")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	return c.doJSON(req, out)
}

func (c *Client) webPostJSON(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webBase+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", DefaultUA)
	req.Header.Set("Referer", webBase+"/")
	req.Header.Set("Origin", webBase)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	return c.doJSON(req, out)
}

func (c *Client) doJSON(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("网易云接口请求失败: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return fmt.Errorf("网易云接口返回空响应")
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("网易云接口解析失败: %w", err)
	}
	return nil
}

func (c *Client) cacheGet(key string) (any, bool) {
	c.cacheMu.RLock()
	ent, ok := c.cache[key]
	c.cacheMu.RUnlock()
	if !ok || time.Now().After(ent.expires) {
		return nil, false
	}
	return ent.data, true
}

func (c *Client) cacheSet(key string, val any, ttl time.Duration) {
	c.cacheMu.Lock()
	c.cache[key] = cacheEntry{data: val, expires: time.Now().Add(ttl)}
	c.cacheMu.Unlock()
}

func (c *Client) clearCache() {
	c.cacheMu.Lock()
	c.cache = map[string]cacheEntry{}
	c.cacheMu.Unlock()
}

func (c *Client) clearLikes() {
	c.mu.Lock()
	c.likedSet = map[string]bool{}
	c.likesLoaded = false
	c.mu.Unlock()
}
