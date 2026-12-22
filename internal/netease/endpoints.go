package netease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 原始响应结构体（仅包内使用）。
type rawArtist struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	PicURL    string `json:"picUrl"`
	Img1v1URL string `json:"img1v1Url"`
	BriefDesc string `json:"briefDesc"`
}

type rawAlbum struct {
	ID          int64       `json:"id"`
	Name        string      `json:"name"`
	PicURL      string      `json:"picUrl"`
	Artist      *rawArtist  `json:"artist"`
	Artists     []rawArtist `json:"artists"`
	PublishTime int64       `json:"publishTime"`
	Description string      `json:"description"`
}

type rawSong struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Ar       []rawArtist `json:"ar"`
	Artists  []rawArtist `json:"artists"`
	Al       *rawAlbum   `json:"al"`
	Album    *rawAlbum   `json:"album"`
	Dt       int             `json:"dt"`
	Duration int             `json:"duration"`
	Fee      int             `json:"fee"`
	Sq       json.RawMessage `json:"sq"`
	Hr       json.RawMessage `json:"hr"`
}

type rawPlaylist struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	CoverImgURL     string   `json:"coverImgUrl"`
	PicURL          string   `json:"picUrl"`
	Description     string   `json:"description"`
	PlayCount       int64    `json:"playCount"`
	Playcount       int64    `json:"playcount"`
	TrackCount      int      `json:"trackCount"`
	Subscribed      bool     `json:"subscribed"`
	Tags            []string `json:"tags"`
	UpdateFrequency string   `json:"updateFrequency"`
	Creator         *struct {
		UserID   int64  `json:"userId"`
		Nickname string `json:"nickname"`
	} `json:"creator"`
	Tracks   []rawSong `json:"tracks"`
	TrackIDs []struct {
		ID int64 `json:"id"`
	} `json:"trackIds"`
}

type rawToplistItem struct {
	rawPlaylist
	Tracks []struct {
		First  string `json:"first"`
		Second string `json:"second"`
	} `json:"tracks"`
}

func convertSong(r rawSong) Song {
	arts := r.Ar
	if len(arts) == 0 {
		arts = r.Artists
	}
	names := make([]string, 0, len(arts))
	artistID := ""
	for _, a := range arts {
		if a.Name != "" {
			names = append(names, a.Name)
		}
		if artistID == "" && a.ID > 0 {
			artistID = strconv.FormatInt(a.ID, 10)
		}
	}
	artist := strings.Join(names, " / ")
	if artist == "" {
		artist = "未知歌手"
	}
	al := r.Al
	if al == nil {
		al = r.Album
	}
	albumName, albumID, cover := "", "", ""
	if al != nil {
		albumName = al.Name
		if al.ID > 0 {
			albumID = strconv.FormatInt(al.ID, 10)
		}
		cover = NormalizeImageURL(al.PicURL, 400)
	}
	durMs := r.Dt
	if durMs <= 0 {
		durMs = r.Duration
	}
	durSec := 0
	if durMs > 0 {
		durSec = (durMs + 500) / 1000
	}
	hasSQ := len(r.Sq) > 0 && string(r.Sq) != "null"
	hasHR := len(r.Hr) > 0 && string(r.Hr) != "null"
	return Song{
		ID:          strconv.FormatInt(r.ID, 10),
		Name:        r.Name,
		Artist:      artist,
		ArtistID:    artistID,
		Album:       albumName,
		AlbumID:     albumID,
		CoverURL:    cover,
		DurationSec: durSec,
		Fee:         r.Fee,
		IsVIP:       r.Fee == 1,
		IsPaid:      r.Fee == 4,
		HasSQ:       hasSQ,
		HasHiRes:    hasHR,
	}
}

func convertPlaylist(r rawPlaylist) Playlist {
	cover := r.CoverImgURL
	if cover == "" {
		cover = r.PicURL
	}
	pc := r.PlayCount
	if pc <= 0 {
		pc = r.Playcount
	}
	creator, creatorID := "", ""
	if r.Creator != nil {
		creator = r.Creator.Nickname
		if r.Creator.UserID > 0 {
			creatorID = strconv.FormatInt(r.Creator.UserID, 10)
		}
	}
	tc := r.TrackCount
	if tc <= 0 && len(r.TrackIDs) > 0 {
		tc = len(r.TrackIDs)
	}
	return Playlist{
		ID:          strconv.FormatInt(r.ID, 10),
		Name:        r.Name,
		CoverURL:    NormalizeImageURL(cover, 400),
		Creator:     creator,
		CreatorID:   creatorID,
		Description: r.Description,
		UpdateFreq:  r.UpdateFrequency,
		PlayCount:   pc,
		TrackCount:  tc,
		Subscribed:  r.Subscribed,
		Tags:        r.Tags,
	}
}

