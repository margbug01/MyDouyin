//go:build linux && !android

package media

import (
	"image"
	"io"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestEnvTruthy(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"1", "true", "TRUE", "yes", "on", " 1 "} {
		if !envTruthy(v) {
			t.Fatalf("envTruthy(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"", "0", "false", "no", "off"} {
		if envTruthy(v) {
			t.Fatalf("envTruthy(%q) = true, want false", v)
		}
	}
}

func TestLinuxHWCodecProbe(t *testing.T) {
	t.Logf("detected: PreferH264=%v HEVC=%v AV1=%v SABR_AV1=%v",
		PreferH264, SupportsHEVCHardware(), SupportsAV1Hardware(), SABRSupportsAV1())
	if PreferH264 != !SupportsHEVCHardware() {
		t.Fatalf("PreferH264=%v does not match !SupportsHEVCHardware()=%v", PreferH264, !SupportsHEVCHardware())
	}
}

type oneFrameDecoder struct {
	sent bool
}

func (d *oneFrameDecoder) Next() (ui.VideoFrame, error) {
	if d.sent {
		return ui.VideoFrame{}, io.EOF
	}
	d.sent = true
	return ui.VideoFrame{
		Image:    image.NewRGBA(image.Rect(0, 0, 2, 2)),
		Duration: 33 * time.Millisecond,
	}, nil
}

func (d *oneFrameDecoder) Rewind() error {
	d.sent = false
	return nil
}

func TestLiveSyncReappliesMuteAndVolumeOnReady(t *testing.T) {
	vp, err := ui.NewVideoPlayer(&oneFrameDecoder{})
	if err != nil {
		t.Fatalf("NewVideoPlayer: %v", err)
	}
	defer vp.Close()
	vp.Pause()

	l := newLive(vp, nil, true, StreamOptions{})
	defer l.Close()

	l.SetMuted(false)
	l.SetVolume(0.75)
	l.Play()

	// Simulate GStreamer latching muted/zero volume while prerolling before
	// Ready() is observed by Sync().
	vp.SetMuted(true)
	vp.SetVolume(0)

	l.Sync()

	if vp.Muted() {
		t.Fatal("expected Live.Sync to re-apply unmuted state when player becomes ready")
	}
	if got := vp.Volume(); got != 0.75 {
		t.Fatalf("vp.Volume() = %v, want 0.75", got)
	}
}

func TestLiveCloseAsyncAndShutdown(t *testing.T) {
	vp, err := ui.NewVideoPlayer(&oneFrameDecoder{})
	if err != nil {
		t.Fatalf("NewVideoPlayer: %v", err)
	}
	vp.SetMuted(true)
	vp.Pause()

	l := newLive(vp, nil, true, StreamOptions{})
	if err := l.Close(); err != nil {
		t.Fatalf("Live.Close: %v", err)
	}
	if vp.Muted() {
		t.Fatal("expected Live.Close to clear Muted before async teardown")
	}
	if !ShutdownPlayback(2 * time.Second) {
		t.Fatal("ShutdownPlayback timed out")
	}
}

func TestPromotedGStreamerFeatures(t *testing.T) {
	t.Parallel()
	got := promotedGStreamerFeatures("vulkanh265dec:MAX, vulkanav1dec:0, vulkanh264dec:none, badentry")
	if !got["vulkanh265dec"] {
		t.Fatal("expected vulkanh265dec to be promoted")
	}
	if got["vulkanav1dec"] || got["vulkanh264dec"] {
		t.Fatalf("unexpected zero/none rank promotions: %+v", got)
	}
}

func TestParseGStreamerHWDecoders(t *testing.T) {
	t.Parallel()
	if h, a := parseGStreamerHWDecoders("vaapi", "  vaapih265dec: ...\n  vaapiav1dec: ...\n", nil); !h || !a {
		t.Fatalf("vaapi = (%v, %v), want (true, true)", h, a)
	}
	if h, a := parseGStreamerHWDecoders("vulkan", "  vulkanh265dec: ...\n  vulkanav1dec: ...\n", nil); h || a {
		t.Fatalf("unpromoted vulkan = (%v, %v), want (false, false)", h, a)
	}
	promoted := promotedGStreamerFeatures("vulkanh265dec:MAX")
	if h, a := parseGStreamerHWDecoders("vulkan", "  vulkanh265dec: ...\n  vulkanav1dec: ...\n", promoted); !h || a {
		t.Fatalf("promoted vulkan = (%v, %v), want (true, false)", h, a)
	}
}
