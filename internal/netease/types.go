// Package netease 提供纯 Go 标准库实现的轻量网易云音乐协议客户端，
// 支持 EAPI 加密、扫码/Cookie 登录、已有会话无缝迁移、歌单/榜单/搜索、
// 无损音质平滑降级取址、双语 LRC 歌词解析与评论/红心互动。
package netease

import (
	"context"
	"errors"
	"net/http"
)

// 常见业务错误。
var (
	ErrNotLoggedIn = errors.New("需要登录网易云账号")
	ErrVIPRequired = errors.New("该歌曲需要黑胶 VIP 或购买数字专辑")
	ErrNoPlayURL   = errors.New("暂无法获取播放地址（可能因版权下架或需要 VIP）")
)

// QualityLevel 表示网易云官方完整 9 档播放音质。
type QualityLevel string

const (
	QualityStandard QualityLevel = "standard" // 标准 128k（免费）
	QualityHigher   QualityLevel = "higher"   // 较高 192k（免费）
	QualityExHigh   QualityLevel = "exhigh"   // 极高 HQ 320k（VIP）
	QualityLossless QualityLevel = "lossless" // 无损 SQ FLAC（VIP）
	QualityHiRes    QualityLevel = "hires"    // Hi-Res 无损（VIP）
	QualityJYEffect QualityLevel = "jyeffect" // 高清臻音（VIP）
	QualityDolby    QualityLevel = "dolby"    // 杜比全景声（SVIP）
	QualitySky      QualityLevel = "sky"      // 沉浸环绕声（SVIP）
	QualityJYMaster QualityLevel = "jymaster" // 超清母带（SVIP）
)

// QualityTier 表示音质所需会员等级。
type QualityTier uint8

const (
	TierFree QualityTier = iota
	TierVIP
	TierSVIP
)

// QualityOrder 按音质从高到低排列（完整 9 档）。
var QualityOrder = []QualityLevel{
	QualityJYMaster,
	QualitySky,
	QualityDolby,
	QualityJYEffect,
	QualityHiRes,
	QualityLossless,
	QualityExHigh,
	QualityHigher,
	QualityStandard,
}

// QualityTierOf 返回指定音质所需最低会员等级。
func QualityTierOf(q QualityLevel) QualityTier {
	switch q {
	case QualityJYMaster, QualitySky, QualityDolby:
		return TierSVIP
	case QualityJYEffect, QualityHiRes, QualityLossless, QualityExHigh:
		return TierVIP
	default:
		return TierFree
	}
}

// QualityLabel 返回音质中文全称。
func QualityLabel(q QualityLevel) string {
	switch q {
	case QualityJYMaster:
		return "超清母带"
	case QualitySky:
		return "沉浸环绕声"
	case QualityDolby:
		return "杜比全景声"
	case QualityJYEffect:
		return "高清臻音"
	case QualityHiRes:
		return "Hi-Res 无损"
	case QualityLossless:
		return "无损 SQ"
	case QualityExHigh:
		return "极高 HQ"
	case QualityHigher:
		return "较高 192k"
	case QualityStandard:
		return "标准 128k"
	default:
		return "较高 192k"
	}
}

// QualityDesc 返回音质档位简介说明。
func QualityDesc(q QualityLevel) string {
	switch q {
	case QualityJYMaster:
		return "最高 192kHz/24bit 母带级还原"
	case QualitySky:
		return "空间环绕沉浸听感"
	case QualityDolby:
		return "Dolby Atmos 影院级声场"
	case QualityJYEffect:
		return "空间高清环绕音效"
	case QualityHiRes:
		return "96kHz/24bit 高解析度无损"
	case QualityLossless:
		return "FLAC 无损音质"
	case QualityExHigh:
		return "320kbps 高品质音频"
	case QualityHigher:
		return "192kbps 流畅音质"
	case QualityStandard:
		return "128kbps 省流音质"
	default:
		return ""
	}
}

// QualityShortLabel 返回播控条和列表中使用的紧凑音质标签。
func QualityShortLabel(q QualityLevel) string {
	switch q {
	case QualityJYMaster:
		return "母带"
	case QualitySky:
		return "环绕"
	case QualityDolby:
		return "杜比"
	case QualityJYEffect:
		return "臻音"
	case QualityHiRes:
		return "Hi-Res"
	case QualityLossless:
		return "SQ"
	case QualityExHigh:
		return "320k"
	case QualityHigher:
		return "192k"
	case QualityStandard:
		return "128k"
	default:
		return "192k"
	}
}

