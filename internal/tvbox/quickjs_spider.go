package tvbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"
	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

const (
	quickJSMemoryLimit = 128 << 20
	quickJSMaxModule   = 8 << 20
	quickJSCallTimeout = 30 * time.Second
)

type quickJSManager struct {
	client   *Client
	importer *moejs.Importer

	mu      sync.Mutex
	modules map[string]*moejs.Module
	catvod  *moejs.Module

	kvMu sync.RWMutex
	kv   map[string]string
}

type quickJSWorker struct {
	runtime *moejs.Runtime
	loop    *eventloop.Loop
	api     *webapi.API
	spider  moejs.Value
	makeApp moejs.Value
}

func (c *Client) quickJS() *quickJSManager {
	c.quickOnce.Do(func() {
		m := &quickJSManager{
			client:  c,
			modules: make(map[string]*moejs.Module),
			kv:      make(map[string]string),
		}
		m.importer = &moejs.Importer{Resolve: m.resolve}
		c.quick = m
	})
	return c.quick
}

func (m *quickJSManager) resolve(ref moejs.Referrer, specifier string) (*moejs.Module, error) {
	if strings.TrimSpace(specifier) == "catvod" {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.catvod == nil {
			module, err := moejs.Compile("catvod", quickJSCatvodModule)
			if err != nil {
				return nil, err
			}
			m.catvod = module
		}
		return m.catvod, nil
	}
	return m.loadModule(context.Background(), m.resolveURL(ref, specifier))
}

func (m *quickJSManager) resolveURL(ref moejs.Referrer, specifier string) string {
	raw := strings.TrimSpace(specifier)
	if ref == nil || ref.Name() == "" {
		return raw
	}
	if filepath.IsAbs(ref.Name()) {
		if parsed, err := url.Parse(raw); err != nil || parsed.Scheme != "" {
			return raw
		}
		return filepath.Clean(filepath.Join(filepath.Dir(ref.Name()), filepath.FromSlash(raw)))
	}
	base, err := url.Parse(ref.Name())
	if err != nil {
		return raw
	}
	next, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return base.ResolveReference(next).String()
}

func (m *quickJSManager) loadModule(ctx context.Context, rawURL string) (*moejs.Module, error) {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	key, localPath := u.String(), ""
	if u.Scheme == "file" {
		localPath = filepath.FromSlash(u.Path)
		key = filepath.Clean(localPath)
	} else if u.Scheme == "" && filepath.IsAbs(rawURL) {
		localPath = filepath.Clean(rawURL)
		key = localPath
	} else if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("tvbox: QuickJS module URL is not HTTP(S) or a local absolute path: %q", rawURL)
	}
	m.mu.Lock()
	if compiled := m.modules[key]; compiled != nil {
		m.mu.Unlock()
		return compiled, nil
	}
	m.mu.Unlock()

	var data []byte
	if localPath != "" {
		var file *os.File
		file, err = os.Open(localPath)
		if err == nil {
			defer file.Close()
			data, err = io.ReadAll(io.LimitReader(file, quickJSMaxModule+1))
		}
	} else {
		loadCtx, cancel := context.WithTimeout(ctx, quickJSCallTimeout)
		defer cancel()
		req, requestErr := http.NewRequestWithContext(loadCtx, http.MethodGet, key, nil)
		if requestErr != nil {
			return nil, requestErr
		}
		req.Header.Set("User-Agent", m.client.ua)
		resp, requestErr := m.client.api.Do(req)
		if requestErr != nil {
			return nil, fmt.Errorf("tvbox: load QuickJS module %s: %w", key, requestErr)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			return nil, fmt.Errorf("tvbox: load QuickJS module %s: HTTP %d", key, resp.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, quickJSMaxModule+1))
	}
	if err != nil {
		return nil, fmt.Errorf("tvbox: load QuickJS module %s: %w", key, err)
	}
	if len(data) > quickJSMaxModule {
		return nil, fmt.Errorf("tvbox: QuickJS module %s exceeds %d bytes", key, quickJSMaxModule)
	}
	compiled, err := moejs.Compile(key, string(data))
	if err != nil {
		return nil, fmt.Errorf("tvbox: compile QuickJS module %s: %w", key, err)
	}

	m.mu.Lock()
	if existing := m.modules[key]; existing != nil {
		m.mu.Unlock()
		return existing, nil
	}
	m.modules[key] = compiled
	m.mu.Unlock()
	return compiled, nil
}

func (m *quickJSManager) envGet(key, fallback string) string {
	m.kvMu.RLock()
	value, ok := m.kv[key]
	m.kvMu.RUnlock()
	if ok {
		return value
	}
	return fallback
}

func (m *quickJSManager) envSet(key, value string) {
	m.kvMu.Lock()
	m.kv[key] = value
	m.kvMu.Unlock()
}

