package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

func readProcRSSAndHWM() (rss, hwm string) {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return "n/a", "n/a"
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			rss = strings.TrimSpace(strings.TrimPrefix(line, "VmRSS:"))
		}
		if strings.HasPrefix(line, "VmHWM:") {
			hwm = strings.TrimSpace(strings.TrimPrefix(line, "VmHWM:"))
		}
	}
	return rss, hwm
}

func TestWazeroH5EColdDiscoveryAndWarmCache(t *testing.T) {
	workerPath := "/workspace/mydouyin-h5e/live.worker.js"
	jsBytes, err := os.ReadFile(workerPath)
	if err != nil {
		t.Skip("local live.worker.js fixture not present:", err)
	}
	segPath := "/workspace/mydouyin-h5e/seg_162416.ts"
	rawSeg, err := os.ReadFile(segPath)
	if err != nil {
		t.Skip("local seg_162416.ts fixture not present:", err)
	}
	refSeg, err := os.ReadFile("/workspace/mydouyin-h5e/wazero_decrypted.ts")
	if err != nil {
		t.Skip("local wazero_decrypted.ts fixture not present:", err)
	}

	cacheDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cacheDir, h5eCacheFileName), jsBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// ---- Stage 1: Cold Discovery (cache miss -> runs moejs -> saves disk cache -> drops moejs) ----
	wCold := NewWazeroH5E(cacheDir)
	defer wCold.Close()
	SetH5EDecryptNals(wCold.DecryptNALs)
	defer SetH5EDecryptNals(nil)

	tCold0 := time.Now()
	decCold, ok := decryptH5ELiveTS(rawSeg)
	tColdTotal := time.Since(tCold0)
	if !ok || !bytes.Equal(decCold, refSeg) {
		t.Fatalf("cold discovery decrypt mismatch: ok=%v len=%d/%d", ok, len(decCold), len(refSeg))
	}
	if wCold.LastInitCacheHit() {
		t.Fatal("expected cold run to be a cache miss (moejs discovery), got cache hit")
	}

	tColdSeg2 := time.Now()
	decCold2, ok := decryptH5ELiveTS(rawSeg)
	dColdSeg2 := time.Since(tColdSeg2)
	if !ok || !bytes.Equal(decCold2, refSeg) {
		t.Fatalf("cold second segment decrypt mismatch")
	}

	sum := sha256.Sum256(jsBytes)
	shaHex := hex.EncodeToString(sum[:])
	cachePath := wCold.discoveryCachePath(shaHex)
	st, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("expected discovery cache file at %s: %v", cachePath, err)
	}
	art, hit := wCold.loadDiscoveryCache(shaHex)
	if !hit {
		t.Fatalf("failed to reload saved discovery cache")
	}
	t.Logf("[COLD] total(discovery+init+seg1)=%s seg2=%s cacheFile=%s (%d bytes)",
		tColdTotal, dColdSeg2, filepath.Base(cachePath), st.Size())
	t.Logf("[DISCOVERED] wasm=%dB memPages=%d..%d tbl=%d..%d globals=%d tagPtr=%d exports={malloc:%s free:%s update:%s dec1..8:%v} imports=%v",
		len(art.WasmBytes), art.MemMin, art.MemMax, art.TblMin, art.TblMax, len(art.Globals), art.TagPtr,
		art.ExportJsMalloc, art.ExportJsFree, art.ExportUpdate, art.ExportLiveDec[1:], art.HostImports)
	art = nil

	_ = wCold.Close()
	debug.FreeOSMemory()
	rssAfterCold, hwmAfterCold := readProcRSSAndHWM()
	t.Logf("[COLD] after Close+FreeOSMemory: VmRSS=%s VmHWM=%s", rssAfterCold, hwmAfterCold)

	// ---- Stage 2: Warm Start (cache hit -> ZERO moejs -> pure wazero + disk compilation cache) ----
	wWarm := NewWazeroH5E(cacheDir)
	wWarm.idleTimeout = 150 * time.Millisecond
	defer wWarm.Close()
	SetH5EDecryptNals(wWarm.DecryptNALs)

	tWarmInit0 := time.Now()
	wWarm.mu.Lock()
	err = wWarm.initLocked()
	wWarm.mu.Unlock()
	tWarmInit := time.Since(tWarmInit0)
	if err != nil {
		t.Fatalf("warm init failed: %v", err)
	}
	if !wWarm.LastInitCacheHit() {
		t.Fatal("expected warm run to hit discovery cache without invoking moejs")
	}

	tWarmDec0 := time.Now()
	decWarm, ok := decryptH5ELiveTS(rawSeg)
	tWarmDec := time.Since(tWarmDec0)
	if !ok || !bytes.Equal(decWarm, refSeg) {
		t.Fatalf("warm cache decrypt mismatch: ok=%v len=%d/%d", ok, len(decWarm), len(refSeg))
	}

	debug.FreeOSMemory()
	rssWarm, hwmWarm := readProcRSSAndHWM()
	t.Logf("[WARM] init(cache+wasmCache)=%s decrypt(554KB)=%s BYTE-IDENTICAL=true VmRSS=%s VmHWM=%s",
		tWarmInit, tWarmDec, rssWarm, hwmWarm)

	// ---- Stage 3: Idle Auto-Release & Transparent Re-init ----
	time.Sleep(250 * time.Millisecond)
	wWarm.mu.Lock()
	released := wWarm.inst == nil
	wWarm.mu.Unlock()
	if !released {
		t.Fatal("expected idle timer to release wazero instance")
	}
	decAfterIdle, ok := decryptH5ELiveTS(rawSeg)
	if !ok || !bytes.Equal(decAfterIdle, refSeg) {
		t.Fatalf("re-init after idle release decrypt mismatch")
	}
	if !wWarm.LastInitCacheHit() {
		t.Fatal("expected re-init after idle release to hit warm cache")
	}
	t.Logf("[IDLE] auto-released and transparently re-initialized from warm cache")
}