// QualityRequiresVIP 返回该音质档位是否需要 VIP 或 SVIP。
func QualityRequiresVIP(q QualityLevel) bool {
	return QualityTierOf(q) != TierFree
}

// QualityOptionLabel 返回带会员徽章说明的音质名称。
func QualityOptionLabel(q QualityLevel) string {
	switch QualityTierOf(q) {
	case TierSVIP:
		return QualityLabel(q) + " · SVIP"
	case TierVIP:
		return QualityLabel(q) + " · VIP"
	default:
		return QualityLabel(q)
	}
}

// ParseQuality 规范化音质字符串，非法值回退至免费最高档较高 192k。
func ParseQuality(s string) QualityLevel {
	switch QualityLevel(s) {
	case QualityJYMaster, QualitySky, QualityDolby, QualityJYEffect, QualityHiRes, QualityLossless, QualityExHigh, QualityHigher, QualityStandard:
		return QualityLevel(s)
	default:
		return QualityHigher
	}
}

// PlayMode 表示播放队列循环/随机模式。
type PlayMode uint8

const (
	PlayModeLoop   PlayMode = iota // 列表循环
	PlayModeSingle                 // 单曲循环
	PlayModeShuffle                // 随机播放
)

// Label 返回播放模式中文提示。
func (m PlayMode) Label() string {
	switch m {
	case PlayModeSingle:
		return "单曲循环"
	case PlayModeShuffle:
		return "随机播放"
	default:
		return "列表循环"
	}
}

// Next 循环切换播放模式。
func (m PlayMode) Next() PlayMode {
	switch m {
	case PlayModeLoop:
		return PlayModeSingle
	case PlayModeSingle:
		return PlayModeShuffle
	default:
		return PlayModeLoop
	}
}

// Config 客户端初始化配置。
type Config struct {
	ProfileDir string
	BaseURL    string // 仅测试时覆盖 API 基础地址
}