func (m *quickJSManager) envDelete(key string) {
	m.kvMu.Lock()
	delete(m.kv, key)
	m.kvMu.Unlock()
}

func (c *Client) quickJSSpiderCall(ctx context.Context, site Site, method string, fields map[string]string) ([]byte, error) {
	manager := c.quickJS()
	entry, err := manager.loadModule(ctx, site.API)
	if err != nil {
		return nil, err
	}
	worker, err := manager.newWorker(ctx, entry, site)
	if err != nil {
		return nil, err
	}
	defer worker.close()

	calls := quickJSCalls(method, fields)
	value, err := worker.call(ctx, calls...)
	if err != nil {
		return nil, fmt.Errorf("tvbox: QuickJS %s %s: %w", site.Name, method, err)
	}
	out, err := worker.runtime.ToGo(value)
	if err != nil {
		return nil, fmt.Errorf("tvbox: QuickJS %s result: %w", site.Name, err)
	}
	if text, ok := out.(string); ok {
		return []byte(text), nil
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("tvbox: encode QuickJS %s result: %w", site.Name, err)
	}
	return data, nil
}

type quickJSCall struct {
	name string
	args []any
}

func quickJSCalls(method string, fields map[string]string) []quickJSCall {
	switch method {
	case "homeContent":
		filter := fields["filter"] == "true"
		return []quickJSCall{{name: "home", args: []any{filter}}, {name: "homeContent", args: []any{filter}}}
	case "homeVideoContent":
		return []quickJSCall{{name: "homeVod"}, {name: "homeVideoContent"}}
	case "categoryContent":
		page, _ := strconv.Atoi(fields["pg"])
		extend := any(map[string]any{})
		if raw := strings.TrimSpace(fields["extend"]); raw != "" {
			_ = json.Unmarshal([]byte(raw), &extend)
		}
		args := []any{fields["tid"], max(1, page), fields["filter"] == "true", extend}
		return []quickJSCall{{name: "category", args: args}, {name: "categoryContent", args: args}}
	case "detailContent":
		return []quickJSCall{
			{name: "detail", args: []any{fields["id"]}},
			{name: "detailContent", args: []any{[]string{fields["id"]}}},
		}
	case "searchContent":
		page, _ := strconv.Atoi(fields["pg"])
		args := []any{fields["wd"], fields["quick"] == "true", max(1, page)}
		return []quickJSCall{{name: "search", args: args}, {name: "searchContent", args: args}}
	case "playerContent":
		args := []any{fields["flag"], fields["id"]}
		return []quickJSCall{{name: "play", args: args}, {name: "playerContent", args: args}}
	case "action":
		return []quickJSCall{{name: "action", args: []any{fields["action"]}}}
	default:
		return []quickJSCall{{name: method}}
	}
}

func (m *quickJSManager) newWorker(ctx context.Context, entry *moejs.Module, site Site) (*quickJSWorker, error) {
	linked, err := moejs.Link(entry, m.resolve)
	if err != nil {
		return nil, fmt.Errorf("tvbox: link QuickJS module %s: %w", entry.Name(), err)
	}
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit: quickJSMemoryLimit,
		Importer:    m.importer,
	})
	loop, err := eventloop.New(rt, eventloop.Options{})
	if err != nil {
		return nil, err
	}
	api, err := webapi.Install(loop, webapi.Options{Client: m.client.api, Context: ctx})
	if err != nil {
		loop.Terminate()
		return nil, err
	}
	w := &quickJSWorker{runtime: rt, loop: loop, api: api}
	fail := func(err error) (*quickJSWorker, error) {
		w.close()
		return nil, err
	}
	if err := rt.SetGlobal("ENV", m.envGlobals()); err != nil {
		return fail(err)
	}
	if err := rt.SetGlobal("local", m.localGlobals()); err != nil {
		return fail(err)
	}
	if err := rt.SetGlobal("pdfa", moejs.NativeFunc(quickJSPdfa)); err != nil {
		return fail(err)
	}
	if err := rt.SetGlobal("pdfh", moejs.NativeFunc(quickJSPdfh)); err != nil {
		return fail(err)
	}
	if err := rt.SetGlobal("__tvboxSiteHeaders", site.Headers); err != nil {
		return fail(err)
	}
	bootstrap, err := moejs.CompileScript("tvbox_quickjs_host", quickJSHostBootstrap)
	if err != nil {
		return fail(err)
	}
	if err := loop.Run(func(rt *moejs.Runtime) error {
		value, err := rt.RunScript(bootstrap)
		w.makeApp = value
		return err
	}); err != nil {
		return fail(err)
	}
	if err := loop.Run(func(rt *moejs.Runtime) error {
		err := rt.Load(linked)
		if errors.Is(err, moejs.ErrModulePending) {
			return nil
		}
		return err
	}); err != nil {
		return fail(err)
	}
	factory, ok := rt.Export("default")
	if !ok {
		return fail(errors.New("QuickJS module does not export default"))
	}
	value, err := runJSValue(ctx, w, func(rt *moejs.Runtime) (moejs.Value, error) {
		return rt.CallFunction(w.makeApp, moejs.Undefined(), factory)
	})
	if err != nil {
		return fail(err)
	}
	w.spider = value
	if init, err := rt.Get(w.spider, "init"); err == nil && !init.IsUndefined() {
		initValue, err := rt.FromGo(site.Ext)
		if err != nil {
			return fail(err)
		}
		if _, err := runJSValue(ctx, w, func(rt *moejs.Runtime) (moejs.Value, error) {
			return rt.CallFunction(init, w.spider, initValue)
		}); err != nil {
			return fail(err)
		}
	} else if err != nil {
		return fail(err)
	}
	return w, nil
}

