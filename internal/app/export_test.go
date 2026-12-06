package app

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

// exportGIF is a GIF of two 8x8 frames, red then blue, each showing 50 ms.
func exportGIF(t *testing.T) []byte {
	t.Helper()
	pal := color.Palette{color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	frames := make([]*image.Paletted, 2)
	for i := range frames {
		frames[i] = image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
		if i == 1 {
			for j := range frames[i].Pix {
				frames[i].Pix[j] = 1
			}
		}
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: frames, Delay: []int{5, 5}, Config: image.Config{ColorModel: pal, Width: 8, Height: 8}}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The clipboard takes a PNG: a GIF becomes its first frame, and a JPEG that
// is not a PNG at all becomes one, where writing it as it was failed.
func TestPicturePNGMakesAPNG(t *testing.T) {
	t.Parallel()
	jpgSource := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			jpgSource.SetRGBA(x, y, color.RGBA{G: 200, A: 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, jpgSource, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"gif": exportGIF(t), "jpeg": jpg.Bytes()} {
		pngData, err := picturePNG(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		img, err := png.Decode(bytes.NewReader(pngData))
		if err != nil {
			t.Fatalf("%s: not a PNG: %v", name, err)
		}
		if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 8 {
			t.Fatalf("%s: %v, want 8x8", name, b)
		}
	}
	pngData, err := picturePNG(exportGIF(t))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		t.Fatal(err)
	}
	r, _, b, _ := img.At(0, 0).RGBA()
	if r <= b {
		t.Fatalf("first frame r=%d b=%d, want the red frame", r, b)
	}
}

// The file a drag carries is the picture's own bytes, an animation's frames
// among them, written once per address.
func TestDragFileKeepsTheBytes(t *testing.T) {
	t.Parallel()
	data := exportGIF(t)
	a := &app{}
	first := a.dragFile("https://x.test/anim-file.gif", data, ".gif")
	if first == "" {
		t.Fatal("no file written")
	}
	t.Cleanup(func() { os.Remove(first) })
	if got, err := os.ReadFile(first); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("file bytes differ: %v", err)
	}
	again := a.dragFile("https://x.test/anim-file.gif", data, ".gif")
	if again != first {
		t.Fatalf("wrote %q again as %q", first, again)
	}
}

// A drag offers the file, so QQ sends a GIF whole and Word inserts it.
func TestDragDataOffersTheFile(t *testing.T) {
	t.Parallel()
	v := picViewer{dataURL: "https://x.test/anim-data.gif", data: exportGIF(t)}
	d := v.dragData(&app{})
	files, err := d.Files()
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v: %v", files, err)
	}
	t.Cleanup(func() { os.Remove(files[0]) })
	got, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(got, v.data) {
		t.Fatalf("dropped file: %v", err)
	}
	if ext := files[0][len(files[0])-4:]; ext != ".gif" {
		t.Fatalf("dropped file %q, want a .gif", files[0])
	}
	empty := picViewer{}
	if none := empty.dragData(&app{}); len(none.Formats()) != 0 {
		t.Fatalf("a picture without bytes offered %v", none.Formats())
	}
}
