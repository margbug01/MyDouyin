package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"io"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// A comment picture that animates plays where comments show it, as Douyin's
// client plays the GIFs and animated WebPs they carry (#230): its picture in
// the list and the one the viewer opens loop frame by frame, where any other
// picture keeps showing the single still the image cache decodes.
//
// These bound one animation's share of a comment list's memory: Douyin's
// animated stickers are a few hundred pixels square, well inside them, and a
// larger file shows its first frame like any other picture.
const (
	animDataMax   = 8 << 20  // the encoded animation's bytes
	animPixelsMax = 16 << 20 // its canvas's, or a GIF's logical screen's, pixels
)

// animationKind is how a picture's data animates, if it does.
type animationKind int

const (
	noAnimation animationKind = iota
	gifAnimation
	webpAnimation
)

// animationKindOf reports whether data is an animated GIF or WebP, reading its
// header only: the frames of a GIF may be one, which then plays as one still
// picture, and an animated WebP is one whose VP8X chunk, the first a WebP with
// one has, sets its animation flag.
func animationKindOf(data []byte) animationKind {
	switch {
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return gifAnimation
	case len(data) >= 30 && string(data[:4]) == "RIFF" && string(data[8:16]) == "WEBPVP8X" &&
		binary.LittleEndian.Uint32(data[16:20]) == 10 && data[20]&0x02 != 0:
		return webpAnimation
	}
	return noAnimation
}

// newAnimation returns the player of data looping, when data is an animated
// GIF or WebP within the limits above, or nil for a still picture, a file past
// them, or one that does not decode. Its caller decodes the picture as a still
// one then. It runs off the main thread, as loading a picture does; a Video
// shows the player where comments show the picture.
func newAnimation(data []byte, maxEdge int) *ui.VideoPlayer {
	if len(data) > animDataMax {
		return nil
	}
	var p *ui.VideoPlayer
	switch animationKindOf(data) {
	case gifAnimation:
		if w, h, ok := gifScreen(data); ok && int64(w)*int64(h) > animPixelsMax {
			return nil
		}
		d, err := ui.NewGIFDecoder(data)
		if err != nil {
			return nil
		}
		if p, err = ui.NewVideoPlayer(&scaledFrames{d: d, maxEdge: maxEdge}); err != nil {
			return nil
		}
	case webpAnimation:
		d, err := newWebPAnimation(data, maxEdge)
		if err != nil {
			return nil
		}
		if p, err = ui.NewVideoPlayer(d); err != nil {
			return nil
		}
	default:
		return nil
	}
	return p.SetLoop(true)
}

// gifScreen is a GIF's logical screen, the size its frames draw into, when its
// header names one: a screen of none lets the decoder take its frames' bounds.
func gifScreen(data []byte) (w, h int, ok bool) {
	if len(data) < 10 || (string(data[:6]) != "GIF87a" && string(data[:6]) != "GIF89a") {
		return 0, 0, false
	}
	return int(binary.LittleEndian.Uint16(data[6:8])), int(binary.LittleEndian.Uint16(data[8:10])), true
}

// scaledFrames scales a decoder's frames to fit maxEdge, the size the comment
// list and the viewer show: the shared GIF decoder composes them at the GIF's
// own, often larger size, and each frame a player keeps stands in memory as
// what shows it, not as what the file holds. Each frame is a copy the player
// makes, so the one buffer serves them all.
type scaledFrames struct {
	d       ui.VideoDecoder
	maxEdge int
	dst     *image.RGBA
}

func (s *scaledFrames) Next() (ui.VideoFrame, error) {
	f, err := s.d.Next()
	if err != nil {
		return f, err
	}
	s.dst = scaleFrame(s.dst, f.Image, s.maxEdge)
	return ui.VideoFrame{Image: s.dst, Duration: f.Duration}, nil
}

func (s *scaledFrames) Rewind() error { return s.d.Rewind() }