func (m *quickJSManager) envGlobals() map[string]any {
	return map[string]any{
		"get": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key := quickJSArg(args, 0)
			fallback := quickJSArg(args, 1)
			return r.FromGo(m.envGet(key, fallback))
		}),
		"set": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			m.envSet(quickJSArg(args, 0), quickJSArg(args, 1))
			return moejs.Undefined(), nil
		}),
		"delete": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			m.envDelete(quickJSArg(args, 0))
			return moejs.Undefined(), nil
		}),
	}
}

func (m *quickJSManager) localGlobals() map[string]any {
	readKey := func(args []moejs.Value) string {
		key := quickJSArg(args, 0)
		if len(args) > 1 && !moejs.Arg(args, 1).IsUndefined() {
			key += "\x00" + quickJSArg(args, 1)
		}
		return key
	}
	return map[string]any{
		"get": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			return r.FromGo(m.envGet("local:"+readKey(args), ""))
		}),
		"set": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key, value := quickJSArg(args, 0), quickJSArg(args, 1)
			if len(args) > 2 {
				key += "\x00" + quickJSArg(args, 1)
				value = quickJSArg(args, 2)
			}
			m.envSet("local:"+key, value)
			return moejs.Undefined(), nil
		}),
		"delete": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			m.envDelete("local:" + readKey(args))
			return moejs.Undefined(), nil
		}),
	}
}

func quickJSArg(args []moejs.Value, index int) string {
	v := moejs.Arg(args, index)
	if v.IsNullish() {
		return ""
	}
	return v.String()
}

func (w *quickJSWorker) close() {
	if w == nil {
		return
	}
	if w.api != nil {
		w.api.Close()
	}
	if w.loop != nil {
		w.loop.Terminate()
	}
}

func (w *quickJSWorker) call(ctx context.Context, calls ...quickJSCall) (moejs.Value, error) {
	for _, call := range calls {
		fn, err := w.runtime.Get(w.spider, call.name)
		if err != nil {
			return moejs.Undefined(), err
		}
		if fn.IsUndefined() || fn.IsNull() {
			continue
		}
		return runJSValue(ctx, w, func(rt *moejs.Runtime) (moejs.Value, error) {
			values := make([]moejs.Value, len(call.args))
			for i, arg := range call.args {
				value, err := rt.FromGo(arg)
				if err != nil {
					return moejs.Undefined(), err
				}
				values[i] = value
			}
			return rt.CallFunction(fn, w.spider, values...)
		})
	}
	return moejs.Undefined(), errors.New("spider method not exported")
}

func runJSValue(ctx context.Context, w *quickJSWorker, fn func(*moejs.Runtime) (moejs.Value, error)) (moejs.Value, error) {
	callCtx, cancel := context.WithTimeout(ctx, quickJSCallTimeout)
	defer cancel()
	w.api.SetContext(callCtx)
	defer w.api.SetContext(context.Background())

	done := make(chan struct{})
	stop := context.AfterFunc(callCtx, func() {
		w.loop.Interrupt(context.Cause(callCtx))
		close(done)
	})
	var value moejs.Value
	err := w.loop.Run(func(rt *moejs.Runtime) error {
		var err error
		value, err = fn(rt)
		return err
	})
	if !stop() {
		<-done
	}
	w.runtime.ClearInterrupt()
	if err != nil {
		return moejs.Undefined(), err
	}
	if state, result, promise := moejs.PromiseResult(value); promise {
		switch state {
		case moejs.PromiseFulfilled:
			return result, nil
		case moejs.PromiseRejected:
			reason, reasonErr := w.runtime.ToGo(result)
			if reasonErr != nil {
				return moejs.Undefined(), fmt.Errorf("promise rejected: %s", reasonErr)
			}
			return moejs.Undefined(), fmt.Errorf("promise rejected: %v", reason)
		default:
			return moejs.Undefined(), errors.New("promise remained pending")
		}
	}
	return value, nil
}

