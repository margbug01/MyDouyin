package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// The floating download dock: while any job of 下载列表 runs, a pill at the
// window's bottom right shows the download icon and how many jobs are under
// way (迅雷's floating window). Pressed, it opens and folds a panel listing
// the jobs — the running ones with a progress bar, how far they are and the
// time left — each cancellable there, and a way to the full 下载列表.

// dlReading is one progress report of a download on its way: done of total,
// in bytes, or in HLS segments when unit is dlUnitSegments.
type dlReading struct {
	done, total int64
	unit        string
}

// dlUnitSegments is the unit of a reading that counts HLS segments fetched.
const dlUnitSegments = "seg"

// dlUnitSeconds is the unit of a reading that counts the seconds of video got
// (Bilibili's DASH download reports how much of the duration is done).
const dlUnitSeconds = "s"

// showDownload tells how a save goes: the line the job's status shows, and,
// while it runs, a measured reading of how much is done (nil when there is
// none to report).
type showDownload func(status string, reading *dlReading)

// dlProgress is a job's latest reading as the floating panel shows it: how
// far it is (bytes, or HLS segments when Unit is dlUnitSegments), how fast
// and the time left.
type dlProgress struct {
	Done, Total int64
	Unit        string
	Speed       float64       // bytes or segments a second
	ETA         time.Duration // 0 when not known yet
}

// known reports whether p has a share of a known total to show.
func (p dlProgress) known() bool { return p.Total > 0 }

// percent is how far p is, 0..100.
func (p dlProgress) percent() int {
	if p.Total <= 0 || p.Done <= 0 {
		return 0
	}
	return int(min(100, p.Done*100/p.Total))
}

// dlMeter turns the readings one download reports into the speed and time
// left the floating panel shows. Fed on the UI thread only, as the job's
// status is updated.
type dlMeter struct {
	first time.Time
	unit  string
	total int64
	speed float64
	eta   time.Duration
}

// read takes r at now and answers the job's progress with it: the speed is
// what was got over the time since the first reading, and the time left is
// that speed over what is still missing.
func (m *dlMeter) read(r dlReading, now time.Time) dlProgress {
	if m.first.IsZero() || r.unit != m.unit || r.total > 0 && r.total != m.total {
		*m = dlMeter{first: now, unit: r.unit, total: r.total}
	}
	m.eta = 0
	if el := now.Sub(m.first); el > 0 && r.done > 0 {
		m.speed = float64(r.done) / el.Seconds()
		if r.total > r.done {
			m.eta = time.Duration(float64(r.total-r.done) / m.speed * float64(time.Second))
		}
	}
	return dlProgress{Done: r.done, Total: r.total, Unit: r.unit, Speed: m.speed, ETA: m.eta}
}

// reportProgress records a reading of j saving; the meter turns it into how
// far, how fast and how long is left.
func (j *dyDownloadJob) reportProgress(r dlReading) {
	j.prog = j.meter.read(r, time.Now())
}

// resetProgress starts j's meter over, as it starts or starts over.
func (j *dyDownloadJob) resetProgress() {
	j.meter, j.prog = dlMeter{}, dlProgress{}
}

// activeDownloadCount is how many of jobs are under way: saving or queued.
func activeDownloadCount(jobs []*dyDownloadJob) int {
	n := 0
	for _, j := range jobs {
		if j.cancel != nil || j.queued {
			n++
		}
	}
	return n
}

// dlFloatDoneHold is how long the panel stays once its last job ended, its
// 已完成 row seen, before it folds back to the pill.
const dlFloatDoneHold = 2500 * time.Millisecond