// Duration is the animation's length, for the player's, when the decoder knows
// it: the shared GIF decoder does.
func (s *scaledFrames) Duration() time.Duration {
	if d, ok := s.d.(interface{ Duration() time.Duration }); ok {
		return d.Duration()
	}
	return 0
}

// scaleFrame draws img into dst, made or remade when its size changes, scaled
// to fit maxEdge.
func scaleFrame(dst *image.RGBA, img image.Image, maxEdge int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if maxEdge > 0 && max(w, h) > maxEdge {
		s := float64(maxEdge) / float64(max(w, h))
		w, h = max(1, int(float64(w)*s+0.5)), max(1, int(float64(h)*s+0.5))
	}
	if dst == nil || dst.Bounds().Dx() != w || dst.Bounds().Dy() != h {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	}
	return dst
}

// webPAnimation decodes an animated WebP's frames, each drawn over what the
// ones before left and scaled to what shows, as browsers play it. The shared
// WebP decoder reads a still WebP only, so each frame's image data (the ALPH
// and VP8 or VP8L chunks of its ANMF chunk) is wrapped in a still WebP with a
// canvas of the frame's own size, as webPPreview wraps the first frame of an
// animation for the still picture.
type webPAnimation struct {
	frames  []webPFrame
	w, h    int
	bg      [4]byte // the ANIM chunk's background, RGBA: a disposing frame clears to it
	canvas  *image.RGBA
	dst     *image.RGBA
	next    int
	maxEdge int
}

type webPFrame struct {
	data    []byte // the frame, as the still WebP the shared decoder reads
	x, y    int
	w, h    int
	dur     time.Duration
	blend   bool // drawn over what shows, not in place of it
	dispose bool // its rect cleared before the next frame draws
}

// newWebPAnimation returns a's frames read, its canvas made, ready to decode
// them from its first; err is nil for a WebP with no animation too, which its
// caller decodes as a still picture.
func newWebPAnimation(data []byte, maxEdge int) (*webPAnimation, error) {
	if len(data) < 30 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, errors.New("webp: not a WebP")
	}
	a := &webPAnimation{maxEdge: maxEdge}
	seenVP8X := false
	for chunks := data[12:]; len(chunks) >= 8; {
		size := int(binary.LittleEndian.Uint32(chunks[4:8]))
		if size < 0 || size > len(chunks)-8 {
			break
		}
		payload := chunks[8 : 8+size]
		switch string(chunks[:4]) {
		case "VP8X":
			if len(payload) >= 10 {
				seenVP8X = true
				a.w, a.h = uint24(payload[4:7])+1, uint24(payload[7:10])+1
			}
		case "ANIM":
			if len(payload) >= 4 {
				a.bg = [4]byte{payload[2], payload[1], payload[0], payload[3]} // the chunk names BGRA
			}
		case "ANMF":
			f, err := webPFrameOf(payload)
			if err != nil {
				return nil, err
			}
			a.frames = append(a.frames, f)
		}
		chunks = chunks[8+size+size%2:]
	}
	if !seenVP8X || a.w <= 0 || a.h <= 0 || len(a.frames) == 0 {
		return nil, errors.New("webp: no animation")
	}
	if int64(a.w)*int64(a.h) > animPixelsMax {
		return nil, errors.New("webp: animation too large")
	}
	a.canvas = image.NewRGBA(image.Rect(0, 0, a.w, a.h))
	fillRGBA(a.canvas, a.bg)
	return a, nil
}

// webPFrameOf reads an ANMF chunk's payload: its frame's place, how long it
// shows, how it draws over the canvas and goes before the next, and its image
// data wrapped for the shared decoder.
func webPFrameOf(p []byte) (webPFrame, error) {
	const header = 16
	if len(p) < header+8 {
		return webPFrame{}, errors.New("webp: a frame without an image")
	}
	f := webPFrame{x: uint24(p[0:3]) * 2, y: uint24(p[3:6]) * 2} // its place, as halves
	f.w, f.h = uint24(p[6:9])+1, uint24(p[9:12])+1
	f.dur = time.Duration(uint24(p[12:15])) * time.Millisecond
	if f.dur <= 0 {
		f.dur = 100 * time.Millisecond // as a GIF frame of none shows
	}
	f.blend = p[15]&0x02 == 0
	f.dispose = p[15]&0x01 != 0
	f.data = webPFrameStill(p[header:], f.w, f.h)
	return f, nil
}

