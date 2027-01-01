package core

import (
	"context"
	"fmt"
	"log"
	"time"

	"douyin/internal/media"
)

const (
	// The module only decrypts for a page of this site.
	cctvH5EPage = "https://tv.cctv.com/"
	// The script the official live player loads CNTVModule from.
	cctvH5EScript = "https://js.player.cntv.cn/creator/live.worker.js"
	// The first segment waits for that script, 4.9 MB, as well.
	cctvH5ETimeout = 40 * time.Second
)

// decryptH5E decrypts CCTV live H.264 NAL slices.
// It prefers the app's WebView when connected (zero maintenance risk if CCTV
// updates live.worker.js). If WebView is unavailable or fails (e.g. Android 7
// boxes with Chrome < 66, where NativeReverseBridge fails fast), it latches
// webviewH5EFailed for this run and routes all subsequent segments directly to
// the pure-Go wazero decryptor without waiting on WebView again.
func (c *Core) decryptH5E(nals [][]byte) ([][]byte, error) {
	if c.env != nil && c.env.bridge != nil && c.env.bridge.Connected() && !c.env.webviewH5EFailed.Load() {
		out, err := c.env.bridge.decryptH5E(nals)
		if err == nil {
			return out, nil
		}
		if c.env.h5e != nil {
			log.Printf("cctv h5e: webview decrypt failed, switching to pure-Go wazero fallback: %v", err)
			c.env.webviewH5EFailed.Store(true)
		} else {
			return nil, err
		}
	}
	if c.env != nil && c.env.h5e != nil {
		return c.env.h5e.DecryptNALs(nals)
	}
	if c.env != nil && c.env.bridge != nil {
		return c.env.bridge.decryptH5E(nals)
	}
	return nil, fmt.Errorf("cctv h5e: no decryptor available")
}

// decryptH5E decrypts the slices of CCTV's live streams in the app's WebView.
// Without it Android's decoders draw the encrypted picture as smeared
// colours, on every channel and line (#1877).
func (b *bridge) decryptH5E(nals [][]byte) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cctvH5ETimeout)
	defer cancel()
	// A page another site's script took the WebView from starts over.
	js := fmt.Sprintf(`if (typeof window.__h5eDec !== 'function') {
  await new Promise((resolve, reject) => {
    const s = document.createElement('script');
    s.src = %q;
    s.onload = resolve;
    s.onerror = () => { s.remove(); reject(new Error('cctv h5e: player script did not load')); };
    document.head.appendChild(s);
  });
  await %s;
}
return JSON.parse(await window.__h5eDec(%q));`, cctvH5EScript, media.H5EInstall, media.H5EPayload(nals))
	r, err := bridgeEval(ctx, b, cctvH5EPage, js, true)
	if err != nil {
		return nil, err
	}
	return media.ParseH5EReply(r.Value, len(nals))
}