// downloadFloat is the floating download dock, over whatever the window shows
// and under its dialogs: the panel while a.dl.floatOpen, and the pill while
// anything downloads or that panel is open.
func (a *app) downloadFloat(c *ui.Context) {
	jobs := a.dls().jobs
	active := activeDownloadCount(jobs)
	if active > 0 || !a.dl.floatOpen {
		a.dl.floatIdle = time.Time{}
	} else { // the panel is open with nothing left: fold a little after the last job ended
		if a.dl.floatIdle.IsZero() {
			a.dl.floatIdle = c.Now()
			c.After(dlFloatDoneHold)
		}
		if c.Now().Sub(a.dl.floatIdle) >= dlFloatDoneHold {
			a.dl.floatOpen, a.dl.floatIdle = false, time.Time{}
		}
	}
	if !a.dl.floatOpen && active == 0 {
		return
	}
	winW, _ := c.Size()
	w := float32(min(360, max(260, int(winW)-32)))
	ui.Overlay(c, func() {
		ui.Column(c.Key("dl-float")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Justify(ui.End).AlignItems(ui.End).Padding(16).Gap(8).PassThrough().Children(func() {
			if a.dl.floatOpen {
				a.downloadFloatPanel(c, w)
			}
			a.downloadFloatPill(c, active)
		})
	})
}

// dlFloatPillLabel is the pill's name: how many jobs are under way, or the
// dock itself with none.
func dlFloatPillLabel(active int) string {
	if active > 0 {
		return fmt.Sprintf("%d 个下载中", active)
	}
	return "下载任务"
}

// downloadFloatPill is the folded dock: the download icon, and how many jobs
// are under way. Pressed it opens, or folds, the panel.
func (a *app) downloadFloatPill(c *ui.Context, active int) {
	b := ui.ButtonBase(c.Key("dl-float-pill")).Height(44).PaddingX(14).Gap(8).Row().
		AlignItems(ui.Center).Radius(22).FocusRing(false).Label(tl(dlFloatPillLabel(active))).
		Tooltip(tl("下载任务")).
		Background(pal.popover).Border(1, pal.popoverBd).
		Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.35))
	if b.Hovered() {
		b.Background(pal.popoverHover)
	}
	b.Children(func() {
		ui.Icon(c, iconDownload).Size(18, 18).TextColor(pal.accent)
		if active > 0 {
			ui.Row(c.Key("dl-float-count")).Height(20).MinWidth(20).PaddingX(6).Radius(10).Center().
				Background(pal.accent).Children(func() {
				ui.Text(c, tl(fmt.Sprint(active))).FontSize(11.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
			})
		}
	})
	if b.Clicked() {
		a.dl.floatOpen = !a.dl.floatOpen
	}
}

// downloadFloatPanel lists the jobs, the latest first: what each is, its
// bar and how far it is while it saves, how long it has left, and a close
// button to cancel it. 下载列表 opens the full dialog, where a job can also be
// retried or shown in its folder.
func (a *app) downloadFloatPanel(c *ui.Context, w float32) {
	d := a.dls()
	ui.Column(c.Key("dl-float-panel")).Width(w).Padding(14).Gap(8).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).
		Shadow(0, 10, 28, -4, ui.RGBA(0, 0, 0, 0.35)).
		Label(tl("下载任务")).Children(func() {
		ui.Row(c.Key("dl-float-head")).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("下载任务")).FontSize(13.5).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine().Grow(1).MinWidth(0)
			if ui.Button(c.Key("dl-float-all"), tl("打开下载列表")).Clicked() {
				a.dl.floatOpen, a.dl.open = false, true
			}
			if iconButton(c.Key("dl-float-fold"), iconChevronDown, 14, pal.muted, "收起").Clicked() {
				a.dl.floatOpen = false
			}
		})
		if len(d.jobs) == 0 {
			ui.Text(c, tl("还没有下载任务")).TextColor(pal.muted).FontSize(12.5)
			return
		}
		ui.Scroll(c.Key("dl-float-jobs")).MaxHeight(300).Gap(10).Children(func() {
			for i := len(d.jobs) - 1; i >= 0; i-- {
				a.downloadFloatJob(c, d.jobs[i])
			}
		})
	})
}

// downloadFloatJob is one job of the floating panel.
func (a *app) downloadFloatJob(c *ui.Context, j *dyDownloadJob) {
	key := "dl-float-job:" + j.Platform + ":" + j.ID
	ui.Column(c.Key(key)).Gap(4).Children(func() {
		ui.Row(c.Key(key + ":title")).AlignItems(ui.Center).Gap(6).Children(func() {
			rawText(c, ytFirstNonEmpty(j.Title, j.Author, j.ID)).FontSize(12.5).TextColor(pal.strong).
				SingleLine().Grow(1).MinWidth(0)
			if j.cancel != nil || j.queued {
				if iconButton(c.Key(key+":cancel"), iconClose, 12, pal.muted, "取消下载").Clicked() {
					if j.cancel != nil {
						j.cancel()
					} else if j.queued {
						j.queued = false
						a.persistDownloads()
					}
				}
			}
		})
		if j.cancel != nil && j.prog.known() {
			f := float32(j.prog.percent()) / 100
			ui.Box(c.Key(key + ":bar")).Height(4).FillWidth().Radius(2).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, pal.hairline, r.H/2)
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * f, H: r.H}, pal.accent, r.H/2)
			})
		}
		ui.Text(c, tl(a.downloadFloatLine(j))).FontSize(11.5).TextColor(pal.muted).SingleLine()
	})
}

// downloadFloatLine is what a job's row says under its name: its share and
// the time left while it saves with a known total, else how it is going or
// went.
func (a *app) downloadFloatLine(j *dyDownloadJob) string {
	switch {
	case j.cancel != nil:
		if p := j.prog; p.known() {
			if p.ETA > 0 {
				return tl(fmt.Sprintf("%d%% · 剩余 %s", p.percent(), clock(p.ETA)))
			}
			return fmt.Sprintf("%d%%", p.percent())
		}
		return tl(ytFirstNonEmpty(j.status, "下载中…"))
	case j.queued:
		return tl("等待中")
	default:
		return tl(j.state())
	}
}