// webPFrameStill wraps frame, an ANMF chunk's image data, in a still WebP whose
// canvas is w by h: a VP8X chunk, marked with alpha when the data starts with
// an ALPH chunk, then the data's own chunks.
func webPFrameStill(frame []byte, w, h int) []byte {
	const header = 30
	still := make([]byte, header, header+len(frame))
	copy(still[0:4], "RIFF")
	copy(still[8:12], "WEBP")
	copy(still[12:16], "VP8X")
	binary.LittleEndian.PutUint32(still[16:20], 10)
	if len(frame) >= 4 && string(frame[:4]) == "ALPH" {
		still[20] = 0x10
	}
	putUint24(still[24:27], w-1)
	putUint24(still[27:30], h-1)
	still = append(still, frame...)
	binary.LittleEndian.PutUint32(still[4:8], uint32(len(still)-8))
	return still
}

func uint24(b []byte) int {
	return int(b[0]) | int(b[1])<<8 | int(b[2])<<16
}

func putUint24(b []byte, v int) {
	b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16)
}

// Next decodes the next frame over the canvas as its blending says, after
// clearing what the one before left as its disposal says, and scales the
// canvas to what shows.
func (a *webPAnimation) Next() (ui.VideoFrame, error) {
	if a.next >= len(a.frames) {
		return ui.VideoFrame{}, io.EOF
	}
	if a.next > 0 {
		a.clear(a.frames[a.next-1])
	}
	f := a.frames[a.next]
	img, err := webp.Decode(bytes.NewReader(f.data))
	if err != nil {
		return ui.VideoFrame{}, err
	}
	a.draw(img, f)
	a.next++
	return ui.VideoFrame{Image: scaleFrame(a.dst, a.canvas, a.maxEdge), Duration: f.dur}, nil
}

func (a *webPAnimation) Rewind() error {
	a.next = 0
	fillRGBA(a.canvas, a.bg)
	return nil
}

// Duration is the animation's length, for the player's.
func (a *webPAnimation) Duration() time.Duration {
	var t time.Duration
	for _, f := range a.frames {
		t += f.dur
	}
	return t
}

// draw draws img at f's place: over what shows, its transparent pixels letting
// it through, or in place of it.
func (a *webPAnimation) draw(img image.Image, f webPFrame) {
	b := img.Bounds()
	r := image.Rect(f.x, f.y, f.x+b.Dx(), f.y+b.Dy()).Intersect(a.canvas.Rect)
	if r.Empty() {
		return
	}
	op := draw.Over
	if !f.blend {
		op = draw.Src
	}
	draw.Draw(a.canvas, r, img, image.Pt(b.Min.X+r.Min.X-f.x, b.Min.Y+r.Min.Y-f.y), op)
}

// clear clears f's rect to the animation's background before the next frame
// draws, when f disposes to it.
func (a *webPAnimation) clear(f webPFrame) {
	if !f.dispose {
		return
	}
	r := image.Rect(f.x, f.y, f.x+f.w, f.y+f.h).Intersect(a.canvas.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := a.canvas.Pix[a.canvas.PixOffset(r.Min.X, y):a.canvas.PixOffset(r.Max.X, y)]
		for i := 0; i < len(row); i += 4 {
			copy(row[i:i+4], a.bg[:])
		}
	}
}

// fillRGBA fills img with c.
func fillRGBA(img *image.RGBA, c [4]byte) {
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:i+4], c[:])
	}
}