func quickJSPdfa(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	source, selector := quickJSArg(args, 0), quickJSArg(args, 1)
	nodes, err := quickJSQuery(source, selector)
	if err != nil {
		return r.FromGo([]string{})
	}
	rows := make([]string, 0, len(nodes))
	for _, node := range nodes {
		var out strings.Builder
		if err := html.Render(&out, node); err == nil {
			rows = append(rows, out.String())
		}
	}
	return r.FromGo(rows)
}

func quickJSPdfh(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	source, expression := quickJSArg(args, 0), quickJSArg(args, 1)
	selector, action := expression, "Text"
	if at := strings.LastIndex(expression, "&&"); at >= 0 {
		selector, action = expression[:at], expression[at+2:]
	}
	nodes, err := quickJSQuery(source, selector)
	if err != nil || len(nodes) == 0 {
		return r.FromGo("")
	}
	node := nodes[0]
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "text":
		return r.FromGo(quickJSText(node))
	case "html":
		var out strings.Builder
		_ = html.Render(&out, node)
		return r.FromGo(out.String())
	default:
		for _, attr := range node.Attr {
			if strings.EqualFold(attr.Key, strings.TrimSpace(action)) {
				return r.FromGo(attr.Val)
			}
		}
		return r.FromGo("")
	}
}

func quickJSQuery(source, selector string) ([]*html.Node, error) {
	document, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return nil, err
	}
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return []*html.Node{document}, nil
	}
	matcher, err := cascadia.Compile(selector)
	if err != nil {
		return nil, err
	}
	return cascadia.QueryAll(document, matcher), nil
}

func quickJSText(node *html.Node) string {
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(current *html.Node) {
		if current.Type == html.TextNode {
			out.WriteString(current.Data)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return strings.Join(strings.Fields(out.String()), " ")
}

const quickJSHostBootstrap = `
globalThis.net = {
  http: async function (url, options = {}) {
    const method = String(options.method || "GET").toUpperCase();
    const headers = new Headers(options.headers || {});
    for (const [name, value] of Object.entries(globalThis.__tvboxSiteHeaders || {})) {
      if (!headers.has(name)) headers.set(name, String(value));
    }
    let body = options.body;
    if (body == null && options.data != null) body = options.data;
    if (body != null && typeof body === "object" &&
        !(body instanceof ArrayBuffer) && !ArrayBuffer.isView(body)) {
      body = options.postType === "json" || String(headers.get("Content-Type") || "").includes("json")
        ? JSON.stringify(body) : new URLSearchParams(Object.entries(body).map(([k,v]) => [k, String(v)]));
      if (options.postType === "json" && !headers.has("Content-Type")) {
        headers.set("Content-Type", "application/json");
      }
    }
    const timeout = Number(options.timeout || options.callTimeout || 20000);
    const init = {method, headers};
    if (method !== "GET" && method !== "HEAD" && body != null) init.body = body;
    if (timeout > 0 && typeof AbortSignal.timeout === "function") init.signal = AbortSignal.timeout(timeout);
    const response = await fetch(String(url), init);
    const type = String(response.headers.get("content-type") || "");
    const accept = String(headers.get("Accept") || "");
    const binary = /octet-stream|protobuf|application\/x-protobuf/.test(type) ||
      /octet-stream|protobuf|application\/x-protobuf/.test(accept);
    if (Number(options.buffer || 0) === 2) {
      const bytes = new Uint8Array(await response.arrayBuffer());
      let binaryText = "";
      for (let i = 0; i < bytes.length; i += 8192) {
        binaryText += String.fromCharCode(...bytes.subarray(i, i + 8192));
      }
      return {
        code: response.status,
        headers: Object.fromEntries(response.headers.entries()),
        content: btoa(binaryText)
      };
    }
    return {
      code: response.status,
      headers: Object.fromEntries(response.headers.entries()),
      content: binary ? await response.arrayBuffer() : await response.text()
    };
  },
  getCookie: function () { return ""; },
  setCookie: function () { return false; }
};
globalThis.http = function (url, options) { return globalThis.net.http(url, options); };
globalThis.__tvboxInstantiate = function (factory) {
  if (typeof factory !== "function") return factory;
  const source = Function.prototype.toString.call(factory);
  return /^class(?:\s|\{)/.test(source) ? new factory() : factory();
};
globalThis.__tvboxInstantiate;
`

const quickJSCatvodModule = `
export class Spider {}
export const net = {
  req: function (url, options) {
    return globalThis.net.http(url, options);
  }
};
`
