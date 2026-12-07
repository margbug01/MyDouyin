package bili

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSponsorHashPrefix(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "BV1bY4y1v7Mb", want: "7520"},
		{input: "BV14741127BN", want: "5759"},
		{input: "bv1bY4y1v7Mb", want: "7520"},
		{input: "https://www.bilibili.com/video/BV1bY4y1v7Mb/?p=2&vd_source=abc", want: "7520"},
		{input: "  https://www.bilibili.com/video/BV14741127BN  ", want: "5759"},
		{input: "", want: ""},
		{input: "av170001", want: ""},
		{input: "BV1short", want: ""},
	}
	for _, tc := range tests {
		if got := SponsorHashPrefix(tc.input); got != tc.want {
			t.Errorf("SponsorHashPrefix(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestSponsorCategoriesAndNormalization(t *testing.T) {
	wantOrder := []string{
		"sponsor",
		"jumpscare",
		"selfpromo",
		"interaction",
		"intro",
		"outro",
		"preview",
		"poi_highlight",
		"padding",
		"music_offtopic",
		"filler",
		"exclusive_access",
	}
	if len(SponsorCategories) != len(wantOrder) {
		t.Fatalf("len(SponsorCategories) = %d, want %d", len(SponsorCategories), len(wantOrder))
	}
	for i, id := range wantOrder {
		cat := SponsorCategories[i]
		if cat.ID != id {
			t.Errorf("SponsorCategories[%d].ID = %q, want %q", i, cat.ID, id)
		}
		meta, ok := LookupSponsorCategory(id)
		if !ok || meta.ID != id {
			t.Errorf("LookupSponsorCategory(%q) = (%+v, %v), want found", id, meta, ok)
		}
		if !slices.Contains(cat.SupportedBehaviors, cat.DefaultBehavior) {
			t.Errorf("category %q default %q not in supported %v", id, cat.DefaultBehavior, cat.SupportedBehaviors)
		}
	}

	if _, ok := LookupSponsorCategory("nonexistent"); ok {
		t.Error("LookupSponsorCategory(nonexistent) = ok, want false")
	}

	if meta, _ := LookupSponsorCategory("jumpscare"); !meta.MuteOnly {
		t.Error("jumpscare should be MuteOnly")
	}
	if meta, _ := LookupSponsorCategory("poi_highlight"); !meta.POIOnly {
		t.Error("poi_highlight should be POIOnly")
	}
	if meta, _ := LookupSponsorCategory("exclusive_access"); !meta.FullOnly {
		t.Error("exclusive_access should be FullOnly")
	}

	normCases := []struct {
		category string
		behavior SponsorBehavior
		want     SponsorBehavior
	}{
		{"sponsor", SponsorBehaviorAuto, SponsorBehaviorAuto},
		{"sponsor", SponsorBehaviorManual, SponsorBehaviorManual},
		{"sponsor", SponsorBehavior("bogus"), SponsorBehaviorAuto},
		{"poi_highlight", SponsorBehaviorAuto, SponsorBehaviorManual},
		{"poi_highlight", SponsorBehaviorMark, SponsorBehaviorMark},
		{"exclusive_access", SponsorBehaviorAuto, SponsorBehaviorMark},
		{"exclusive_access", SponsorBehaviorManual, SponsorBehaviorMark},
		{"exclusive_access", SponsorBehaviorOff, SponsorBehaviorOff},
		{"unknown_category", SponsorBehaviorAuto, SponsorBehaviorOff},
	}
	for _, tc := range normCases {
		if got := NormalizeSponsorBehavior(tc.category, tc.behavior); got != tc.want {
			t.Errorf("NormalizeSponsorBehavior(%q, %q) = %q, want %q", tc.category, tc.behavior, got, tc.want)
		}
	}
}

func TestValidateSponsorServerURL(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"https://example.com/", "https://example.com"},
		{"  HTTPS://example.com///  ", "https://example.com"},
		{"http://127.0.0.1:8080/sb/", "http://127.0.0.1:8080/sb"},
		{"http://[::1]:9000/", "http://[::1]:9000"},
	}
	for _, tc := range valid {
		got, err := ValidateSponsorServerURL(tc.in)
		if err != nil {
			t.Errorf("ValidateSponsorServerURL(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ValidateSponsorServerURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"ftp://example.com",
		"javascript:alert(1)",
		"example.com",
		"/",
		"https://",
		"https://:8080",
		"https://user:pass@example.com",
		"https://example.com?foo=bar",
		"https://example.com?",
		"https://example.com#frag",
		"https://example.com#",
	}
	for _, raw := range invalid {
		if got, err := ValidateSponsorServerURL(raw); err == nil {
			t.Errorf("ValidateSponsorServerURL(%q) = %q, nil; want error", raw, got)
		}
	}
}

func TestSponsorBlockBoundaryParsingAndSorting(t *testing.T) {
	var gotPath, gotAccept, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"videoID": "BV1bY4y1v7Mb",
				"segments": [
					{
						"UUID": "z-skip",
						"cid": "564881041",
						"category": "sponsor",
						"actionType": "skip",
						"segment": [30.5, 45.25],
						"videoDuration": 300.5,
						"votes": 4,
						"locked": 1,
						"description": "  ad read  "
					},
					{
						"UUID": "a-skip-same-time",
						"cid": 564881041,
						"category": "selfpromo",
						"actionType": "skip",
						"segment": [30.5, 45.25],
						"videoDuration": 300.5,
						"votes": -1,
						"locked": false
					},
					{
						"UUID": "mute-1",
						"cid": "",
						"category": "jumpscare",
						"actionType": "mute",
						"segment": [10.0, 12.5],
						"locked": true
					},
					{
						"UUID": "poi-one-elem",
						"cid": null,
						"category": "poi_highlight",
						"actionType": "poi",
						"segment": [60.0],
						"locked": 0
					},
					{
						"UUID": "poi-two-elem",
						"cid": "564881041",
						"category": "poi_highlight",
						"actionType": "poi",
						"segment": [60.0, 60.0],
						"locked": 1
					},
					{
						"UUID": "full-1",
						"cid": "564881041",
						"category": "exclusive_access",
						"actionType": "full",
						"segment": [0, 0]
					},
					{"UUID": "bad-neg", "category": "sponsor", "actionType": "skip", "segment": [-1, 10]},
					{"UUID": "bad-order", "category": "sponsor", "actionType": "skip", "segment": [20, 10]},
					{"UUID": "bad-zero-len-skip", "category": "sponsor", "actionType": "skip", "segment": [15, 15]},
					{"UUID": "bad-zero-len-mute", "category": "jumpscare", "actionType": "mute", "segment": [15, 15]},
					{"UUID": "bad-one-elem-skip", "category": "sponsor", "actionType": "skip", "segment": [15]},
					{"UUID": "bad-null-bound", "category": "sponsor", "actionType": "skip", "segment": [null, 20]},
					{"UUID": "bad-action", "category": "sponsor", "actionType": "chapter", "segment": [1, 5]},
					{"UUID": "bad-empty-cat", "category": "", "actionType": "skip", "segment": [1, 5]},
					{"UUID": "", "category": "sponsor", "actionType": "skip", "segment": [1, 5]},
					{"UUID": "bad-overflow", "category": "sponsor", "actionType": "skip", "segment": [1, 1e12]},
					{"UUID": "bad-inf-json", "category": "sponsor", "actionType": "skip", "segment": [1, 1e309]}
				]
			}
		]`))
	}))
	defer srv.Close()

	c := NewSponsorBlockClient(SponsorBlockConfig{
		ServerURL:  srv.URL,
		HTTPClient: srv.Client(),
	})

	segs, err := c.FetchSegments(context.Background(), "https://www.bilibili.com/video/BV1bY4y1v7Mb", 564881041, true)
	if err != nil {
		t.Fatalf("FetchSegments failed: %v", err)
	}
	if gotPath != "/api/skipSegments/7520" {
		t.Errorf("request path = %q, want /api/skipSegments/7520", gotPath)
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept header = %q, want application/json", gotAccept)
	}
	if gotUA != "MyDouyin/SponsorBlock" {
		t.Errorf("User-Agent = %q, want MyDouyin/SponsorBlock", gotUA)
	}

	wantUUIDs := []string{
		"full-1",
		"mute-1",
		"a-skip-same-time",
		"z-skip",
		"poi-one-elem",
		"poi-two-elem",
	}
	if len(segs) != len(wantUUIDs) {
		t.Fatalf("got %d segments %+v, want %d", len(segs), segs, len(wantUUIDs))
	}
	for i, wantID := range wantUUIDs {
		if segs[i].UUID != wantID {
			t.Errorf("segs[%d].UUID = %q, want %q", i, segs[i].UUID, wantID)
		}
	}

	if segs[0].Action != SponsorActionFull || segs[0].Start != 0 || segs[0].End != 0 {
		t.Errorf("full segment = %+v, want full [0, 0]", segs[0])
	}
	if segs[1].Action != SponsorActionMute || segs[1].CID != 0 || !segs[1].Locked ||
		segs[1].Start != 10*time.Second || segs[1].End != 12500*time.Millisecond {
		t.Errorf("mute segment = %+v", segs[1])
	}
	if segs[2].CID != 564881041 || segs[2].Votes != -1 || segs[2].Locked {
		t.Errorf("a-skip-same-time = %+v", segs[2])
	}
	if segs[3].CID != 564881041 || segs[3].Votes != 4 || !segs[3].Locked ||
		segs[3].Start != 30500*time.Millisecond || segs[3].End != 45250*time.Millisecond ||
		segs[3].VideoDuration != 300500*time.Millisecond || segs[3].Description != "ad read" {
		t.Errorf("z-skip = %+v", segs[3])
	}
	if segs[4].Action != SponsorActionPOI || segs[4].Start != 60*time.Second || segs[4].End != 60*time.Second {
		t.Errorf("poi-one-elem = %+v, want poi [60s, 60s]", segs[4])
	}
	if segs[5].Action != SponsorActionPOI || segs[5].Start != 60*time.Second || segs[5].End != 60*time.Second || !segs[5].Locked {
		t.Errorf("poi-two-elem = %+v, want locked poi [60s, 60s]", segs[5])
	}
}

func TestSponsorBlockCIDFilteringAndCacheReuse(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"videoID": "BV1bY4y1v7Mb",
				"segments": [
					{"UUID": "p1", "cid": "101", "category": "sponsor", "actionType": "skip", "segment": [10, 20]},
					{"UUID": "p2", "cid": "202", "category": "sponsor", "actionType": "skip", "segment": [5, 15]},
					{"UUID": "legacy", "cid": "", "category": "intro", "actionType": "skip", "segment": [0, 8]}
				]
			}
		]`))
	}))
	defer srv.Close()

	c := NewSponsorBlockClient(SponsorBlockConfig{
		ServerURL:  srv.URL,
		HTTPClient: srv.Client(),
	})

	// Multi-P part 1: keeps only cid=101, excludes legacy cid=0 and cid=202.
	p1, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 101, false)
	if err != nil {
		t.Fatalf("part 1 fetch: %v", err)
	}
	if len(p1) != 1 || p1[0].UUID != "p1" {
		t.Fatalf("multi-P cid=101 got %+v, want [p1]", p1)
	}

	// Mutating caller's slice must not affect cached results.
	p1[0].UUID = "mutated"

	// Switch to part 2 (cid=202): must hit cache with zero extra HTTP requests.
	p2, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 202, false)
	if err != nil {
		t.Fatalf("part 2 fetch: %v", err)
	}
	if len(p2) != 1 || p2[0].UUID != "p2" {
		t.Fatalf("multi-P cid=202 got %+v, want [p2]", p2)
	}

	// Single-P with cid=101: keeps cid=101 plus legacy cid=0, sorted by start time.
	single, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 101, true)
	if err != nil {
		t.Fatalf("single-P fetch: %v", err)
	}
	if len(single) != 2 || single[0].UUID != "legacy" || single[1].UUID != "p1" {
		t.Fatalf("single-P cid=101 got %+v, want [legacy, p1]", single)
	}

	// cid <= 0 keeps all segments sorted.
	all, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, false)
	if err != nil {
		t.Fatalf("all-cid fetch: %v", err)
	}
	if len(all) != 3 || all[0].UUID != "legacy" || all[1].UUID != "p2" || all[2].UUID != "p1" {
		t.Fatalf("cid=0 got %+v, want [legacy, p2, p1]", all)
	}

	if got := hits.Load(); got != 1 {
		t.Errorf("HTTP requests = %d, want 1 (all CID switches served from cache)", got)
	}
}

