package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dlMeter turns the readings of a saving download into the speed and time
// left the floating panel shows: from the first reading, and over again when
// the unit or the total changes.
func TestDLMeterSpeedAndETA(t *testing.T) {
	var m dlMeter
	t0 := time.Now()
	p1 := m.read(dlReading{done: 100, total: 1000, unit: dlUnitSegments}, t0)
	if p1.Speed != 0 || p1.ETA != 0 || p1.percent() != 10 || !p1.known() {
		t.Fatalf("first reading: %+v", p1)
	}
	// 200 segments in 5 s: 40 a second, the 800 left 20 s.
	p2 := m.read(dlReading{done: 200, total: 1000, unit: dlUnitSegments}, t0.Add(5*time.Second))
	if p2.percent() != 20 || p2.Speed != 40 || p2.ETA != 20*time.Second {
		t.Fatalf("second reading: %+v", p2)
	}
	// Bytes instead of segments start the meter over.
	p3 := m.read(dlReading{done: 50, total: 0}, t0.Add(7*time.Second))
	if p3.Speed != 0 || p3.ETA != 0 || p3.known() || p3.percent() != 0 {
		t.Fatalf("unit changed, meter not reset: %+v", p3)
	}
	// A total that turns up later starts it over too: 100 of 400 in 4 s -> 30 s left.
	p4 := m.read(dlReading{done: 100, total: 400}, t0.Add(11*time.Second))
	if p4.Speed != 0 || p4.ETA != 0 {
		t.Fatalf("new total resets the meter: %+v", p4)
	}
	p5 := m.read(dlReading{done: 160, total: 400}, t0.Add(15*time.Second))
	if p5.percent() != 40 || p5.Speed != 40 || p5.ETA != 6*time.Second {
		t.Fatalf("after the total was known: %+v", p5)
	}
}

