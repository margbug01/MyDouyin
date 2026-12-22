package netease

import (
	"crypto/aes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEapiEncryptRoundTrip(t *testing.T) {
	cipherHex, err := EapiEncrypt("/api/nuser/account/get", map[string]any{"header": "{}"})
	if err != nil {
		t.Fatalf("EapiEncrypt failed: %v", err)
	}
	if cipherHex == "" || cipherHex != strings.ToUpper(cipherHex) {
		t.Fatalf("expected non-empty uppercase hex, got %q", cipherHex)
	}
	raw, err := hex.DecodeString(cipherHex)
	if err != nil {
		t.Fatalf("invalid hex: %v", err)
	}
	if len(raw)%aes.BlockSize != 0 {
		t.Fatalf("ciphertext length %d not multiple of %d", len(raw), aes.BlockSize)
	}
	block, err := aes.NewCipher(eapiKey)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	plain := make([]byte, len(raw))
	for i := 0; i < len(raw); i += aes.BlockSize {
		block.Decrypt(plain[i:i+aes.BlockSize], raw[i:i+aes.BlockSize])
	}
	pad := int(plain[len(plain)-1])
	if pad <= 0 || pad > aes.BlockSize {
		t.Fatalf("invalid pkcs7 pad: %d", pad)
	}
	text := string(plain[:len(plain)-pad])
	if !strings.HasPrefix(text, "/api/nuser/account/get-36cd479b6b5-") {
		t.Fatalf("unexpected decrypted payload: %q", text)
	}
}

func TestParseLyricsBilingualAndCreditFilter(t *testing.T) {
	lrc := strings.Join([]string{
		"[ti:测试歌]",
		"[00:00.00] 作词 : 张三",
		"[00:01.20] 作曲 : 李四",
		`{"t":0,"c":[{"tx":"制作人"}]}`,
		"[00:10.50]Hello world",
		"[00:15.00]Second line",
		"[00:18.00]~~~",
	}, "\n")
	tlyric := strings.Join([]string{
		"[00:10.55]你好世界",
		"[00:15.02]第二行",
	}, "\n")
	lines := ParseLyrics(lrc, tlyric)
	if len(lines) != 4 {
		t.Fatalf("expected 4 lyric lines (keeping credits, filtering meta/json/decor), got %d: %+v", len(lines), lines)
	}
	if lines[0].Text != "作词 : 张三" || lines[1].Text != "作曲 : 李四" {
		t.Fatalf("expected credit lines preserved, got %+v", lines[:2])
	}
	if lines[2].Text != "Hello world" || lines[2].Trans != "你好世界" {
		t.Fatalf("unexpected line[2]: %+v", lines[2])
	}
	if lines[3].Text != "Second line" || lines[3].Trans != "第二行" {
		t.Fatalf("unexpected line[3]: %+v", lines[3])
	}
}

func TestParseCookiePairsWithExpiresComma(t *testing.T) {
	raw := "NMTID=abc123; Expires=Wed, 23 Dec 2026 12:00:00 GMT; Path=/, MUSIC_U=secret_token_xyz; Max-Age=86400; HttpOnly"
	m := ParseCookiePairs(raw)
	if m["NMTID"] != "abc123" || m["MUSIC_U"] != "secret_token_xyz" {
		t.Fatalf("unexpected cookie map: %+v", m)
	}
	if _, bad := m["Expires"]; bad {
		t.Fatalf("should ignore Expires attribute: %+v", m)
	}
	if _, bad := m["Path"]; bad {
		t.Fatalf("should ignore Path attribute: %+v", m)
	}
}

func TestLegacySessionMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"is_authenticated":true,"cookies":[{"name":"MUSIC_U","value":"test_music_u_value"},{"name":"__csrf","value":"csrf_val"}]}`
	if err := os.WriteFile(filepath.Join(dir, legacySessionFileName), []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	c := New(Config{ProfileDir: dir})
	defer c.Close()
	if !c.LoggedIn() {
		t.Fatalf("expected migrated client to be LoggedIn")
	}
	ck := c.cookieHeader()
	if !strings.Contains(ck, "MUSIC_U=test_music_u_value") {
		t.Fatalf("missing MUSIC_U in cookieHeader: %q", ck)
	}
}

func TestQualityTiersAndPermissions(t *testing.T) {
	if len(QualityOrder) != 9 {
		t.Fatalf("len(QualityOrder) = %d, want 9", len(QualityOrder))
	}
	wantTiers := map[QualityLevel]QualityTier{
		QualityJYMaster: TierSVIP,
		QualitySky:      TierSVIP,
		QualityDolby:    TierSVIP,
		QualityJYEffect: TierVIP,
		QualityHiRes:    TierVIP,
		QualityLossless: TierVIP,
		QualityExHigh:   TierVIP,
		QualityHigher:   TierFree,
		QualityStandard: TierFree,
	}
	for _, q := range QualityOrder {
		want, ok := wantTiers[q]
		if !ok {
			t.Fatalf("unexpected quality %q in QualityOrder", q)
		}
		if got := QualityTierOf(q); got != want {
			t.Fatalf("QualityTierOf(%q) = %v, want %v", q, got, want)
		}
	}

	freeUser := Session{UserID: "1"}
	vipUser := Session{UserID: "2", IsVIP: true}
	svipUser := Session{UserID: "3", IsVIP: true, IsSVIP: true}

	for _, q := range QualityOrder {
		tier := QualityTierOf(q)
		if got := freeUser.CanUseQuality(q); got != (tier == TierFree) {
			t.Fatalf("freeUser.CanUseQuality(%q) = %v, want %v", q, got, tier == TierFree)
		}
		if got := vipUser.CanUseQuality(q); got != (tier != TierSVIP) {
			t.Fatalf("vipUser.CanUseQuality(%q) = %v, want %v", q, got, tier != TierSVIP)
		}
		if !svipUser.CanUseQuality(q) {
			t.Fatalf("svipUser.CanUseQuality(%q) = false, want true", q)
		}
	}
	if got := ParseQuality("unknown"); got != QualityHigher {
		t.Fatalf("ParseQuality(unknown) = %q, want %q", got, QualityHigher)
	}
}