func TestSponsorBlockEmptyAndNotFoundCached(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "404_not_found", status: http.StatusNotFound, body: "Not Found"},
		{name: "200_empty_array", status: http.StatusOK, body: "[]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewSponsorBlockClient(SponsorBlockConfig{
				ServerURL:  srv.URL,
				HTTPClient: srv.Client(),
			})
			for i := range 2 {
				segs, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 100, true)
				if err != nil {
					t.Fatalf("call %d unexpected error: %v", i+1, err)
				}
				if segs != nil {
					t.Fatalf("call %d got %+v, want nil", i+1, segs)
				}
			}
			if got := hits.Load(); got != 1 {
				t.Errorf("HTTP hits = %d, want 1", got)
			}
		})
	}
}

func TestSponsorBlockUnconfiguredAndErrors(t *testing.T) {
	var hits atomic.Int32
	c := NewSponsorBlockClient(SponsorBlockConfig{
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				hits.Add(1)
				return nil, errors.New("unexpected network call")
			}),
		},
	})
	segs, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 101, true)
	if err != nil || segs != nil {
		t.Fatalf("unconfigured FetchSegments = (%+v, %v), want (nil, nil)", segs, err)
	}
	if base, err := c.CheckHealth(context.Background()); !errors.Is(err, ErrSponsorServerUnconfigured) || base != "" {
		t.Fatalf("unconfigured CheckHealth = (%q, %v), want ('', ErrSponsorServerUnconfigured)", base, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("unconfigured client issued %d HTTP requests, want 0", hits.Load())
	}

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<html>502 bad gateway</html>`))
	}))
	defer badJSON.Close()

	cErr := NewSponsorBlockClient(SponsorBlockConfig{ServerURL: badJSON.URL, HTTPClient: badJSON.Client()})
	if _, err := cErr.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true); err == nil {
		t.Fatal("expected decode error for non-JSON body")
	}

	httpErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer httpErr.Close()

	if err := cErr.SetServerURL(httpErr.URL); err != nil {
		t.Fatalf("SetServerURL: %v", err)
	}
	if _, err := cErr.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true); err == nil {
		t.Fatal("expected HTTP 500 error")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSponsorBlockSetServerURLAndCacheInvalidation(t *testing.T) {
	var srv1Hits, srv2Hits atomic.Int32
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv1Hits.Add(1)
		_, _ = w.Write([]byte(`[{"videoID":"BV1bY4y1v7Mb","segments":[{"UUID":"s1","category":"sponsor","actionType":"skip","segment":[1,5]}]}]`))
	}))
	defer srv1.Close()

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv2Hits.Add(1)
		_, _ = w.Write([]byte(`[{"videoID":"BV1bY4y1v7Mb","segments":[{"UUID":"s2","category":"sponsor","actionType":"skip","segment":[2,6]}]}]`))
	}))
	defer srv2.Close()

	c := NewSponsorBlockClient(SponsorBlockConfig{
		ServerURL:  srv1.URL,
		HTTPClient: srv1.Client(),
	})

	segs1, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true)
	if err != nil || len(segs1) != 1 || segs1[0].UUID != "s1" {
		t.Fatalf("srv1 fetch = (%+v, %v), want [s1]", segs1, err)
	}

	// Invalid server URL must be rejected without touching existing state or cache.
	if err := c.SetServerURL("ftp://bad.example.com"); err == nil {
		t.Fatal("expected error for invalid scheme")
	}
	if _, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true); err != nil {
		t.Fatalf("cached fetch after rejected SetServerURL failed: %v", err)
	}
	if srv1Hits.Load() != 1 {
		t.Fatalf("srv1Hits = %d, want 1 (cache preserved on rejected SetServerURL)", srv1Hits.Load())
	}

	// Switch to srv2 -> invalidates cache and returns srv2 segments.
	if err := c.SetServerURL(srv2.URL + "/"); err != nil {
		t.Fatalf("SetServerURL(srv2) failed: %v", err)
	}
	segs2, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true)
	if err != nil || len(segs2) != 1 || segs2[0].UUID != "s2" {
		t.Fatalf("srv2 fetch = (%+v, %v), want [s2]", segs2, err)
	}
	if srv2Hits.Load() != 1 {
		t.Fatalf("srv2Hits = %d, want 1", srv2Hits.Load())
	}

	// Setting identical URL again must keep cache intact.
	if err := c.SetServerURL(srv2.URL); err != nil {
		t.Fatalf("repeat SetServerURL failed: %v", err)
	}
	_, _ = c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true)
	if srv2Hits.Load() != 1 {
		t.Fatalf("srv2Hits after no-op SetServerURL = %d, want 1", srv2Hits.Load())
	}

	// Clearing URL drops cache and performs zero HTTP requests.
	if err := c.SetServerURL(""); err != nil {
		t.Fatalf("SetServerURL('') failed: %v", err)
	}
	segsCleared, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true)
	if err != nil || segsCleared != nil {
		t.Fatalf("cleared fetch = (%+v, %v), want (nil, nil)", segsCleared, err)
	}
	if srv1Hits.Load() != 1 || srv2Hits.Load() != 1 {
		t.Fatalf("hits after clear = (%d, %d), want (1, 1)", srv1Hits.Load(), srv2Hits.Load())
	}
}

func TestSponsorBlockCheckHealth(t *testing.T) {
	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ready" {
			t.Errorf("unexpected health path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer unhealthy.Close()

	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ready" {
			t.Errorf("unexpected health path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer healthy.Close()

	c := NewSponsorBlockClient(SponsorBlockConfig{
		ServerURL:  healthy.URL,
		HTTPClient: healthy.Client(),
	})
	base, err := c.CheckHealth(context.Background())
	if err != nil {
		t.Fatalf("CheckHealth failed: %v", err)
	}
	if base != healthy.URL {
		t.Errorf("CheckHealth base = %q, want %q", base, healthy.URL)
	}

	cBad := NewSponsorBlockClient(SponsorBlockConfig{
		ServerURL:  unhealthy.URL,
		HTTPClient: unhealthy.Client(),
	})
	if got, err := cBad.CheckHealth(context.Background()); err == nil || got != "" {
		t.Fatalf("CheckHealth on unhealthy server = (%q, %v), want ('', error)", got, err)
	}
}

func TestSponsorBlockSetProxyAndCacheExpiry(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	c := NewSponsorBlockClient(SponsorBlockConfig{
		ServerURL:  srv.URL,
		HTTPClient: srv.Client(),
		CacheTTL:   5 * time.Minute,
	})
	c.nowFn = func() time.Time { return now }

	if err := c.SetProxy("http://127.0.0.1:7890"); err != nil {
		t.Fatalf("SetProxy valid failed: %v", err)
	}
	if err := c.SetProxy("ftp://127.0.0.1:21"); err == nil {
		t.Fatal("SetProxy invalid scheme succeeded, want error")
	}
	if err := c.SetProxy(""); err != nil {
		t.Fatalf("SetProxy clear failed: %v", err)
	}

	// Empty or non-BV input returns nil, nil without making any HTTP request.
	if segs, err := c.FetchSegments(context.Background(), "not-a-bvid", 0, true); err != nil || segs != nil {
		t.Fatalf("invalid bvid fetch = (%+v, %v), want (nil, nil)", segs, err)
	}
	if hits.Load() != 0 {
		t.Fatalf("invalid bvid triggered %d HTTP requests", hits.Load())
	}

	// Fetch caches until TTL expires.
	if _, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true); err != nil {
		t.Fatalf("initial fetch: %v", err)
	}
	now = now.Add(4 * time.Minute)
	if _, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true); err != nil {
		t.Fatalf("cached fetch: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits before TTL = %d, want 1", hits.Load())
	}

	now = now.Add(2 * time.Minute)
	if _, err := c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 0, true); err != nil {
		t.Fatalf("post-TTL fetch: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits after TTL = %d, want 2", hits.Load())
	}

	// Concurrent requests against the same client remain race-free.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.FetchSegments(context.Background(), "BV1bY4y1v7Mb", 101, true)
		}()
	}
	wg.Wait()
}

func TestSponsorBlockLive(t *testing.T) {
	serverURL := os.Getenv("BILI_BSB_TEST_SERVER")
	if os.Getenv("BILI_LIVE_TEST") != "1" || serverURL == "" {
		t.Skip("set BILI_LIVE_TEST=1 and BILI_BSB_TEST_SERVER=<url> to probe a live server")
	}
	c := NewSponsorBlockClient(SponsorBlockConfig{ServerURL: serverURL})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	srv, err := c.CheckHealth(ctx)
	if err != nil {
		t.Fatalf("CheckHealth: %v", err)
	}
	t.Logf("healthy server: %s", srv)

	segs, err := c.FetchSegments(ctx, "BV1bY4y1v7Mb", 564881041, true)
	if err != nil {
		t.Fatalf("FetchSegments: %v", err)
	}
	if len(segs) == 0 {
		t.Fatalf("expected non-empty segments for BV1bY4y1v7Mb")
	}
	t.Logf("loaded %d segments; first=%s (%s) %v..%v", len(segs), segs[0].Category, segs[0].Action, segs[0].Start, segs[0].End)
}