// saveHLS reports every segment it has joined as a reading of segments done,
// so a job's floating panel can show its share and time left.
func TestSaveHLSReportsSegmentProgress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v.m3u8":
			fmt.Fprint(w, "#EXTM3U\n#EXTINF:4,\ns0.ts\n#EXTINF:4,\ns1.ts\n#EXTINF:4,\ns2.ts\n#EXT-X-ENDLIST\n")
		case "/s0.ts":
			w.Write([]byte("zero "))
		case "/s1.ts":
			w.Write([]byte("one "))
		case "/s2.ts":
			w.Write([]byte("two"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "v.mp4")
	var readings []dlReading
	var lastTitle string
	saved, err := saveHLS(context.Background(), srv.Client(), nil, srv.URL+"/v.m3u8", dst, func(status string, r *dlReading) {
		lastTitle = status
		if r != nil {
			readings = append(readings, *r)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(saved)
	if string(body) != "zero one two" || !strings.HasSuffix(saved, ".ts") {
		t.Fatalf("saved %q at %s", body, saved)
	}
	if len(readings) != 3 {
		t.Fatalf("%d readings, want 3: %+v", len(readings), readings)
	}
	for i, r := range readings {
		if r.done != int64(i+1) || r.total != 3 || r.unit != dlUnitSegments {
			t.Fatalf("reading %d: %+v", i, r)
		}
	}
	if lastTitle != "下载中 100%（3/3 段）" {
		t.Fatalf("last title %q", lastTitle)
	}
}

// While jobs save, the floating dock shows the download icon with how many
// are under way; pressed it opens the panel listing them, each with how far
// it is and the time left, and a press there cancels it or folds the panel.
func TestDownloadFloatDockListsRunningJobs(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()
	a.dl.jobs = append(a.dl.jobs,
		&dyDownloadJob{Platform: platformPlugin, ID: "jable/one", Series: "jable", Author: "MyJable", Title: "第一集",
			Dst: filepath.Join(t.TempDir(), "one.mp4"), cancel: cancel1, status: "下载中 6%（62/910 段）",
			prog: dlProgress{Done: 62, Total: 910, Unit: dlUnitSegments, ETA: 2 * time.Minute}},
		&dyDownloadJob{Platform: platformPlugin, ID: "jable/two", Series: "jable", Author: "MyJable", Title: "第二集",
			Dst: filepath.Join(t.TempDir(), "two.mp4"), cancel: cancel2, status: "正在解析播放地址…"},
		&dyDownloadJob{Platform: platformPlugin, ID: "jable/three", Series: "jable", Title: "第三集",
			Dst: filepath.Join(t.TempDir(), "three.mp4"), Completed: true},
	)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("2 个下载中") {
		t.Fatalf("pill does not count the 2 running jobs: %q", tt.Texts())
	}
	if tt.HasText("第一集") || tt.HasText("下载任务") {
		t.Fatalf("panel shows while folded: %q", tt.Texts())
	}
	if err := tt.Click("2 个下载中"); err != nil {
		t.Fatalf("click pill: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.dl.floatOpen {
		t.Fatal("pill did not open the panel")
	}
	for _, want := range []string{"下载任务", "打开下载列表", "第一集", "第二集", "第三集", "6% · 剩余 02:00", "正在解析播放地址…", "已完成"} {
		if !tt.HasText(want) {
			t.Fatalf("panel lacks %q: %q", want, tt.Texts())
		}
	}
	// The latest job's row comes first: its 取消下载 cancels job two.
	if err := tt.Click("取消下载"); err != nil {
		t.Fatalf("click cancel: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	select {
	case <-ctx2.Done():
	default:
		t.Fatal("取消下载 did not cancel the job")
	}
	if ctx1.Err() != nil {
		t.Fatal("取消下载 cancelled another job too")
	}
	// 收起 folds the panel back to the pill.
	if err := tt.Click("收起"); err != nil {
		t.Fatalf("click 收起: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if a.dl.floatOpen || tt.HasText("第一集") {
		t.Fatalf("panel did not fold: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	// 下载列表 opens the full dialog instead.
	if err := tt.Click("2 个下载中"); err != nil {
		t.Fatalf("click pill again: %v", err)
	}
	tt.Frame()
	if err := tt.Click("打开下载列表"); err != nil {
		t.Fatalf("click 打开下载列表: %v; texts %q", err, tt.Texts())
	}
	tt.Frame()
	if !a.dl.open || a.dl.floatOpen {
		t.Fatalf("打开下载列表: dialog %v, float panel %v", a.dl.open, a.dl.floatOpen)
	}
}

// Once the last job ends the open panel shows 已完成 for a moment, then folds
// and goes, as 迅雷's floating window does.
func TestDownloadFloatFoldsAfterLastJobEnds(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.dl.jobs = append(a.dl.jobs, &dyDownloadJob{Platform: platformPlugin, ID: "jable/one", Series: "jable", Title: "第一集",
		Dst: filepath.Join(t.TempDir(), "one.mp4"), cancel: cancel, status: "下载中 50%（1/2 段）",
		prog: dlProgress{Done: 1, Total: 2, Unit: dlUnitSegments}})
	a.dl.floatOpen = true
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("第一集") {
		t.Fatalf("panel not open: %q", tt.Texts())
	}
	a.dl.jobs[0].cancel, a.dl.jobs[0].Completed = nil, true
	tt.Frame()
	if !a.dl.floatOpen || !tt.HasText("已完成") {
		t.Fatalf("folded before the end was seen: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	tt.Advance(3 * time.Second)
	tt.Frame()
	if a.dl.floatOpen || tt.HasText("已完成") {
		t.Fatalf("panel stayed after its last job ended: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
}

// The dock speaks English as the rest of the window does.
func TestDownloadFloatEnglish(t *testing.T) {
	preset := uiLang()
	setUILang(langEnglish)
	defer setUILang(preset)
	for zh, want := range map[string]string{
		"下载任务": "Download tasks",
		"取消下载": "Cancel download",
	} {
		if got := tl(zh); got != want {
			t.Fatalf("%q: got %q, want %q", zh, got, want)
		}
	}
	if got := tl(fmt.Sprintf("%d 个下载中", 2)); got != "2 downloading" {
		t.Fatalf("%d 个下载中: got %q", 2, got)
	}
	if got := tl(fmt.Sprintf("%d%% · 剩余 %s", 6, "02:00")); got != "6% · 02:00 left" {
		t.Fatalf("share and time left: got %q", got)
	}
}

// Two plugin videos download at the same time — every job saves on its own
// goroutine — and the floating dock counts and lists both while they run.
func TestPluginDownloadsRunTogetherInFloatDock(t *testing.T) {
	useDownloads(t, t.TempDir())
	started := make(chan string, 4)
	release := make(chan struct{})
	env, pl := pluginDownloadEnv(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tok_av_fanren_s1_64.mp4", "/tok_av_fanren_s1_65.mp4":
			started <- r.URL.Path
			<-release
			io.WriteString(w, r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	})
	a, tt := env.a, env.tt
	p := a.activePlugin()
	j1, err := a.addPluginDownload(p, pl, "tok_av_fanren_s1_64", 64, "")
	if err != nil || j1 == nil {
		t.Fatalf("first job: %v, %+v", err, j1)
	}
	j2, err := a.addPluginDownload(p, pl, "tok_av_fanren_s1_65", 65, "")
	if err != nil || j2 == nil {
		t.Fatalf("second job: %v, %+v", err, j2)
	}
	a.runDownload(j1)
	a.runDownload(j2)
	for range 2 {
		select {
		case <-started:
		case <-time.After(giveUp):
			t.Fatal("the two downloads did not run together")
		}
	}
	if j1.cancel == nil || j2.cancel == nil {
		t.Fatalf("jobs not both under way: %v, %v", j1.cancel, j2.cancel)
	}
	tt.Frame()
	if !a.dl.floatOpen || !tt.HasText("2 个下载中") {
		t.Fatalf("dock does not count both: open=%v texts=%q", a.dl.floatOpen, tt.Texts())
	}
	close(release)
	env.wait(t, "both downloads", func() bool { return j1.Completed && j2.Completed })
	for _, j := range []*dyDownloadJob{j1, j2} {
		if body, err := os.ReadFile(j.Dst); err != nil || string(body) == "" {
			t.Fatalf("%s: %q (%v)", j.ID, body, err)
		}
	}
}

// Starting a single download unfolds the floating panel, so a press of the
// player's 下载 shows the job rather than only a toast. A batch's does not.
func TestDownloadStartUnfoldsFloatPanel(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	a.posted = make(chan func(), 8)
	j := &dyDownloadJob{Platform: platformPlugin, ID: "xhs/tok", Title: "笔记", Dst: filepath.Join(t.TempDir(), "笔记.mp4")}
	a.runDownload(j)
	if !a.dl.floatOpen {
		t.Fatal("a single download did not unfold the floating panel")
	}
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(giveUp):
		t.Fatal("download goroutine never posted")
	}
	a.dl.floatOpen = false
	b := &dyDownloadJob{Platform: platformPlugin, ID: "xhs/all", Title: "合集", Dst: filepath.Join(t.TempDir(), "合集.mp4"), batch: true}
	a.runDownload(b)
	if a.dl.floatOpen {
		t.Fatal("a batch download unfolded the floating panel")
	}
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(giveUp):
		t.Fatal("batch download goroutine never posted")
	}
}