// PersonalizedPlaylists 获取推荐歌单（登录后优先合并每日推荐歌单并去重）。
func (c *Client) PersonalizedPlaylists(ctx context.Context, limit int) ([]Playlist, error) {
	if limit <= 0 {
		limit = 12
	}
	key := fmt.Sprintf("personalized:%d:%v", limit, c.LoggedIn())
	if v, ok := c.cacheGet(key); ok {
		return v.([]Playlist), nil
	}

	seen := map[string]bool{}
	out := make([]Playlist, 0, limit)
	add := func(pl Playlist) {
		if pl.ID == "" || pl.ID == "0" || seen[pl.ID] {
			return
		}
		seen[pl.ID] = true
		out = append(out, pl)
	}

	if c.LoggedIn() {
		var rec struct {
			Code      int           `json:"code"`
			Recommend []rawPlaylist `json:"recommend"`
		}
		if err := c.eapiJSON(ctx, "/api/v1/discovery/recommend/resource", map[string]any{}, &rec); err == nil {
			for _, r := range rec.Recommend {
				add(convertPlaylist(r))
			}
		}
	}

	if len(out) < limit {
		var res struct {
			Code   int           `json:"code"`
			Result []rawPlaylist `json:"result"`
		}
		if err := c.eapiJSON(ctx, "/api/personalized/playlist", map[string]any{"limit": limit}, &res); err != nil && len(out) == 0 {
			return nil, err
		}
		for _, r := range res.Result {
			add(convertPlaylist(r))
			if len(out) >= limit {
				break
			}
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	if len(out) > 0 {
		c.cacheSet(key, out, 5*time.Minute)
	}
	return out, nil
}

// Toplists 获取官方与全球榜单列表（使用 /api/toplist/detail 附带前 3 首热门曲目预览）。
func (c *Client) Toplists(ctx context.Context) ([]Playlist, error) {
	const key = "toplists_detail"
	if v, ok := c.cacheGet(key); ok {
		return v.([]Playlist), nil
	}
	var res struct {
		Code int              `json:"code"`
		List []rawToplistItem `json:"list"`
	}
	if err := c.webGetJSON(ctx, "/api/toplist/detail", nil, &res); err != nil {
		// 降级到基础 /api/toplist
		var fallback struct {
			Code int           `json:"code"`
			List []rawPlaylist `json:"list"`
		}
		if ferr := c.webGetJSON(ctx, "/api/toplist", nil, &fallback); ferr != nil {
			return nil, err
		}
		out := make([]Playlist, 0, len(fallback.List))
		for _, r := range fallback.List {
			out = append(out, convertPlaylist(r))
		}
		if len(out) > 0 {
			c.cacheSet(key, out, 10*time.Minute)
		}
		return out, nil
	}
	out := make([]Playlist, 0, len(res.List))
	for _, item := range res.List {
		pl := convertPlaylist(item.rawPlaylist)
		if len(item.Tracks) > 0 {
			prev := make([]string, 0, len(item.Tracks))
			for _, tr := range item.Tracks {
				line := strings.TrimSpace(tr.First)
				if line == "" {
					continue
				}
				if s := strings.TrimSpace(tr.Second); s != "" {
					line += " - " + s
				}
				prev = append(prev, line)
			}
			pl.PreviewTracks = prev
		}
		out = append(out, pl)
	}
	if len(out) > 0 {
		c.cacheSet(key, out, 10*time.Minute)
	}
	return out, nil
}

// NewSongs 获取新歌速递。areaID: 0=全部 7=华语 96=欧美 8=日本 16=韩国。
func (c *Client) NewSongs(ctx context.Context, areaID int) ([]Song, error) {
	key := fmt.Sprintf("new_songs:%d", areaID)
	if v, ok := c.cacheGet(key); ok {
		return v.([]Song), nil
	}
	var res struct {
		Code int       `json:"code"`
		Data []rawSong `json:"data"`
	}
	if err := c.eapiJSON(ctx, "/api/v1/discovery/new/songs", map[string]any{"areaId": areaID, "total": true}, &res); err != nil {
		return nil, err
	}
	out := make([]Song, 0, len(res.Data))
	for _, r := range res.Data {
		if r.ID > 0 {
			out = append(out, convertSong(r))
		}
	}
	if len(out) > 0 {
		c.cacheSet(key, out, 5*time.Minute)
	}
	return out, nil
}

// Playlists 获取分类歌单或精品歌单广场。
func (c *Client) Playlists(ctx context.Context, cat string, highQuality bool, page, limit int) ([]Playlist, bool, error) {
	if cat == "" {
		cat = "全部"
	}
	if limit <= 0 {
		limit = 24
	}
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * limit
	if highQuality {
		lasttime := int64(0)
		if page > 1 {
			if v, ok := c.cacheGet("hq_last:" + cat); ok {
				lasttime = v.(int64)
			}
		}
		var res struct {
			Code      int           `json:"code"`
			Playlists []rawPlaylist `json:"playlists"`
			More      bool          `json:"more"`
			Lasttime  int64         `json:"lasttime"`
		}
		if err := c.eapiJSON(ctx, "/api/playlist/highquality/list", map[string]any{
			"cat":      cat,
			"limit":    limit,
			"lasttime": lasttime,
			"total":    true,
		}, &res); err != nil {
			return nil, false, err
		}
		if res.Lasttime > 0 {
			c.cacheSet("hq_last:"+cat, res.Lasttime, 10*time.Minute)
		}
		out := make([]Playlist, 0, len(res.Playlists))
		for _, r := range res.Playlists {
			out = append(out, convertPlaylist(r))
		}
		return out, res.More && len(out) > 0, nil
	}

	q := url.Values{}
	q.Set("cat", cat)
	q.Set("order", "hot")
	q.Set("limit", strconv.Itoa(limit))
	q.Set("offset", strconv.Itoa(offset))
	var res struct {
		Code      int           `json:"code"`
		Playlists []rawPlaylist `json:"playlists"`
		More      bool          `json:"more"`
	}
	if err := c.webGetJSON(ctx, "/api/playlist/list", q, &res); err != nil {
		return nil, false, err
	}
	out := make([]Playlist, 0, len(res.Playlists))
	for _, r := range res.Playlists {
		out = append(out, convertPlaylist(r))
	}
	return out, res.More && len(out) > 0, nil
}

type cachedPlaylistDetail struct {
	pl    Playlist
	songs []Song
}

// PlaylistDetail 获取歌单详情并并发拉取完整曲目（最多 600 首）。
func (c *Client) PlaylistDetail(ctx context.Context, id string) (Playlist, []Song, error) {
	key := "pl_detail:" + id
	if v, ok := c.cacheGet(key); ok {
		cd := v.(cachedPlaylistDetail)
		return cd.pl, cd.songs, nil
	}
	q := url.Values{}
	q.Set("id", id)
	q.Set("n", "50")
	var res struct {
		Code     int          `json:"code"`
		Playlist *rawPlaylist `json:"playlist"`
	}
	if err := c.webGetJSON(ctx, "/api/v6/playlist/detail", q, &res); err != nil {
		return Playlist{}, nil, err
	}
	if res.Playlist == nil {
		return Playlist{}, nil, fmt.Errorf("未找到该歌单（ID: %s）", id)
	}
	pl := convertPlaylist(*res.Playlist)

	var songs []Song
	if len(res.Playlist.TrackIDs) > 0 {
		ids := make([]int64, 0, min(600, len(res.Playlist.TrackIDs)))
		for _, t := range res.Playlist.TrackIDs {
			if t.ID > 0 {
				ids = append(ids, t.ID)
			}
			if len(ids) >= 600 {
				break
			}
		}
		if fetched, err := c.fetchSongDetails(ctx, ids); err == nil && len(fetched) > 0 {
			songs = fetched
		}
	}
	if len(songs) == 0 && len(res.Playlist.Tracks) > 0 {
		songs = make([]Song, 0, len(res.Playlist.Tracks))
		for _, rs := range res.Playlist.Tracks {
			songs = append(songs, convertSong(rs))
		}
	}
	c.cacheSet(key, cachedPlaylistDetail{pl: pl, songs: songs}, 3*time.Minute)
	return pl, songs, nil
}

func (c *Client) fetchSongDetails(ctx context.Context, ids []int64) ([]Song, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	const chunkSize = 200
	chunks := make([][]int64, 0, (len(ids)+chunkSize-1)/chunkSize)
	for i := 0; i < len(ids); i += chunkSize {
		end := min(len(ids), i+chunkSize)
		chunks = append(chunks, ids[i:end])
	}
	results := make([][]Song, len(chunks))
	var wg sync.WaitGroup
	for idx, ch := range chunks {
		wg.Add(1)
		go func(i int, slice []int64) {
			defer wg.Done()
			items := make([]map[string]int64, len(slice))
			for j, id := range slice {
				items[j] = map[string]int64{"id": id}
			}
			cb, _ := json.Marshal(items)
			var res struct {
				Code  int       `json:"code"`
				Songs []rawSong `json:"songs"`
			}
			if err := c.eapiJSON(ctx, "/api/v3/song/detail", map[string]any{"c": string(cb)}, &res); err == nil {
				ss := make([]Song, 0, len(res.Songs))
				for _, rs := range res.Songs {
					ss = append(ss, convertSong(rs))
				}
				results[i] = ss
			}
		}(idx, ch)
	}
	wg.Wait()

	out := make([]Song, 0, len(ids))
	for _, list := range results {
		out = append(out, list...)
	}
	return out, nil
}

// AlbumDetail 获取专辑详情与全部曲目。
func (c *Client) AlbumDetail(ctx context.Context, id string) (AlbumDetail, error) {
	key := "al_detail:" + id
	if v, ok := c.cacheGet(key); ok {
		return v.(AlbumDetail), nil
	}
	var res struct {
		Code  int       `json:"code"`
		Album *rawAlbum `json:"album"`
		Songs []rawSong `json:"songs"`
	}
	if err := c.eapiJSON(ctx, "/api/v1/album/"+id, map[string]any{}, &res); err != nil {
		return AlbumDetail{}, err
	}
	if res.Album == nil {
		return AlbumDetail{}, fmt.Errorf("未找到该专辑（ID: %s）", id)
	}
	artist, artistID := "", ""
	if res.Album.Artist != nil {
		artist = res.Album.Artist.Name
		if res.Album.Artist.ID > 0 {
			artistID = strconv.FormatInt(res.Album.Artist.ID, 10)
		}
	} else if len(res.Album.Artists) > 0 {
		artist = res.Album.Artists[0].Name
		if res.Album.Artists[0].ID > 0 {
			artistID = strconv.FormatInt(res.Album.Artists[0].ID, 10)
		}
	}
	songs := make([]Song, 0, len(res.Songs))
	for _, rs := range res.Songs {
		s := convertSong(rs)
		if s.CoverURL == "" {
			s.CoverURL = NormalizeImageURL(res.Album.PicURL, 400)
		}
		if s.Album == "" {
			s.Album = res.Album.Name
		}
		if s.AlbumID == "" {
			s.AlbumID = id
		}
		songs = append(songs, s)
	}
	out := AlbumDetail{
		ID:          id,
		Name:        res.Album.Name,
		Artist:      artist,
		ArtistID:    artistID,
		CoverURL:    NormalizeImageURL(res.Album.PicURL, 400),
		Description: res.Album.Description,
		PublishTime: res.Album.PublishTime,
		Songs:       songs,
	}
	c.cacheSet(key, out, 5*time.Minute)
	return out, nil
}

// ArtistTopSongs 获取歌手热门曲目。
func (c *Client) ArtistTopSongs(ctx context.Context, id string) (ArtistDetail, error) {
	key := "ar_top:" + id
	if v, ok := c.cacheGet(key); ok {
		return v.(ArtistDetail), nil
	}
	var res struct {
		Code   int        `json:"code"`
		Artist *rawArtist `json:"artist"`
		Songs  []rawSong  `json:"songs"`
	}
	if err := c.eapiJSON(ctx, "/api/artist/top/song", map[string]any{"id": id}, &res); err != nil {
		return ArtistDetail{}, err
	}
	songs := make([]Song, 0, len(res.Songs))
	for _, rs := range res.Songs {
		songs = append(songs, convertSong(rs))
	}
	out := ArtistDetail{ID: id, Songs: songs}
	if res.Artist != nil {
		out.Name = res.Artist.Name
		pic := res.Artist.PicURL
		if pic == "" {
			pic = res.Artist.Img1v1URL
		}
		out.CoverURL = NormalizeImageURL(pic, 400)
		out.BriefDesc = res.Artist.BriefDesc
	}
	c.cacheSet(key, out, 5*time.Minute)
	return out, nil
}

// UserPlaylists 获取当前登录用户创建和收藏的歌单。
func (c *Client) UserPlaylists(ctx context.Context) ([]Playlist, error) {
	sess := c.CurrentSession()
	if sess.UserID == "" || !c.LoggedIn() {
		return nil, ErrNotLoggedIn
	}
	var res struct {
		Code     int           `json:"code"`
		Playlist []rawPlaylist `json:"playlist"`
	}
	if err := c.eapiJSON(ctx, "/api/user/playlist", map[string]any{
		"uid":          sess.UserID,
		"limit":        60,
		"offset":       0,
		"includeVideo": false,
	}, &res); err != nil {
		return nil, err
	}
	out := make([]Playlist, 0, len(res.Playlist))
	for _, r := range res.Playlist {
		out = append(out, convertPlaylist(r))
	}
	return out, nil
}

// DailySongs 获取每日推荐歌曲。
func (c *Client) DailySongs(ctx context.Context) ([]Song, error) {
	if !c.LoggedIn() {
		return nil, ErrNotLoggedIn
	}
	var res struct {
		Code int `json:"code"`
		Data *struct {
			DailySongs []rawSong `json:"dailySongs"`
		} `json:"data"`
	}
	if err := c.eapiJSON(ctx, "/api/v3/discovery/recommend/songs", map[string]any{}, &res); err != nil {
		return nil, err
	}
	if res.Data == nil {
		return nil, nil
	}
	out := make([]Song, 0, len(res.Data.DailySongs))
	for _, rs := range res.Data.DailySongs {
		out = append(out, convertSong(rs))
	}
	return out, nil
}

// PersonalFM 获取私人漫游 FM 曲目。
func (c *Client) PersonalFM(ctx context.Context) ([]Song, error) {
	var res struct {
		Code int       `json:"code"`
		Data []rawSong `json:"data"`
	}
	if err := c.eapiJSON(ctx, "/api/v1/radio/get", map[string]any{}, &res); err != nil {
		return nil, err
	}
	out := make([]Song, 0, len(res.Data))
	for _, rs := range res.Data {
		if rs.ID > 0 {
			out = append(out, convertSong(rs))
		}
	}
	return out, nil
}

// SimiSongs 获取相似歌曲推荐。
func (c *Client) SimiSongs(ctx context.Context, songID string) ([]Song, error) {
	numID, err := strconv.ParseInt(strings.TrimSpace(songID), 10, 64)
	if err != nil || numID <= 0 {
		return nil, nil
	}
	var res struct {
		Code  int       `json:"code"`
		Songs []rawSong `json:"songs"`
	}
	if err := c.eapiJSON(ctx, "/api/v1/discovery/simiSong", map[string]any{
		"songid": numID,
		"limit":  10,
		"offset": 0,
	}, &res); err != nil {
		return nil, err
	}
	out := make([]Song, 0, len(res.Songs))
	for _, rs := range res.Songs {
		out = append(out, convertSong(rs))
	}
	return out, nil
}

// CloudSongs 获取用户音乐云盘曲目。
func (c *Client) CloudSongs(ctx context.Context, limit int) ([]Song, error) {
	if !c.LoggedIn() {
		return nil, ErrNotLoggedIn
	}
	if limit <= 0 {
		limit = 200
	}
	var res struct {
		Code int `json:"code"`
		Data []struct {
			SongID     int64    `json:"songId"`
			SongName   string   `json:"songName"`
			Artist     string   `json:"artist"`
			Album      string   `json:"album"`
			SimpleSong *rawSong `json:"simpleSong"`
		} `json:"data"`
	}
	if err := c.eapiJSON(ctx, "/api/v1/cloud/get", map[string]any{"limit": limit, "offset": 0}, &res); err != nil {
		return nil, err
	}
	out := make([]Song, 0, len(res.Data))
	for _, r := range res.Data {
		if r.SimpleSong != nil && r.SimpleSong.ID > 0 {
			s := convertSong(*r.SimpleSong)
			if s.Name == "" {
				s.Name = r.SongName
			}
			if s.Artist == "未知歌手" && r.Artist != "" {
				s.Artist = r.Artist
			}
			if s.Album == "" {
				s.Album = r.Album
			}
			out = append(out, s)
		} else if r.SongID > 0 {
			out = append(out, Song{
				ID:     strconv.FormatInt(r.SongID, 10),
				Name:   r.SongName,
				Artist: r.Artist,
				Album:  r.Album,
			})
		}
	}
	return out, nil
}

// RecentSongs 获取云端最近播放单曲列表。
func (c *Client) RecentSongs(ctx context.Context, limit int) ([]Song, error) {
	if !c.LoggedIn() {
		return nil, ErrNotLoggedIn
	}
	if limit <= 0 {
		limit = 100
	}
	var res struct {
		Code int `json:"code"`
		Data *struct {
			List []struct {
				Data *rawSong `json:"data"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := c.eapiJSON(ctx, "/api/play-record/song/list", map[string]any{"limit": limit}, &res); err != nil {
		return nil, err
	}
	if res.Data == nil {
		return nil, nil
	}
	out := make([]Song, 0, len(res.Data.List))
	for _, row := range res.Data.List {
		if row.Data != nil && row.Data.ID > 0 {
			out = append(out, convertSong(*row.Data))
		}
	}
	return out, nil
}

// Search 综合搜索单曲/歌单/专辑/歌手。
func (c *Client) Search(ctx context.Context, keyword string, typ SearchType, page, limit int) (SearchResult, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		return SearchResult{}, nil
	}
	if limit <= 0 {
		limit = 30
	}
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * limit
	form := url.Values{}
	form.Set("s", kw)
	form.Set("type", strconv.Itoa(int(typ)))
	form.Set("limit", strconv.Itoa(limit))
	form.Set("offset", strconv.Itoa(offset))

	var res struct {
		Code   int `json:"code"`
		Result *struct {
			Songs         []rawSong     `json:"songs"`
			SongCount     int           `json:"songCount"`
			Playlists     []rawPlaylist `json:"playlists"`
			PlaylistCount int           `json:"playlistCount"`
			Albums        []rawAlbum    `json:"albums"`
			AlbumCount    int           `json:"albumCount"`
			Artists       []rawArtist   `json:"artists"`
			ArtistCount   int           `json:"artistCount"`
		} `json:"result"`
	}
	if err := c.webPostJSON(ctx, "/api/cloudsearch/pc", form, &res); err != nil {
		return SearchResult{}, err
	}
	if res.Result == nil {
		return SearchResult{}, nil
	}
	var sr SearchResult
	switch typ {
	case SearchPlaylists:
		for _, r := range res.Result.Playlists {
			sr.Playlists = append(sr.Playlists, convertPlaylist(r))
		}
		sr.Total = res.Result.PlaylistCount
		sr.HasMore = offset+len(sr.Playlists) < sr.Total
	case SearchAlbums:
		for _, a := range res.Result.Albums {
			artist := ""
			if a.Artist != nil {
				artist = a.Artist.Name
			} else if len(a.Artists) > 0 {
				artist = a.Artists[0].Name
			}
			sr.Albums = append(sr.Albums, AlbumDetail{
				ID:          strconv.FormatInt(a.ID, 10),
				Name:        a.Name,
				Artist:      artist,
				CoverURL:    NormalizeImageURL(a.PicURL, 400),
				PublishTime: a.PublishTime,
			})
		}
		sr.Total = res.Result.AlbumCount
		sr.HasMore = offset+len(sr.Albums) < sr.Total
	case SearchArtists:
		for _, a := range res.Result.Artists {
			pic := a.PicURL
			if pic == "" {
				pic = a.Img1v1URL
			}
			sr.Artists = append(sr.Artists, ArtistDetail{
				ID:       strconv.FormatInt(a.ID, 10),
				Name:     a.Name,
				CoverURL: NormalizeImageURL(pic, 400),
			})
		}
		sr.Total = res.Result.ArtistCount
		sr.HasMore = offset+len(sr.Artists) < sr.Total
	default:
		for _, r := range res.Result.Songs {
			sr.Songs = append(sr.Songs, convertSong(r))
		}
		sr.Total = res.Result.SongCount
		sr.HasMore = offset+len(sr.Songs) < sr.Total
	}
	return sr, nil
}

// Suggest 获取搜索联想。
func (c *Client) Suggest(ctx context.Context, prefix string) (SearchSuggest, error) {
	p := strings.TrimSpace(prefix)
	if p == "" {
		return SearchSuggest{}, nil
	}
	form := url.Values{}
	form.Set("s", p)
	var res struct {
		Code   int `json:"code"`
		Result *struct {
			Songs     []rawSong     `json:"songs"`
			Artists   []rawArtist   `json:"artists"`
			Albums    []rawAlbum    `json:"albums"`
			Playlists []rawPlaylist `json:"playlists"`
		} `json:"result"`
	}
	if err := c.webPostJSON(ctx, "/api/search/suggest/web", form, &res); err != nil {
		return SearchSuggest{}, err
	}
	if res.Result == nil {
		return SearchSuggest{}, nil
	}
	var sg SearchSuggest
	for _, r := range res.Result.Songs {
		sg.Songs = append(sg.Songs, convertSong(r))
	}
	for _, a := range res.Result.Artists {
		sg.Artists = append(sg.Artists, ArtistDetail{ID: strconv.FormatInt(a.ID, 10), Name: a.Name})
	}
	for _, a := range res.Result.Albums {
		sg.Albums = append(sg.Albums, AlbumDetail{ID: strconv.FormatInt(a.ID, 10), Name: a.Name})
	}
	for _, pl := range res.Result.Playlists {
		sg.Playlists = append(sg.Playlists, convertPlaylist(pl))
	}
	return sg, nil
}

type rawURLItem struct {
	ID            int64  `json:"id"`
	URL           string `json:"url"`
	Br            int    `json:"br"`
	Type          string `json:"type"`
	Level         string `json:"level"`
	Code          int    `json:"code"`
	Time          int    `json:"time"`
	Fee           int    `json:"fee"`
	FreeTrialInfo *struct {
		Start int `json:"start"`
		End   int `json:"end"`
	} `json:"freeTrialInfo"`
}

func (c *Client) fetchPlayURL(ctx context.Context, songID string, level QualityLevel) (*rawURLItem, error) {
	numID, err := strconv.ParseInt(strings.TrimSpace(songID), 10, 64)
	if err != nil {
		return nil, err
	}
	encodeType := "mp3"
	switch level {
	case QualityLossless, QualityHiRes, QualityJYEffect, QualityDolby, QualitySky, QualityJYMaster:
		encodeType = "flac"
	}
	idsJSON, _ := json.Marshal([]int64{numID})
	var res struct {
		Code int          `json:"code"`
		Data []rawURLItem `json:"data"`
	}
	if err := c.eapiJSON(ctx, "/api/song/enhance/player/url/v1", map[string]any{
		"ids":        string(idsJSON),
		"level":      string(level),
		"encodeType": encodeType,
	}, &res); err != nil {
		return nil, err
	}
	for i := range res.Data {
		if res.Data[i].ID == numID {
			return &res.Data[i], nil
		}
	}
	if len(res.Data) > 0 {
		return &res.Data[0], nil
	}
	return nil, nil
}

func qualityIndex(q QualityLevel) int {
	for i, v := range QualityOrder {
		if v == q {
			return i
		}
	}
	return -1
}

// ResolvePlay 按偏好音质解析播放直链，严格遵循账号 VIP/SVIP 权限并逐档向下平滑降级。
func (c *Client) ResolvePlay(ctx context.Context, songID string, preferred QualityLevel) (PlaySource, error) {
	preferred = ParseQuality(string(preferred))
	sess := c.CurrentSession()
	if !sess.CanUseQuality(preferred) {
		preferred = QualityHigher
	}
	startIdx := qualityIndex(preferred)
	candidates := []QualityLevel{preferred}
	if startIdx >= 0 {
		for i := startIdx + 1; i < len(QualityOrder); i++ {
			lv := QualityOrder[i]
			if sess.CanUseQuality(lv) {
				candidates = append(candidates, lv)
			}
		}
	}
	hasStd := false
	for _, lv := range candidates {
		if lv == QualityStandard {
			hasStd = true
			break
		}
	}
	if !hasStd {
		candidates = append(candidates, QualityStandard)
	}

	var last *rawURLItem
	for _, lv := range candidates {
		item, err := c.fetchPlayURL(ctx, songID, lv)
		if err != nil {
			continue
		}
		if item != nil {
			last = item
		}
		if item != nil && strings.TrimSpace(item.URL) != "" {
			u := strings.TrimSpace(item.URL)
			if strings.HasPrefix(u, "http://") {
				u = "https://" + strings.TrimPrefix(u, "http://")
			}
			actual := lv
			if item.Level != "" {
				actual = ParseQuality(item.Level)
			}
			return PlaySource{
				URL:          u,
				Format:       strings.ToLower(item.Type),
				Level:        actual,
				QualityLabel: QualityShortLabel(actual),
				Bitrate:      item.Br,
				DurationSec:  (item.Time + 500) / 1000,
				IsTrial:      item.FreeTrialInfo != nil,
			}, nil
		}
	}
	if last != nil && (last.Code == -110 || last.Fee == 1 || last.Fee == 4) {
		return PlaySource{}, ErrVIPRequired
	}
	return PlaySource{}, ErrNoPlayURL
}

// Lyrics 获取并解析歌曲双语同步歌词。
func (c *Client) Lyrics(ctx context.Context, songID string) ([]LyricLine, error) {
	key := "lyric:" + songID
	if v, ok := c.cacheGet(key); ok {
		return v.([]LyricLine), nil
	}
	var res struct {
		Code int `json:"code"`
		Lrc  *struct {
			Lyric string `json:"lyric"`
		} `json:"lrc"`
		Tlyric *struct {
			Lyric string `json:"lyric"`
		} `json:"tlyric"`
	}
	if err := c.eapiJSON(ctx, "/api/song/lyric", map[string]any{
		"id": songID,
		"lv": -1,
		"tv": -1,
	}, &res); err != nil {
		return nil, err
	}
	lrc, tlyric := "", ""
	if res.Lrc != nil {
		lrc = res.Lrc.Lyric
	}
	if res.Tlyric != nil {
		tlyric = res.Tlyric.Lyric
	}
	lines := ParseLyrics(lrc, tlyric)
	c.cacheSet(key, lines, 30*time.Minute)
	return lines, nil
}

// SongComments 获取歌曲云村评论（首页合并热评）。
func (c *Client) SongComments(ctx context.Context, songID string, offset, limit int) (CommentPage, error) {
	if limit <= 0 {
		limit = 20
	}
	var res struct {
		Code  int  `json:"code"`
		Total int  `json:"total"`
		More  bool `json:"more"`
		Hot   []struct {
			CommentID  int64  `json:"commentId"`
			Content    string `json:"content"`
			Time       int64  `json:"time"`
			LikedCount int64  `json:"likedCount"`
			IPLocation *struct {
				Location string `json:"location"`
			} `json:"ipLocation"`
			User *struct {
				Nickname  string `json:"nickname"`
				AvatarURL string `json:"avatarUrl"`
			} `json:"user"`
			BeReplied []struct {
				Content string `json:"content"`
				User    *struct {
					Nickname string `json:"nickname"`
				} `json:"user"`
			} `json:"beReplied"`
		} `json:"hotComments"`
		Comments []struct {
			CommentID  int64  `json:"commentId"`
			Content    string `json:"content"`
			Time       int64  `json:"time"`
			LikedCount int64  `json:"likedCount"`
			IPLocation *struct {
				Location string `json:"location"`
			} `json:"ipLocation"`
			User *struct {
				Nickname  string `json:"nickname"`
				AvatarURL string `json:"avatarUrl"`
			} `json:"user"`
			BeReplied []struct {
				Content string `json:"content"`
				User    *struct {
					Nickname string `json:"nickname"`
				} `json:"user"`
			} `json:"beReplied"`
		} `json:"comments"`
	}
	threadID := "R_SO_4_" + songID
	if err := c.eapiJSON(ctx, "/api/v1/resource/comments/"+threadID, map[string]any{
		"limit":  limit,
		"offset": offset,
	}, &res); err != nil {
		return CommentPage{}, err
	}
	seen := map[string]bool{}
	items := make([]Comment, 0, len(res.Hot)+len(res.Comments))
	if offset == 0 {
		for _, rc := range res.Hot {
			id := strconv.FormatInt(rc.CommentID, 10)
			if seen[id] {
				continue
			}
			seen[id] = true
			cm := Comment{
				ID:        id,
				Content:   rc.Content,
				Likes:     rc.LikedCount,
				CreatedAt: rc.Time,
			}
			if rc.User != nil {
				cm.User = rc.User.Nickname
				cm.AvatarURL = NormalizeImageURL(rc.User.AvatarURL, 80)
			}
			if rc.IPLocation != nil {
				cm.Location = rc.IPLocation.Location
			}
			if len(rc.BeReplied) > 0 && rc.BeReplied[0].Content != "" {
				cm.RepliedContent = rc.BeReplied[0].Content
				if rc.BeReplied[0].User != nil {
					cm.RepliedUser = rc.BeReplied[0].User.Nickname
				}
			}
			items = append(items, cm)
		}
	}
	for _, rc := range res.Comments {
		id := strconv.FormatInt(rc.CommentID, 10)
		if seen[id] {
			continue
		}
		seen[id] = true
		cm := Comment{
			ID:        id,
			Content:   rc.Content,
			Likes:     rc.LikedCount,
			CreatedAt: rc.Time,
		}
		if rc.User != nil {
			cm.User = rc.User.Nickname
			cm.AvatarURL = NormalizeImageURL(rc.User.AvatarURL, 80)
		}
		if rc.IPLocation != nil {
			cm.Location = rc.IPLocation.Location
		}
		if len(rc.BeReplied) > 0 && rc.BeReplied[0].Content != "" {
			cm.RepliedContent = rc.BeReplied[0].Content
			if rc.BeReplied[0].User != nil {
				cm.RepliedUser = rc.BeReplied[0].User.Nickname
			}
		}
		items = append(items, cm)
	}
	return CommentPage{Items: items, Total: res.Total, HasMore: res.More && len(res.Comments) > 0}, nil
}

// IsLiked 查询歌曲是否已在红心列表中。
func (c *Client) IsLiked(songID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.likedSet[songID]
}

// LoadLikeList 拉取登录用户的红心歌曲 ID 集合。
func (c *Client) LoadLikeList(ctx context.Context) error {
	sess := c.CurrentSession()
	if sess.UserID == "" || !c.LoggedIn() {
		return nil
	}
	var res struct {
		Code int     `json:"code"`
		IDs  []int64 `json:"ids"`
	}
	if err := c.eapiJSON(ctx, "/api/song/like/get", map[string]any{"uid": sess.UserID}, &res); err != nil {
		return err
	}
	set := make(map[string]bool, len(res.IDs))
	for _, id := range res.IDs {
		set[strconv.FormatInt(id, 10)] = true
	}
	c.mu.Lock()
	c.likedSet = set
	c.likesLoaded = true
	c.mu.Unlock()
	return nil
}

// LikeSong 添加或取消歌曲红心。
func (c *Client) LikeSong(ctx context.Context, songID string, like bool) error {
	if !c.LoggedIn() {
		return ErrNotLoggedIn
	}
	likeStr := "false"
	if like {
		likeStr = "true"
	}
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := c.eapiJSON(ctx, "/api/radio/like", map[string]any{
		"trackId": songID,
		"like":    likeStr,
		"alg":     "itembased",
		"time":    25,
	}, &res); err != nil {
		return err
	}
	if res.Code != 200 {
		if res.Message != "" {
			return errors.New(res.Message)
		}
		return errors.New("红心操作失败")
	}
	c.mu.Lock()
	if like {
		c.likedSet[songID] = true
	} else {
		delete(c.likedSet, songID)
	}
	c.mu.Unlock()
	return nil
}

// SubscribePlaylist 收藏或取消收藏歌单。
func (c *Client) SubscribePlaylist(ctx context.Context, id string, subscribe bool) error {
	if !c.LoggedIn() {
		return ErrNotLoggedIn
	}
	path := "/api/playlist/unsubscribe"
	if subscribe {
		path = "/api/playlist/subscribe"
	}
	var res struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := c.eapiJSON(ctx, path, map[string]any{"id": id}, &res); err != nil {
		return err
	}
	if res.Code != 200 {
		if res.Message != "" {
			return errors.New(res.Message)
		}
		return errors.New("收藏歌单操作失败")
	}
	return nil
}
