package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket/wsjson"

	"douyin/internal/media"
)

// What the player gets of a CCTV live stream is decrypted in the app's
// WebView (#1877).
func TestCCTVLiveIsDecryptedInTheAppsWebView(t *testing.T) {
	t.Cleanup(func() { media.SetH5EDecryptNals(nil) })
	c := startCore(t, Config{})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	payload := regexp.MustCompile(`window\.__h5eDec\("([A-Za-z0-9+/=]+)"\)`)
	go func() { // the Android app's side, whose page decrypts
		for {
			var req bridgeRequest
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			p := req.Params.(map[string]any)
			m := payload.FindStringSubmatch(p["js"].(string))
			if p["url"] != "https://tv.cctv.com/" || p["blank"] != true || m == nil {
				t.Errorf("asked for page %v, blank %v", p["url"], p["blank"])
				return
			}
			nal, _ := base64.StdEncoding.DecodeString(m[1])
			nal = nal[4:] // its length
			copy(nal[1:], "decrypted")
			value, _ := json.Marshal([][]byte{nal})
			_ = wsjson.Write(context.Background(), conn, map[string]any{
				"id": req.ID, "result": map[string]any{"value": string(value), "cookies": []string{}}})
		}
	}()
	for deadline := time.Now().Add(3 * time.Second); !media.H5EAvailable(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no decryptor once the app is connected")
		}
	}

	// One TS packet: a PES of one slice, long enough to be encrypted.
	es := append([]byte{0, 0, 1, 0xE0, 0, 0, 0x80, 0, 0, 0, 0, 1, 0x65}, bytes.Repeat([]byte{0x34}, 140)...)
	pkt := append([]byte{0x47, 0x41, 0x00, 0x30, byte(183 - len(es)), 0}, bytes.Repeat([]byte{0xFF}, 182-len(es))...)
	pkt = append(pkt, es...)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4,\n1.ts\n")
			return
		}
		_, _ = w.Write(pkt)
	}))
	defer up.Close()
	u, release, err := media.ExposeCoreProxy(context.Background(), up.URL+"/ldncctvwbcd/cdrmldcctv1_1/index.m3u8", media.StreamOptions{}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	get := func(u string) []byte {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return b
	}
	list := strings.Fields(string(get(u)))
	seg := list[len(list)-1]
	if !strings.HasPrefix(seg, "http") {
		seg = u[:strings.Index(u[8:], "/")+8] + seg
	}
	if got := get(seg); len(got) != 188 || !bytes.Contains(got, []byte("\x65decrypted")) {
		t.Fatalf("the player got the encrypted picture: %q", got)
	}
}

func TestCCTVLiveH5EAvailableWithoutWebViewBridge(t *testing.T) {
	t.Cleanup(func() { media.SetH5EDecryptNals(nil) })
	_ = startCore(t, Config{})
	if !media.H5EAvailable() {
		t.Fatal("expected pure-Go wazero H5E decryptor to be available immediately on Start")
	}
}

func TestCCTVLiveWebViewStickyFallbackToWazero(t *testing.T) {
	t.Cleanup(func() { media.SetH5EDecryptNals(nil) })
	c := startCore(t, Config{})
	conn := dialWS(t, c, "/api/v1/native/bridge")
	var bridgeCalls int
	go func() {
		for {
			var req bridgeRequest
			if wsjson.Read(context.Background(), conn, &req) != nil {
				return
			}
			bridgeCalls++
			// Simulate Android 7 stock WebView (< Chrome 66) failing fast.
			_ = wsjson.Write(context.Background(), conn, map[string]any{
				"id":    req.ID,
				"error": "WebView version Chrome 52 is too old",
			})
		}
	}()
	for deadline := time.Now().Add(3 * time.Second); !c.env.bridge.Connected(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("bridge did not connect")
		}
	}
	// Replace wazero with a fast dummy decryptor isn't needed if we just verify sticky latch:
	// First call tries WebView -> fails -> latches webviewH5EFailed -> falls through to c.env.h5e.
	// Point c.env.h5e at an invalid URL so it fails fast without network; the key assertion is
	// that WebView is called ONCE and never called on the second attempt.
	c.env.h5e = media.NewWazeroH5E(t.TempDir())
	_, _ = c.decryptH5E([][]byte{{0x65, 0x01, 0x02}})
	if !c.env.webviewH5EFailed.Load() {
		t.Fatal("expected webviewH5EFailed to latch true after WebView error")
	}
	if bridgeCalls != 1 {
		t.Fatalf("expected 1 WebView attempt before latching, got %d", bridgeCalls)
	}
	// Second call must skip WebView completely.
	_, _ = c.decryptH5E([][]byte{{0x65, 0x01, 0x02}})
	if bridgeCalls != 1 {
		t.Fatalf("expected sticky fallback to skip WebView on second call, got %d calls", bridgeCalls)
	}
}
