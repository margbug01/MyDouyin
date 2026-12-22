package netease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	sessionFileName       = "netease-music.json"
	legacySessionFileName = "netease-session.json"
)

var expiresAttrRe = regexp.MustCompile(`(?i)\bexpires\s*=\s*[^;]+`)

type persistedState struct {
	Session
	Prefs
}

type legacySessionFile struct {
	Cookies []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"cookies"`
	IsAuthenticated bool `json:"is_authenticated"`
}

func (c *Client) stateFilePath() string {
	if strings.TrimSpace(c.cfg.ProfileDir) == "" {
		return ""
	}
	return filepath.Join(c.cfg.ProfileDir, sessionFileName)
}

func (c *Client) legacySessionFilePath() string {
	if strings.TrimSpace(c.cfg.ProfileDir) == "" {
		return ""
	}
	return filepath.Join(c.cfg.ProfileDir, legacySessionFileName)
}

func (c *Client) loadState() {
	if p := c.stateFilePath(); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			var st persistedState
			if json.Unmarshal(b, &st) == nil {
				c.mu.Lock()
				c.session = st.Session
				if st.PreferredQuality != "" {
					c.prefs.PreferredQuality = ParseQuality(string(st.PreferredQuality))
				}
				if st.BilingualLyric != nil {
					v := *st.BilingualLyric
					c.prefs.BilingualLyric = &v
				}
				c.prefs.PlayMode = st.PlayMode
				c.mu.Unlock()
				return
			}
		}
	}
	// 向后兼容：若新文件不存在但旧插件会话文件存在，自动读取其中的 cookies（无损保留原文件）。
	if lp := c.legacySessionFilePath(); lp != "" {
		if ck, ok := readLegacySessionCookies(lp); ok {
			c.mu.Lock()
			c.session.Cookie = ck
			c.mu.Unlock()
			c.migratedLegacy = true
		}
	}
}

func readLegacySessionCookies(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var lf legacySessionFile
	if err := json.Unmarshal(b, &lf); err != nil {
		return "", false
	}
	if len(lf.Cookies) == 0 {
		return "", false
	}
	m := make(map[string]string, len(lf.Cookies))
	for _, ck := range lf.Cookies {
		name := strings.TrimSpace(ck.Name)
		val := strings.TrimSpace(ck.Value)
		if name == "" || val == "" {
			continue
		}
		m[name] = val
	}
	if m["MUSIC_U"] == "" {
		return "", false
	}
	if m["os"] == "" {
		m["os"] = appOS
	}
	if m["appver"] == "" {
		m["appver"] = appVer
	}
	if m["channel"] == "" {
		m["channel"] = appChannel
	}
	return serializeCookieMap(m), true
}

func (c *Client) saveStateLocked() error {
	p := c.stateFilePath()
	if p == "" {
		return nil
	}
	st := persistedState{
		Session: c.session,
		Prefs:   c.prefs,
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (c *Client) saveState() {
	c.mu.RLock()
	_ = c.saveStateLocked()
	c.mu.RUnlock()
}

// ParseCookiePairs 解析 Cookie 请求头或 Set-Cookie 合并字符串，先剥离 expires 日期逗号干扰。
func ParseCookiePairs(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	cleaned := expiresAttrRe.ReplaceAllString(raw, "")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", ";")
	cleaned = strings.ReplaceAll(cleaned, "\n", ";")
	parts := strings.Split(cleaned, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// 处理合并的 Set-Cookie 中可能出现的逗号分隔键值对。
		if strings.Contains(part, ",") {
			subParts := strings.Split(part, ",")
			for _, sp := range subParts {
				parseSingleCookieKV(sp, out)
			}
			continue
		}
		parseSingleCookieKV(part, out)
	}
	return out
}

func parseSingleCookieKV(part string, out map[string]string) {
	part = strings.TrimSpace(part)
	eq := strings.IndexByte(part, '=')
	if eq <= 0 {
		return
	}
	k := strings.TrimSpace(part[:eq])
	v := strings.TrimSpace(part[eq+1:])
	if k == "" || v == "" {
		return
	}
	switch strings.ToLower(k) {
	case "path", "domain", "expires", "max-age", "samesite", "httponly", "secure", "priority":
		return
	}
	out[k] = v
}

func serializeCookieMap(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		if k != "" && v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	return strings.Join(parts, "; ")
}

func extractSetCookieHeader(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	vals := resp.Header.Values("Set-Cookie")
	if len(vals) == 0 {
		return ""
	}
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		parts = append(parts, expiresAttrRe.ReplaceAllString(v, ""))
	}
	return strings.Join(parts, "; ")
}

// LoggedIn 报告当前是否持有有效的网易云登录凭证。
func (c *Client) LoggedIn() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.session.Cookie == "" {
		return false
	}
	m := ParseCookiePairs(c.session.Cookie)
	return m["MUSIC_U"] != ""
}

// CurrentSession 返回当前会话快照。
func (c *Client) CurrentSession() Session {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.session
}

func (c *Client) isVIP() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.session.Cookie == "" {
		return false
	}
	return c.session.IsVIP || c.session.VIPType > 0
}

// RefreshAccount 拉取最新账号昵称、头像和 VIP 状态并持久化。
func (c *Client) RefreshAccount(ctx context.Context) (Session, error) {
	if !c.LoggedIn() {
		return Session{}, ErrNotLoggedIn
	}
	var res struct {
		Code    int `json:"code"`
		Account *struct {
			ID       int64  `json:"id"`
			UserName string `json:"userName"`
			VIPType  int    `json:"vipType"`
		} `json:"account"`
		Profile *struct {
			UserID    int64  `json:"userId"`
			Nickname  string `json:"nickname"`
			AvatarURL string `json:"avatarUrl"`
			VIPType   int    `json:"vipType"`
		} `json:"profile"`
	}
	if err := c.eapiJSON(ctx, "/api/nuser/account/get", map[string]any{}, &res); err != nil {
		return Session{}, err
	}
	if res.Code != 200 || (res.Profile == nil && (res.Account == nil || res.Account.ID == 0)) {
		return Session{}, ErrNotLoggedIn
	}
	var uid int64
	nickname := "云村用户"
	avatar := ""
	vipType := 0
	if res.Profile != nil {
		uid = res.Profile.UserID
		if res.Profile.Nickname != "" {
			nickname = res.Profile.Nickname
		}
		avatar = NormalizeImageURL(res.Profile.AvatarURL, 160)
		vipType = res.Profile.VIPType
	}
	if res.Account != nil {
		if uid == 0 {
			uid = res.Account.ID
		}
		if nickname == "云村用户" && res.Account.UserName != "" {
			nickname = res.Account.UserName
		}
		if vipType == 0 {
			vipType = res.Account.VIPType
		}
	}
	if uid <= 0 {
		return Session{}, ErrNotLoggedIn
	}

	isVIP := vipType > 0
	isSVIP := false
	if isVIP {
		var vipInfo struct {
			Code int `json:"code"`
			Data *struct {
				RedPlus *struct {
					VIPCode    int   `json:"vipCode"`
					ExpireTime int64 `json:"expireTime"`
				} `json:"redplus"`
			} `json:"data"`
		}
		if err := c.eapiJSON(ctx, "/api/music-vipmembership/client/vip/info", map[string]any{}, &vipInfo); err == nil &&
			vipInfo.Data != nil && vipInfo.Data.RedPlus != nil && vipInfo.Data.RedPlus.VIPCode > 0 {
			isSVIP = true
		}
	}

	c.mu.Lock()
	c.session.UserID = strconv.FormatInt(uid, 10)
	c.session.Nickname = nickname
	c.session.AvatarURL = avatar
	c.session.VIPType = vipType
	c.session.IsVIP = isVIP
	c.session.IsSVIP = isSVIP
	sess := c.session
	c.migratedLegacy = false
	_ = c.saveStateLocked()
	c.mu.Unlock()
	return sess, nil
}

// StartQRLogin 申请登录二维码 unikey 与扫码链接。
func (c *Client) StartQRLogin(ctx context.Context) (QRStart, error) {
	var res struct {
		Code    int    `json:"code"`
		Unikey  string `json:"unikey"`
		Message string `json:"message"`
	}
	if err := c.eapiJSON(ctx, "/api/login/qrcode/unikey", map[string]any{"type": 1}, &res); err != nil {
		return QRStart{}, err
	}
	if res.Code != 200 || strings.TrimSpace(res.Unikey) == "" {
		if res.Message != "" {
			return QRStart{}, errors.New(res.Message)
		}
		return QRStart{}, errors.New("获取登录二维码失败")
	}
	return QRStart{
		Key: res.Unikey,
		URL: "https://music.163.com/login?codekey=" + url.QueryEscape(res.Unikey),
	}, nil
}

// PollQRLogin 轮询二维码登录状态；成功后自动保存 Cookie 并拉取账号信息。
func (c *Client) PollQRLogin(ctx context.Context, key string) (QRPoll, error) {
	if strings.TrimSpace(key) == "" {
		return QRPoll{Status: QRFailed, Message: "缺少扫码会话"}, nil
	}
	payload := map[string]any{
		"key":    key,
		"type":   1,
		"header": c.buildEapiHeader(),
	}
	params, err := EapiEncrypt("/api/login/qrcode/client/login", payload)
	if err != nil {
		return QRPoll{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiBase()+"/eapi/login/qrcode/client/login", strings.NewReader("params="+params))
	if err != nil {
		return QRPoll{}, err
	}
	req.Header.Set("User-Agent", DefaultUA)
	req.Header.Set("Referer", webBase+"/")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if ck := c.cookieHeader(); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return QRPoll{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return QRPoll{}, err
	}
	var data struct {
		Code     int    `json:"code"`
		Message  string `json:"message"`
		Cookie   string `json:"cookie"`
		Nickname string `json:"nickname"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return QRPoll{}, err
	}
	switch data.Code {
	case 800:
		return QRPoll{Status: QRExpired, Message: "二维码已过期，请刷新重试"}, nil
	case 801:
		return QRPoll{Status: QRWaiting, Message: "请使用手机网易云音乐 App 扫码登录"}, nil
	case 802:
		msg := "已扫码，请在手机上确认登录"
		if data.Nickname != "" {
			msg = fmt.Sprintf("已扫码（%s），请在手机上确认登录", data.Nickname)
		}
		return QRPoll{Status: QRScanned, Message: msg, Nickname: data.Nickname}, nil
	case 803:
		setCookie := extractSetCookieHeader(resp)
		merged := ParseCookiePairs(c.cookieHeader() + "; " + setCookie + "; " + data.Cookie)
		if merged["MUSIC_U"] == "" {
			return QRPoll{Status: QRFailed, Message: "扫码已确认但未获取到登录凭证，请改用 Cookie 导入"}, nil
		}
		if merged["os"] == "" {
			merged["os"] = appOS
		}
		if merged["appver"] == "" {
			merged["appver"] = appVer
		}
		if merged["channel"] == "" {
			merged["channel"] = appChannel
		}
		c.mu.Lock()
		c.session.Cookie = serializeCookieMap(merged)
		_ = c.saveStateLocked()
		c.mu.Unlock()
		c.clearCache()
		sess, aerr := c.RefreshAccount(ctx)
		if aerr == nil && sess.Nickname != "" {
			return QRPoll{Status: QRConfirmed, Message: "登录成功", Nickname: sess.Nickname}, nil
		}
		return QRPoll{Status: QRConfirmed, Message: "登录成功", Nickname: data.Nickname}, nil
	default:
		msg := data.Message
		if msg == "" {
			msg = fmt.Sprintf("登录状态异常（%d）", data.Code)
		}
		return QRPoll{Status: QRFailed, Message: msg}, nil
	}
}

