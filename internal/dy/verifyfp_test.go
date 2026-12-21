package dy

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"douyin/internal/sign"
)

func TestLiveSearchUsesDiskVerifyFp(t *testing.T) {
	dir := t.TempDir()
	const real = "verify_real_device_1234567890"
	cookies := []Cookie{{Name: "s_v_web_id", Value: real}}
	b, err := json.Marshal(cookies)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cookies.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}

	var got string
	c := &Client{
		configDir: dir,
		signer:    sign.New(ua),
		http: &http.Client{Transport: funcRT(func(r *http.Request) (*http.Response, error) {
			got = r.URL.Query().Get("verifyFp")
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"status_code":0,"data":[]}`)),
			}, nil
		})},
	}
	c.login.Store(&login{cookie: "sessionid=s", verifyFp: "verify_stale_random"})

	if _, err := c.callWithLogin(c.cookies(), http.MethodGet, liveSearchPath, "", ""); err != nil {
		t.Fatal(err)
	}
	if got != real {
		t.Fatalf("verifyFp = %q, want disk value %q", got, real)
	}
}
