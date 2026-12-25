package core

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

// The desktop already lets a user add custom plugin-market index URLs; the TV
// must merge the same field (carried in Douyin/settings.json by the desktop
// companion) over the official market.
func TestPluginMarketMergesSettingsSources(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"plugins":[{"id":"extra-demo","label":"Extra","version":"1.0.0","downloadUrl":"https://example.com/extra-demo-1.0.0.mdp"}]}`))
	}))
	defer srv.Close()

	c := startCore(t, Config{})
	var st Settings
	if status := call(t, c, "PUT", "/api/v1/settings", map[string]any{
		"pluginMarketURLs": []string{"  " + srv.URL + "/index.json  ", "ftp://not-a-market", srv.URL + "/index.json"},
	}, &st); status != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings status = %d", status)
	}
	want := []string{srv.URL + "/index.json"}
	if !slices.Equal(st.PluginMarketURLs, want) {
		t.Fatalf("settings sources = %v, want %v", st.PluginMarketURLs, want)
	}

	var resp struct {
		Plugins []MarketPlugin `json:"plugins"`
	}
	if status := call(t, c, "GET", "/api/v1/plugins/market", nil, &resp); status != http.StatusOK {
		t.Fatalf("GET /api/v1/plugins/market status = %d", status)
	}
	for _, p := range resp.Plugins {
		if p.ID == "extra-demo" {
			return
		}
	}
	t.Fatalf("market does not list the settings source's plugin: %+v", resp.Plugins)
}

// The desktop companion's settings file carries pluginMarketURLs; it must end
// up in the core's settings so the market above sees it.
func TestCompanionDesktopSettingsCarryMarketSources(t *testing.T) {
	raw := []byte(`{"proxyUrl":"","pluginMarketURLs":[" https://example.com/index.json ","ftp://skip"]}`)
	ds, err := parseDesktopSettings(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ds.PluginMarketURLs, []string{"https://example.com/index.json"}) {
		t.Fatalf("parsed sources = %v", ds.PluginMarketURLs)
	}

	c := startCore(t, Config{})
	if _, _, err := c.applyDesktopSettings(ds, false, false); err != nil {
		t.Fatal(err)
	}
	if got := c.env.settings.Get().PluginMarketURLs; !slices.Equal(got, []string{"https://example.com/index.json"}) {
		t.Fatalf("applied sources = %v", got)
	}
}