// ImportCookie 校验并导入 MUSIC_U 或完整 Cookie 字符串。
func (c *Client) ImportCookie(ctx context.Context, raw string) (Session, error) {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return Session{}, errors.New("Cookie 不能为空")
	}
	if strings.HasPrefix(strings.ToLower(clean), "cookie:") {
		clean = strings.TrimSpace(clean[7:])
	}
	if !strings.Contains(clean, "=") {
		clean = "MUSIC_U=" + clean
	}
	m := ParseCookiePairs(clean)
	if m["MUSIC_U"] == "" {
		return Session{}, errors.New("未检测到 MUSIC_U 登录凭证")
	}
	if m["os"] == "" {
		m["os"] = appOS
	}
	if m["appver"] == "" {
		m["appver"] = appVer
	}
	if m["channel"] == "" {
		m["channel"] = appChannel
	}

	c.mu.Lock()
	old := c.session
	c.session = Session{Cookie: serializeCookieMap(m)}
	c.mu.Unlock()

	sess, err := c.RefreshAccount(ctx)
	if err != nil {
		c.mu.Lock()
		c.session = old
		c.mu.Unlock()
		return Session{}, errors.New("Cookie 无效或已过期，未能读取账号信息")
	}
	c.clearCache()
	c.clearLikes()
	return sess, nil
}

// Logout 退出登录并清除本地会话。
func (c *Client) Logout() error {
	c.mu.Lock()
	c.session = Session{}
	c.likedSet = map[string]bool{}
	c.likesLoaded = false
	err := c.saveStateLocked()
	c.mu.Unlock()
	c.clearCache()
	return err
}
