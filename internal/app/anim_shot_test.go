package app

// TestCommentAnimShot renders a comment carrying an animated GIF and the
// picture opened from it to PNGs and looping GIFs, for a look by eye, and
// checks that the list and the viewer each showed two different frames: the
// two places #230 asked to animate. It runs only with DY_ANIM_SHOT=dir.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	colorpalette "image/color/palette"
	"image/draw"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func shotAnimation(t *testing.T) []byte {
	t.Helper()
	const w, h = 160, 160
	pal := color.Palette{
		color.RGBA{R: 214, G: 48, B: 49, A: 255},   // red
		color.RGBA{R: 82, G: 160, B: 90, A: 255},   // green
		color.RGBA{R: 52, G: 101, B: 164, A: 255},  // blue
		color.RGBA{R: 255, G: 255, B: 255, A: 255}, // white
	}
	var frames []*image.Paletted
	for i := 0; i < 3; i++ {
		f := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				f.SetColorIndex(x, y, uint8(i))
			}
		}
		cx, cy := 40+i*40, 80
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dx, dy := x-cx, y-cy
				if dx*dx+dy*dy <= 26*26 {
					f.SetColorIndex(x, y, 3)
				}
			}
		}
		frames = append(frames, f)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: frames, Delay: []int{40, 40, 40}, Config: image.Config{ColorModel: pal, Width: w, Height: h}}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func copyShot(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func cropShot(src *image.RGBA, r ui.Rect, pad int) *image.RGBA {
	rect := image.Rect(int(r.X)-pad, int(r.Y)-pad, int(r.X+r.W)+pad, int(r.Y+r.H)+pad).Intersect(src.Bounds())
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(dst, dst.Bounds(), src, rect.Min, draw.Src)
	return dst
}

func saveShot(t *testing.T, dir, name string, img *image.RGBA) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	fmt.Println("wrote", filepath.Join(dir, name))
}

func saveShotGIF(t *testing.T, dir, name string, frames []*image.RGBA) {
	t.Helper()
	out := &gif.GIF{LoopCount: 0}
	for _, f := range frames {
		pm := image.NewPaletted(f.Bounds(), colorpalette.Plan9)
		draw.FloydSteinberg.Draw(pm, pm.Bounds(), f, f.Bounds().Min)
		out.Image = append(out.Image, pm)
		out.Delay = append(out.Delay, 42)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, out); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	fmt.Println("wrote", filepath.Join(dir, name))
}

func drainShot(t *testing.T, tt *ui.Tester, posts chan func()) {
	t.Helper()
	for {
		tt.Frame()
		select {
		case fn := <-posts:
			fn()
			continue
		case <-time.After(20 * time.Millisecond):
			return
		}
	}
}

func TestCommentAnimShot(t *testing.T) {
	dir := os.Getenv("DY_ANIM_SHOT")
	if dir == "" {
		t.Skip("no DY_ANIM_SHOT")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := shotAnimation(t)
	const url = "https://fixture.test/anim.gif"
	a := withRoots(&app{pages: []*page{stub("推荐", 3)}})
	posts := make(chan func(), 64)
	a.img = newImages(func(u string) ([]byte, error) { return data, nil }, func(fn func()) { posts <- fn })
	a.sheet = &sheet{total: 1, done: true, items: []dy.Comment{{
		ID: "c1", Author: "甲", Text: "评论区的动图在动",
		Pics: []dy.CommentPic{{Thumb: url, Origin: url}},
	}}}
	tt := newTester(a)
	for i := 0; i < 50; i++ {
		drainShot(t, tt, posts)
		if _, pl := a.img.getAnimated(url, commentPicEdge); pl != nil {
			break
		}
	}
	if _, pl := a.img.getAnimated(url, commentPicEdge); pl == nil {
		t.Fatal("the list player did not load")
	}
	info, ok := tt.Access("查看评论图片")
	if !ok {
		t.Fatal("no comment picture")
	}
	var listFrames []*image.RGBA
	for i := 0; i < 3; i++ {
		tt.Frame()
		listFrames = append(listFrames, cropShot(copyShot(tt.Image()), info.Bounds, 70))
		if i < 2 {
			tt.Advance(420 * time.Millisecond)
		}
	}
	if bytes.Equal(listFrames[0].Pix, listFrames[1].Pix) {
		t.Fatal("the list showed the same frame twice")
	}
	for i, f := range listFrames {
		saveShot(t, dir, fmt.Sprintf("comment-list-%d.png", i+1), f)
	}
	saveShotGIF(t, dir, "comment-list.gif", listFrames)

	if err := tt.Click("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		drainShot(t, tt, posts)
		if _, pl := a.img.getAnimatedFull(url, commentFullEdge); pl != nil {
			break
		}
	}
	if !a.picViewer.open {
		t.Fatal("the viewer did not open")
	}
	stage, ok := tt.Access("切换图片缩放")
	if !ok {
		t.Fatal("no viewer stage")
	}
	var viewerFrames []*image.RGBA
	for i := 0; i < 3; i++ {
		tt.Frame()
		viewerFrames = append(viewerFrames, cropShot(copyShot(tt.Image()), stage.Bounds, 40))
		if i < 2 {
			tt.Advance(420 * time.Millisecond)
		}
	}
	if bytes.Equal(viewerFrames[0].Pix, viewerFrames[1].Pix) {
		t.Fatal("the viewer showed the same frame twice")
	}
	for i, f := range viewerFrames {
		saveShot(t, dir, fmt.Sprintf("comment-viewer-%d.png", i+1), f)
	}
	saveShotGIF(t, dir, "comment-viewer.gif", viewerFrames)
}