// Session 当前账号会话信息。
type Session struct {
	UserID    string `json:"uid,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	AvatarURL string `json:"avatar,omitempty"`
	Cookie    string `json:"cookie,omitempty"`
	VIPType   int    `json:"vip_type,omitempty"`
	IsVIP     bool   `json:"is_vip,omitempty"`
	IsSVIP    bool   `json:"is_svip,omitempty"`
}

// CanUseQuality 校验当前账号会员等级是否允许开启指定音质档位。
func (s Session) CanUseQuality(q QualityLevel) bool {
	switch QualityTierOf(q) {
	case TierFree:
		return true
	case TierVIP:
		return s.IsVIP || s.IsSVIP
	case TierSVIP:
		return s.IsSVIP
	default:
		return false
	}
}

// Prefs 持久化在 netease-music.json 中的轻量偏好设置。
type Prefs struct {
	PreferredQuality QualityLevel `json:"preferred_quality,omitempty"`
	BilingualLyric   *bool        `json:"bilingual_lyric,omitempty"`
	PlayMode         PlayMode     `json:"play_mode,omitempty"`
}

// Song 单曲信息。
type Song struct {
	ID          string
	Name        string
	Artist      string
	ArtistID    string
	Album       string
	AlbumID     string
	CoverURL    string
	DurationSec int
	Fee         int
	IsVIP       bool
	IsPaid      bool
	HasSQ       bool
	HasHiRes    bool
}

// Playlist 歌单/榜单摘要与详情。
type Playlist struct {
	ID            string
	Name          string
	CoverURL      string
	Creator       string
	CreatorID     string
	Description   string
	UpdateFreq    string
	PlayCount     int64
	TrackCount    int
	Subscribed    bool
	Tags          []string
	PreviewTracks []string
}

// AlbumDetail 专辑详情及曲目列表。
type AlbumDetail struct {
	ID          string
	Name        string
	Artist      string
	ArtistID    string
	CoverURL    string
	Description string
	PublishTime int64
	Songs       []Song
}

// ArtistDetail 歌手简介与热门歌曲。
type ArtistDetail struct {
	ID        string
	Name      string
	CoverURL  string
	BriefDesc string
	Songs     []Song
}

// LyricLine 同步歌词行。
type LyricLine struct {
	TimeMs int
	Text   string
	Trans  string
}

// Comment 云村评论条目。
type Comment struct {
	ID             string
	User           string
	AvatarURL      string
	Content        string
	Location       string
	RepliedUser    string
	RepliedContent string
	Likes          int64
	CreatedAt      int64 // 毫秒或秒时间戳
}

// CommentPage 评论分页结果。
type CommentPage struct {
	Items   []Comment
	Total   int
	HasMore bool
}

// PlaySource 解析后的音频直链信息。
type PlaySource struct {
	URL          string
	Format       string
	Level        QualityLevel
	QualityLabel string
	Bitrate      int
	DurationSec  int
	IsTrial      bool
}

// QRStart 二维码登录启动结果。
type QRStart struct {
	Key string
	URL string
}

// QRStatus 二维码轮询状态。
type QRStatus uint8

const (
	QRWaiting QRStatus = iota
	QRScanned
	QRConfirmed
	QRExpired
	QRFailed
)

// QRPoll 扫码轮询结果。
type QRPoll struct {
	Status   QRStatus
	Message  string
	Nickname string
}

// SearchType 搜索资源类型。
type SearchType int

const (
	SearchSongs     SearchType = 1
	SearchAlbums    SearchType = 10
	SearchArtists   SearchType = 100
	SearchPlaylists SearchType = 1000
)

// SearchResult 搜索结果页。
type SearchResult struct {
	Songs     []Song
	Playlists []Playlist
	Albums    []AlbumDetail
	Artists   []ArtistDetail
	Total     int
	HasMore   bool
}

// SearchSuggest 搜索联想词。
type SearchSuggest struct {
	Songs     []Song
	Artists   []ArtistDetail
	Albums    []AlbumDetail
	Playlists []Playlist
}

// Service 定义网易云音乐客户端接口，便于界面解耦与单元测试。
type Service interface {
	MediaClient() *http.Client
	LoggedIn() bool
	CurrentSession() Session
	PreferredQuality() QualityLevel
	SetPreferredQuality(q QualityLevel)
	BilingualLyric() bool
	SetBilingualLyric(on bool)
	PlayMode() PlayMode
	SetPlayMode(m PlayMode)

	RefreshAccount(ctx context.Context) (Session, error)
	StartQRLogin(ctx context.Context) (QRStart, error)
	PollQRLogin(ctx context.Context, key string) (QRPoll, error)
	ImportCookie(ctx context.Context, raw string) (Session, error)
	Logout() error

	PersonalizedPlaylists(ctx context.Context, limit int) ([]Playlist, error)
	Toplists(ctx context.Context) ([]Playlist, error)
	NewSongs(ctx context.Context, areaID int) ([]Song, error)
	Playlists(ctx context.Context, cat string, highQuality bool, page, limit int) ([]Playlist, bool, error)
	PlaylistDetail(ctx context.Context, id string) (Playlist, []Song, error)
	AlbumDetail(ctx context.Context, id string) (AlbumDetail, error)
	ArtistTopSongs(ctx context.Context, id string) (ArtistDetail, error)

	UserPlaylists(ctx context.Context) ([]Playlist, error)
	DailySongs(ctx context.Context) ([]Song, error)
	PersonalFM(ctx context.Context) ([]Song, error)
	SimiSongs(ctx context.Context, songID string) ([]Song, error)
	CloudSongs(ctx context.Context, limit int) ([]Song, error)
	RecentSongs(ctx context.Context, limit int) ([]Song, error)

	Search(ctx context.Context, keyword string, typ SearchType, page, limit int) (SearchResult, error)
	Suggest(ctx context.Context, prefix string) (SearchSuggest, error)

	ResolvePlay(ctx context.Context, songID string, preferred QualityLevel) (PlaySource, error)
	Lyrics(ctx context.Context, songID string) ([]LyricLine, error)
	SongComments(ctx context.Context, songID string, offset, limit int) (CommentPage, error)

	IsLiked(songID string) bool
	LoadLikeList(ctx context.Context) error
	LikeSong(ctx context.Context, songID string, like bool) error
	SubscribePlaylist(ctx context.Context, id string, subscribe bool) error

	Close() error
}
