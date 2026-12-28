package tvbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestJSModuleAPI(t *testing.T) {
	for _, api := range []string{
		"https://example.test/quickjs/site.js",
		"https://example.test/quickjs/site.mjs?rev=2",
		"./quickjs/site.js",
	} {
		if !JSModuleAPI(api) {
			t.Errorf("JSModuleAPI(%q) = false", api)
		}
	}
	for _, api := range []string{"csp_Wogg", "https://example.test/api/v1", "spider.py", ""} {
		if JSModuleAPI(api) {
			t.Errorf("JSModuleAPI(%q) = true", api)
		}
	}
}

func TestJSModuleWithJarKeepsType3EnginePath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{
			"spider":"./spider.jar",
			"sites":[
				{"key":"module","name":"Module","type":3,"api":"./source.js"},
				{"key":"jar","name":"Jar","type":3,"api":"csp_Wogg"}
			]
		}`)
	}))
	defer server.Close()

	loaded, err := New(Config{}).LoadConfig(context.Background(), server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Diag.SkippedType3 != 2 || len(loaded.Sites) != 0 {
		t.Fatalf("mixed JAR subscription should stay on T3 engine: diagnostics=%+v sites=%d",
			loaded.Diag, len(loaded.Sites))
	}
}

func TestQuickJSClassSpider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `
			import {Spider} from "catvod";
			export default class App extends Spider {
				homeContent() {
					return {class: [{type_id:"1",type_name:"Class"}], list: [{vod_id:"1",vod_name:"class style"}]};
				}
			}
		`)
	}))
	defer server.Close()
	site := Site{Key: "class", Name: "Class", Type: SiteSpider, API: server.URL + "/spider.js"}
	home, err := New(Config{}).Home(context.Background(), site)
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Categories) != 1 || len(home.Items) != 1 || home.Items[0].Title != "class style" {
		t.Fatalf("home = %+v", home)
	}
}

func TestQuickJSLocalModule(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "helper.js"),
		[]byte(`export const name = "local module";`), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, "spider.js")
	if err := os.WriteFile(entry, []byte(`
		import {name} from "./helper.js";
		export default {home() { return {class:[],list:[{vod_id:"1",vod_name:name}]}; }}
	`), 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := New(Config{}).Home(context.Background(), Site{
		Key: "local", Name: "Local", Type: SiteSpider, API: entry,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Items) != 1 || home.Items[0].Title != "local module" {
		t.Fatalf("home = %+v", home)
	}
}

func TestQuickJSSpiderRunsWithoutCompanion(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sites": []any{map[string]any{
					"key": "quick", "name": "Quick JS", "type": 3,
					"api":        server.URL + "/spider.js",
					"ext":        map[string]any{"marker": "configured"},
					"searchable": 1, "quickSearch": 1, "filterable": 1, "changeable": 1,
				}},
			})
		case "/helper.js":
			_, _ = fmt.Fprint(w, `export function card(id, name) { return {vod_id: id, vod_name: name, vod_pic: ""}; }`)
		case "/spider.js":
			_, _ = fmt.Fprint(w, `
				import {card} from "./helper.js";
				export default function () {
					let marker = "";
					return {
						init: async ext => { marker = JSON.parse(ext).marker; },
						home: async () => ({class: [{type_id:"movie",type_name:"Movie"}], list:[card("1", marker)]}),
						homeVod: async () => ({list:[card("home", marker)]}),
						category: async (tid, pg) => ({page:pg,list:[card(tid, "page-"+pg)]}),
						detail: async id => ({list:[{vod_id:id,vod_name:marker,vod_play_from:"QJS",vod_play_url:"one$http://media.test/one.m3u8"}]}),
						search: async keyword => {
							const response = await net.http(locationOrigin + "/search", {headers: {Accept:"application/json"}});
							const data = JSON.parse(response.content);
							return {list:[card(keyword, data.name)]};
						},
						play: async (flag, id) => ({parse:0,jx:0,url:id,header:{Referer:"https://example.test/"}})
					};
				}
				const locationOrigin = `+fmt.Sprintf("%q", server.URL)+`;
			`)
		case "/search":
			_, _ = fmt.Fprint(w, `{"name":"network"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := New(Config{})
	loaded, err := client.LoadConfig(context.Background(), server.URL+"/config.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Diag.SkippedType3 != 0 || len(loaded.Sites) != 1 {
		t.Fatalf("load diagnostics = %+v, sites = %d", loaded.Diag, len(loaded.Sites))
	}
	if loaded.Diag.EnabledQuickJS != 1 || !loaded.Sites[0].IsJSSpider() ||
		loaded.Sites[0].ProtocolLabel() != "JS" {
		t.Fatalf("QuickJS classification = %+v, site = %+v", loaded.Diag, loaded.Sites[0])
	}
	site := loaded.Sites[0]
	home, err := client.Home(context.Background(), site)
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Categories) != 1 || len(home.Items) != 1 || home.Items[0].Title != "configured" {
		t.Fatalf("home = %+v", home)
	}
	category, err := client.Category(context.Background(), site, "movie", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if category.Page != 2 || len(category.Items) != 1 || category.Items[0].Title != "page-2" {
		t.Fatalf("category = %+v", category)
	}
	search, err := client.Search(context.Background(), site, "love", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(search.Items) != 1 || search.Items[0].Title != "network" {
		t.Fatalf("search = %+v", search)
	}
	hits := client.SearchSites(context.Background(), []Site{site}, "all", nil)
	if len(hits) != 1 || len(hits[0].Items) != 1 || hits[0].Err != "" {
		t.Fatalf("search sites = %+v", hits)
	}
	detail, err := client.Detail(context.Background(), site, "1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Vod.Title != "configured" || len(detail.Routes) != 1 || detail.Routes[0].Episodes[0].URL != "http://media.test/one.m3u8" {
		t.Fatalf("detail = %+v", detail)
	}
	play, err := client.Play(context.Background(), site, "QJS", "https://media.test/movie.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if play.URL != "https://media.test/movie.mp4" || play.Headers["Referer"] != "https://example.test/" {
		t.Fatalf("play = %+v", play)
	}
}
