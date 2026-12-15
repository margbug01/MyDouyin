package companiond

import (
	"context"
	"douyin/internal/live"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTuner(t *testing.T) {
	t.Setenv("MYDOUYIN_TUNER_ADDR", "192.168.0.10:43221")
	t.Setenv("MYDOUYIN_TUNER_CLIENT", "192.168.0.10")
	v := &iptv{dir: t.TempDir(), ctx: t.Context(), key: "test", expires: time.Now().Add(time.Hour), rooms: []live.Channel{
		{Platform: live.PlatformBili, RoomID: "7", Name: "A&B", Programme: "<live>", Group: "哔哩哔哩热门"},
		{Platform: live.PlatformDouyin, RoomID: "4", Name: "second", Group: "抖音热门"},
	}}
	mux := http.NewServeMux()
	v.registerTuner(mux, tunerPlatforms[0], "192.168.0.10:43221", make(chan struct{}, 2))
	request := func(path, ip string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://untrusted"+path, nil)
		r.RemoteAddr = ip + ":5090"
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	for _, p := range []string{"/device.xml", "/discover.json", "/lineup_status.json", "/lineup.json", "/xmltv.xml", "/auto/v101"} {
		if request(p, "192.168.0.12").Code != 404 {
			t.Fatal(p)
		}
	}
	const ip = "192.168.0.10"
	list := request("/lineup.json", ip).Body.String()
	if !strings.Contains(list, "192.168.0.10:43221/auto/v201") || !strings.Contains(list, "/auto/v101") || strings.Contains(list, "untrusted") {
		t.Fatal(list)
	}
	var guide struct {
		Channels []guideChannel   `xml:"channel"`
		Shows    []guideProgramme `xml:"programme"`
	}
	if err := xml.Unmarshal(request("/xmltv.xml", ip).Body.Bytes(), &guide); err != nil || len(guide.Channels) != 2 || len(guide.Shows) != 4 || guide.Shows[0].Title != "A&B" || guide.Shows[0].Desc != "<live>" {
		t.Fatal(err, guide)
	}
	if request("/auto/v999", ip).Code != 404 {
		t.Fatal("unknown channel")
	}
}

func TestSplitTuners(t *testing.T) {
	t.Setenv("MYDOUYIN_TUNER_CLIENT", "127.0.0.1")
	v := &iptv{dir: t.TempDir(), ctx: t.Context(), key: "test", expires: time.Now().Add(time.Hour)}
	for _, p := range tunerPlatforms[1:] {
		v.rooms = append(v.rooms, live.Channel{Platform: p.id, RoomID: "1", Name: p.name})
	}
	ids := map[string]bool{}
	for _, p := range tunerPlatforms[1:] {
		m := http.NewServeMux()
		v.registerTuner(m, p, "127.0.0.1:43223", make(chan struct{}, 2))
		get := func(path string) string {
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr = "127.0.0.1:8080"
			m.ServeHTTP(w, r)
			return w.Body.String()
		}
		var d struct{ FriendlyName, DeviceID string }
		if json.Unmarshal([]byte(get("/discover.json")), &d) != nil || d.FriendlyName != p.name || d.DeviceID == "" || ids[d.DeviceID] {
			t.Fatal(d)
		}
		ids[d.DeviceID] = true
		list := get("/lineup.json")
		if strings.Count(list, "GuideNumber") != 1 || !strings.Contains(list, p.name) || strings.Count(get("/xmltv.xml"), "<channel ") != 1 {
			t.Fatal(list)
		}
	}
}

func TestTunerStickyNumbers(t *testing.T) {
	dir := t.TempDir()
	v := &iptv{dir: dir, key: "test"}
	seen := map[int]live.Channel{}
	for i := 1; i <= 4001; i++ {
		ch := live.Channel{Platform: live.PlatformBili, RoomID: strconv.Itoa(i)}
		id := "bilibili/" + ch.RoomID
		h, _ := strconv.ParseUint(v.sign(id)[:8], 16, 32)
		n := int(h % 4000)
		if old, ok := seen[n]; ok {
			first, err := (&tuner{source: v}).savedNumbers([]live.Channel{old, ch})
			if err != nil {
				t.Fatal(err)
			}
			last, err := (&tuner{source: &iptv{dir: dir, key: "test"}}).savedNumbers([]live.Channel{ch})
			if err != nil || first[id] == first["bilibili/"+old.RoomID] || first[id] != last[id] {
				t.Fatal("number changed after removal", err)
			}
			return
		}
		seen[n] = ch
	}
	t.Fatal("expected collision")
}

func TestTunerMediaBoundary(t *testing.T) {
	p := live.PlatformHuya
	base, _ := url.Parse("https://cdn.huya.com/path/index.m3u8")
	for _, line := range []string{"http://127.0.0.1/a.ts", "//cdn.huya.com.example.org/a.ts", "file:///local", "https://user@cdn.huya.com/a.ts", "#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\na.ts"} {
		if _, err := parseSegments(p, base, "#EXTM3U\n"+line); err == nil {
			t.Error(line)
		}
	}
	list, err := parseSegments(p, base, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:42\npart.ts\n")
	if err != nil || list.first != 42 || list.urls[0] != "https://cdn.huya.com/path/part.ts" {
		t.Fatal(list, err)
	}
	if _, err := dialMedia(t.Context(), "tcp", "127.0.0.1:80"); !errors.Is(err, errMedia) {
		t.Fatal(err)
	}
}

func TestTunerChild(t *testing.T) {
	if os.Getenv("MYDOUYIN_CHILD_TEST") != "1" {
		return
	}
	packet := make([]byte, 188)
	packet[0] = 0x47
	os.Stdout.Write(packet)
	time.Sleep(time.Minute)
}

type cancelWriter struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w cancelWriter) Write(p []byte) (int, error) { w.cancel(); return w.ResponseRecorder.Write(p) }

func TestTunerReapsChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTunerChild$")
	cmd.Env = append(os.Environ(), "MYDOUYIN_CHILD_TEST=1")
	w := cancelWriter{httptest.NewRecorder(), cancel}
	serveTransport(w, cmd, cancel, func(dst io.Writer) error { <-ctx.Done(); return ctx.Err() })
	if cmd.ProcessState == nil || ctx.Err() != context.Canceled || w.Body.Len() != 188 {
		t.Fatal("child was not reaped on cancellation", ctx.Err(), w.Code)
	}
}
