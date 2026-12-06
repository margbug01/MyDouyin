package app

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// redThenBlue is an animated WebP of two 4x4 frames, red showing 250 ms and
// blue over it as long, as the WebP preview test's.
const redThenBlue = "524946468400000057454250565038580a00000002000000030000030000" +
	"414e494d06000000ffffffff0000414e4d46280000000000000000000300" +
	"00030000fa0000025650384c0f0000002f03c000000710e58ffe0722a2ff" +
	"0100414e4d4628000000000000000000030000030000fa0000005650384c" +
	"0f0000002f03c000000710d1fefe0722a2ff0100"

// testGIF is a GIF of two w by h frames, red then blue, each showing 50 ms.
func testGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	pal := color.Palette{color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	frames := make([]*image.Paletted, 2)
	for i := range frames {
		frames[i] = image.NewPaletted(image.Rect(0, 0, w, h), pal)
		if i == 1 {
			for j := range frames[i].Pix {
				frames[i].Pix[j] = 1
			}
		}
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: frames, Delay: []int{5, 5}, Config: image.Config{ColorModel: pal, Width: w, Height: h}}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// An animated WebP's frames decode one after another, blending and disposing
// as each frame says, for a player to loop.
func TestAnimatedWebPDecodesItsFrames(t *testing.T) {
	t.Parallel()
	data, err := hex.DecodeString(redThenBlue)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newWebPAnimation(data, 2)
	if err != nil {
		t.Fatal(err)
	}
	if d := a.Duration(); d != 500*time.Millisecond {
		t.Fatalf("duration %v, want 500ms", d)
	}
	for i, blue := range []bool{false, true} {
		f, err := a.Next()
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if b := f.Image.Bounds(); b.Dx() != 2 || b.Dy() != 2 {
			t.Fatalf("frame %d is %v, want 2x2", i, b)
		}
		if f.Duration != 250*time.Millisecond {
			t.Fatalf("frame %d shows %v, want 250ms", i, f.Duration)
		}
		r, _, b, _ := f.Image.At(0, 0).RGBA()
		if got := b > r; got != blue {
			t.Fatalf("frame %d blue=%v, want %v (r=%d b=%d)", i, got, blue, r, b)
		}
	}
	if _, err := a.Next(); err != io.EOF {
		t.Fatalf("after the last frame: %v, want io.EOF", err)
	}
	if err := a.Rewind(); err != nil {
		t.Fatal(err)
	}
	f, err := a.Next()
	if err != nil {
		t.Fatal(err)
	}
	if r, _, b, _ := f.Image.At(0, 0).RGBA(); r <= b {
		t.Fatalf("after Rewind r=%d b=%d, want the red first frame", r, b)
	}
}

// A frame's place in its ANMF chunk is stored halved, and its size less one,
// as the format says.
func TestWebPFrameReadsItsPlaceHalved(t *testing.T) {
	t.Parallel()
	p := make([]byte, 16+8)
	putUint24(p[0:3], 3)
	putUint24(p[3:6], 2)
	putUint24(p[6:9], 4)
	putUint24(p[9:12], 4)
	putUint24(p[12:15], 40)
	copy(p[16:], "VP8L")
	f, err := webPFrameOf(p)
	if err != nil {
		t.Fatal(err)
	}
	if f.x != 6 || f.y != 4 || f.w != 5 || f.h != 5 || f.dur != 40*time.Millisecond {
		t.Fatalf("frame at %d,%d %dx%d for %v", f.x, f.y, f.w, f.h, f.dur)
	}
}

// A GIF becomes a player of frames made the size they show, not the file's.
func TestAnimatedGIFPlaysWhereItShows(t *testing.T) {
	t.Parallel()
	p := newAnimation(testGIF(t, 8, 8), 4)
	if p == nil {
		t.Fatal("a GIF made no player")
	}
	defer p.Close()
	if w, h := p.Size(); w != 4 || h != 4 {
		t.Fatalf("player size %dx%d, want 4x4", w, h)
	}
	if !p.Loop() {
		t.Fatal("an animated picture does not loop")
	}
	if d := p.Duration(); d != 100*time.Millisecond {
		t.Fatalf("duration %v, want 100ms", d)
	}
}

// A still picture makes none.
func TestStillPictureMakesNoAnimation(t *testing.T) {
	t.Parallel()
	if p := newAnimation(testPNGBytes(t, 8, 8), 4); p != nil {
		p.Close()
		t.Fatal("a PNG made a player")
	}
}

// A comment picture asked for as one loads once, as a looping player, while a
// still one loads as its picture.
func TestCommentPicturesLoadAnimatedOrStill(t *testing.T) {
	t.Parallel()
	gifData := testGIF(t, 8, 8)
	pngData := testPNGBytes(t, 8, 8)
	var fetches atomic.Int32
	done := make(chan func(), 8)
	im := newImages(func(url string) ([]byte, error) {
		fetches.Add(1)
		if strings.HasSuffix(url, ".gif") {
			return gifData, nil
		}
		return pngData, nil
	}, func(fn func()) { done <- fn })
	defer im.clear()
	settle := func() {
		t.Helper()
		select {
		case fn := <-done:
			fn()
		case <-time.After(2 * time.Second):
			t.Fatal("the picture did not load")
		}
	}

	if bmp, pl := im.getAnimated("a.gif", 4); bmp != nil || pl != nil {
		t.Fatal("the picture showed before it loaded")
	}
	settle()
	bmp, pl := im.getAnimated("a.gif", 4)
	if bmp != nil || pl == nil {
		t.Fatalf("animated picture: bitmap %v, player %v", bmp, pl)
	}
	if w, h := pl.Size(); w != 4 || h != 4 {
		t.Fatalf("player size %dx%d, want 4x4", w, h)
	}
	if n := fetches.Load(); n != 1 {
		t.Fatalf("%d fetches, want 1", n)
	}

	if bmp, pl := im.getAnimated("a.png", 4); bmp != nil || pl != nil {
		t.Fatal("the picture showed before it loaded")
	}
	settle()
	bmp, pl = im.getAnimated("a.png", 4)
	if bmp == nil || pl != nil {
		t.Fatalf("still picture: bitmap %v, player %v", bmp, pl)
	}
}
