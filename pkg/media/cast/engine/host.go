package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"log/slog"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ygelfand/libcountertop/pkg/display/compositor"
	"github.com/ygelfand/libcountertop/pkg/hook"
	"github.com/ygelfand/libcountertop/pkg/runtime/safe"
	"github.com/ygelfand/libcountertop/pkg/runtime/service"
	tz "github.com/ygelfand/libcountertop/pkg/timezone"
)

const (
	DefaultPort = 9222

	display     = "wayland-0"
	pagePrefix  = "countertop-page-"
	windowLimit = 15 * time.Second
)

type HostOptions struct {
	Dir         string
	State       string
	Port        int
	Args        []string
	Nameservers func() []string
	Network     func(context.Context) bool
	Screen      func() (width, height int)
	WatchZone   func(changed func()) func()
	Tuning      *Tuning
	Driver      Driver
}

type Host struct {
	o HostOptions

	Installing hook.Hook[Installation]

	mu         sync.Mutex
	up         *instance
	ready      chan struct{}
	count      int
	installing Installation
}

type Installation struct {
	Active bool
	At     float32
}

type Page struct {
	Window *compositor.Window
	Events hook.Hook[Event]

	in      *instance
	name    string
	target  string
	tabs    []string
	session string
	done    chan struct{}
	ended   sync.Once
}

type PageInfo struct {
	URL   string
	Title string
}

type Hidable struct {
	*Page
	management        string
	managementSession string
}

type Event struct {
	Method string
	Params json.RawMessage
}

type instance struct {
	conn    *conn
	opening sync.Mutex

	mu      sync.Mutex
	startup []string
	waiting map[string]chan *compositor.Window
	pages   map[string]*Page
	gone    bool
}

func NewHost(o HostOptions) *Host {
	if o.Port == 0 {
		o.Port = DefaultPort
	}
	return &Host{o: o, ready: make(chan struct{})}
}

func (h *Host) Name() string { return "cast engine" }

func (h *Host) Run(ctx context.Context) error {
	return service.Keep(ctx, "cast engine", h.run)
}

func (h *Host) Open(ctx context.Context, name string) (*Page, error) {
	in, token, err := h.begin(ctx, name)
	if err != nil {
		return nil, err
	}
	return in.open(ctx, name, token)
}

func (h *Host) OpenHidable(
	ctx context.Context,
	name string,
	background color.Color,
) (*Hidable, error) {
	in, token, err := h.begin(ctx, name)
	if err != nil {
		return nil, err
	}
	return in.openHidable(ctx, name, token, background)
}

func (h *Host) Pages() []*Page {
	h.mu.Lock()
	in := h.up
	h.mu.Unlock()
	if in == nil {
		return nil
	}
	in.mu.Lock()
	pages := make([]*Page, 0, len(in.pages))
	for _, p := range in.pages {
		pages = append(pages, p)
	}
	in.mu.Unlock()
	slices.SortFunc(pages, func(a, b *Page) int { return strings.Compare(a.session, b.session) })
	return pages
}

func (h *Host) begin(ctx context.Context, name string) (*instance, string, error) {
	in, err := h.wait(ctx)
	if err != nil {
		return nil, "", err
	}
	h.mu.Lock()
	h.count++
	token := fmt.Sprintf("%s%s-%d", pagePrefix, name, h.count)
	h.mu.Unlock()
	return in, token, nil
}

func (h *Host) Installation() Installation {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.installing
}

func (h *Host) progress(at float32) {
	h.mu.Lock()
	same := h.installing.Active && int(h.installing.At*100) == int(at*100)
	h.mu.Unlock()
	if !same {
		h.install(Installation{Active: true, At: at})
	}
}

func (h *Host) install(i Installation) {
	h.mu.Lock()
	if h.installing == i {
		h.mu.Unlock()
		return
	}
	h.installing = i
	h.mu.Unlock()
	h.Installing.Emit(i)
}

func (h *Host) wait(ctx context.Context) (*instance, error) {
	for {
		h.mu.Lock()
		up, ready := h.up, h.ready
		h.mu.Unlock()
		if up != nil {
			return up, nil
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (h *Host) run(ctx context.Context) error {
	if h.o.Network != nil && !h.o.Network(ctx) {
		return ctx.Err()
	}
	root, err := Install(ctx, h.o.Dir, h.progress)
	h.install(Installation{})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if h.o.Tuning != nil {
		h.o.Tuning.Restarts(cancel)
	}

	var width, height int
	if h.o.Screen != nil {
		width, height = h.o.Screen()
	}
	socket := filepath.Join(h.o.State, display)
	comp := compositor.New(compositor.Options{Path: socket, Width: width, Height: height})
	in := &instance{waiting: map[string]chan *compositor.Window{}, pages: map[string]*Page{}}
	comp.Opened.Listen(in.opened)
	if err := comp.Listen(); err != nil {
		return err
	}
	safe.Go("cast compositor", func() {
		if err := comp.Run(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("the cast compositor stopped", "err", err)
		}
	})

	args := slices.Clone(h.o.Args)
	if h.o.Tuning != nil {
		args = append(args, h.o.Tuning.Args()...)
	}
	safe.Go("cast engine", func() {
		defer cancel()
		err := session(ctx, Options{
			Root:        root,
			State:       h.o.State,
			Port:        h.o.Port,
			Display:     socket,
			Args:        args,
			Nameservers: h.o.Nameservers,
			Driver:      h.o.Driver,
		})
		if ctx.Err() == nil {
			slog.Warn("the cast engine stopped", "err", err)
		}
	})
	if err := Ready(ctx, h.o.Port); err != nil {
		return err
	}
	c, err := dial(ctx, h.o.Port)
	if err != nil {
		return err
	}
	in.conn = c
	c.event = in.event
	stop := context.AfterFunc(ctx, c.close)
	defer stop()

	readErr := make(chan error, 1)
	safe.Go("cast engine devtools", func() { readErr <- c.read() })
	if err := in.discover(ctx); err != nil {
		c.close()
		return errors.Join(err, <-readErr)
	}

	h.mu.Lock()
	h.up = in
	close(h.ready)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.up, h.ready = nil, make(chan struct{})
		h.mu.Unlock()
		in.down()
	}()
	if h.o.WatchZone != nil {
		defer h.o.WatchZone(in.zone)()
	}
	slog.Info("the cast engine is ready")

	err = <-readErr
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (in *instance) discover(ctx context.Context) error {
	raw, err := in.conn.request(ctx, "", "Target.getTargets", nil)
	if err != nil {
		return err
	}
	var got struct {
		Targets []target `json:"targetInfos"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return fmt.Errorf("engine: devtools: %w", err)
	}
	in.mu.Lock()
	for _, t := range got.Targets {
		if t.Type == "page" {
			in.startup = append(in.startup, t.ID)
		}
	}
	in.mu.Unlock()
	_, err = in.conn.request(ctx, "", "Target.setDiscoverTargets", map[string]any{"discover": true})
	return err
}

type target struct {
	ID     string `json:"targetId"`
	Type   string `json:"type"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Opener string `json:"openerId"`
}

func (in *instance) open(ctx context.Context, name, token string) (*Page, error) {
	in.opening.Lock()
	defer in.opening.Unlock()
	first, window, err := in.newWindow(ctx, token, blank(token))
	if err != nil {
		return nil, err
	}
	return in.page(ctx, name, window, first, first)
}

func (in *instance) openHidable(
	ctx context.Context,
	name, token string,
	background color.Color,
) (*Hidable, error) {
	in.opening.Lock()
	defer in.opening.Unlock()
	management, window, err := in.newWindow(ctx, token, painted(token, background))
	if err != nil {
		return nil, err
	}
	id, err := in.tab(ctx, management, painted("", background))
	if err != nil {
		in.closeTarget(management)
		return nil, err
	}
	p, err := in.page(ctx, name, window, id, management, id)
	if err != nil {
		return nil, err
	}
	managementSession, err := in.attach(ctx, management)
	if err != nil {
		_ = p.Close()
		return nil, err
	}
	h := &Hidable{Page: p, management: management, managementSession: managementSession}
	if err := h.Show(); err != nil {
		_ = p.Close()
		return nil, err
	}
	return h, nil
}

func (in *instance) newWindow(
	ctx context.Context,
	token string,
	document string,
) (string, *compositor.Window, error) {
	found := make(chan *compositor.Window, 1)
	in.mu.Lock()
	if in.gone {
		in.mu.Unlock()
		return "", nil, errors.New("engine: the cast engine stopped")
	}
	in.waiting[token] = found
	in.mu.Unlock()
	defer func() {
		in.mu.Lock()
		delete(in.waiting, token)
		in.mu.Unlock()
	}()

	id, err := in.create(ctx, map[string]any{"url": document, "newWindow": true})
	if err != nil {
		return "", nil, err
	}
	limit := time.NewTimer(windowLimit)
	defer limit.Stop()
	select {
	case window := <-found:
		return id, window, nil
	case <-limit.C:
		in.closeTarget(id)
		return "", nil, fmt.Errorf("engine: no window for %s", token)
	case <-ctx.Done():
		in.closeTarget(id)
		return "", nil, ctx.Err()
	}
}

func (in *instance) page(
	ctx context.Context,
	name string,
	window *compositor.Window,
	target string,
	tabs ...string,
) (*Page, error) {
	session, err := in.attach(ctx, target)
	if err != nil {
		for _, tab := range tabs {
			in.closeTarget(tab)
		}
		return nil, err
	}
	p := &Page{
		Window:  window,
		in:      in,
		name:    name,
		target:  target,
		tabs:    tabs,
		session: session,
		done:    make(chan struct{}),
	}
	in.mu.Lock()
	in.pages[session] = p
	startup := in.startup
	in.startup = nil
	in.mu.Unlock()
	p.zone()
	for _, id := range startup {
		in.closeTarget(id)
	}
	return p, nil
}

func (in *instance) create(ctx context.Context, params map[string]any) (string, error) {
	raw, err := in.conn.request(ctx, "", "Target.createTarget", params)
	if err != nil {
		return "", err
	}
	var created struct {
		ID string `json:"targetId"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		return "", fmt.Errorf("engine: devtools: %w", err)
	}
	return created.ID, nil
}

func (in *instance) tab(ctx context.Context, management string, document string) (string, error) {
	if _, err := in.conn.request(
		ctx,
		"",
		"Target.activateTarget",
		map[string]any{"targetId": management},
	); err != nil {
		return "", err
	}
	id, err := in.create(ctx, map[string]any{"url": document, "background": true})
	if err != nil {
		return "", err
	}
	want, err := in.window(ctx, management)
	if err == nil {
		var got int
		got, err = in.window(ctx, id)
		if err == nil && got != want {
			err = fmt.Errorf(
				"engine: the page opened in window %d, its management tab is in %d",
				got,
				want,
			)
		}
	}
	if err != nil {
		in.closeTarget(id)
		return "", err
	}
	return id, nil
}

func (in *instance) attach(ctx context.Context, target string) (string, error) {
	raw, err := in.conn.request(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": target,
		"flatten":  true,
	})
	if err != nil {
		return "", fmt.Errorf("engine: devtools: %w", err)
	}
	var attached struct {
		ID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &attached); err != nil {
		return "", fmt.Errorf("engine: devtools: %w", err)
	}
	return attached.ID, nil
}

func (in *instance) window(ctx context.Context, target string) (int, error) {
	raw, err := in.conn.request(
		ctx,
		"",
		"Browser.getWindowForTarget",
		map[string]any{"targetId": target},
	)
	if err != nil {
		return 0, err
	}
	var got struct {
		ID int `json:"windowId"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return 0, fmt.Errorf("engine: devtools: %w", err)
	}
	return got.ID, nil
}

func (in *instance) closeTarget(id string) {
	_ = in.conn.call("", "Target.closeTarget", map[string]any{"targetId": id})
}

func (in *instance) opened(w *compositor.Window) {
	match := func(title string) {
		var found chan *compositor.Window
		in.mu.Lock()
		for token, ch := range in.waiting {
			if strings.Contains(title, token) {
				found = ch
				delete(in.waiting, token)
				break
			}
		}
		in.mu.Unlock()
		if found != nil {
			found <- w
		}
	}
	unlisten := w.Titled.Listen(match)
	w.Closed.Listen(func(struct{}) { unlisten() })
	match(w.Title())
}

func (in *instance) event(session, method string, params json.RawMessage) {
	if session != "" {
		if method == "Target.detachedFromTarget" {
			var e struct {
				Session string `json:"sessionId"`
			}
			if json.Unmarshal(params, &e) == nil {
				in.mu.Lock()
				delete(in.pages, e.Session)
				in.mu.Unlock()
			}
		}
		in.mu.Lock()
		p := in.pages[session]
		in.mu.Unlock()
		if p != nil {
			p.Events.Emit(Event{Method: method, Params: params})
		}
		return
	}
	switch method {
	case "Target.targetCreated":
		var e struct {
			Info target `json:"targetInfo"`
		}
		if json.Unmarshal(params, &e) == nil && in.stray(e.Info) {
			slog.Info("the cast engine closes a window nothing asked for", "url", e.Info.URL)
			_ = in.conn.call("", "Target.closeTarget", map[string]any{"targetId": e.Info.ID})
		}
	case "Target.targetDestroyed":
		var e struct {
			ID string `json:"targetId"`
		}
		if json.Unmarshal(params, &e) == nil {
			in.endTarget(e.ID)
		}
	case "Target.targetCrashed":
		var e struct {
			ID     string `json:"targetId"`
			Status string `json:"status"`
			Code   int    `json:"errorCode"`
		}
		if json.Unmarshal(params, &e) == nil {
			slog.Warn("a cast engine page's renderer died", "status", e.Status, "code", e.Code)
			in.endTarget(e.ID)
		}
	case "Target.detachedFromTarget":
		var e struct {
			Session string `json:"sessionId"`
		}
		if json.Unmarshal(params, &e) == nil {
			in.mu.Lock()
			p := in.pages[e.Session]
			delete(in.pages, e.Session)
			in.mu.Unlock()
			if p != nil && p.session == e.Session {
				p.end()
			}
		}
	}
}

func (in *instance) stray(t target) bool { return t.Type == "page" && t.Opener != "" }

func (in *instance) endTarget(id string) {
	in.mu.Lock()
	var ended []*Page
	for s, p := range in.pages {
		if slices.Contains(p.tabs, id) {
			ended = append(ended, p)
			delete(in.pages, s)
		}
	}
	in.mu.Unlock()
	for _, p := range ended {
		_ = p.Close()
		p.end()
	}
}

func (in *instance) down() {
	in.mu.Lock()
	in.gone = true
	pages := in.pages
	in.pages = map[string]*Page{}
	in.mu.Unlock()
	for _, p := range pages {
		p.end()
	}
}

func blank(title string) string {
	return "data:text/html," + url.PathEscape("<title>"+title)
}

func painted(title string, background color.Color) string {
	return "data:text/html," + url.PathEscape(
		"<title>"+title+"</title><style>html{background:"+hex(background)+"}</style>",
	)
}

func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func (p *Page) Call(method string, params any) error {
	return p.in.conn.call(p.session, method, params)
}

func (p *Page) Request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return p.in.conn.request(ctx, p.session, method, params)
}

func (p *Page) Name() string { return p.name }

func (p *Page) Info(ctx context.Context) (PageInfo, error) {
	raw, err := p.in.conn.request(
		ctx,
		"",
		"Target.getTargetInfo",
		map[string]any{"targetId": p.target},
	)
	if err != nil {
		return PageInfo{}, err
	}
	var got struct {
		Info target `json:"targetInfo"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return PageInfo{}, fmt.Errorf("engine: devtools: %w", err)
	}
	return PageInfo{URL: got.Info.URL, Title: got.Info.Title}, nil
}

func (p *Page) MemoryDump(ctx context.Context) ([]json.RawMessage, error) {
	var (
		mu     sync.Mutex
		events []json.RawMessage
		once   sync.Once
	)
	complete := make(chan struct{})
	stop := p.Events.Listen(func(e Event) {
		switch e.Method {
		case "Tracing.dataCollected":
			var d struct {
				Value []json.RawMessage `json:"value"`
			}
			if json.Unmarshal(e.Params, &d) == nil {
				mu.Lock()
				events = append(events, d.Value...)
				mu.Unlock()
			}
		case "Tracing.tracingComplete":
			once.Do(func() { close(complete) })
		}
	})
	defer stop()

	if _, err := p.Request(ctx, "Tracing.start", map[string]any{
		"traceConfig": map[string]any{
			"includedCategories": []string{"disabled-by-default-memory-infra"},
			"excludedCategories": []string{"*"},
			"memoryDumpConfig":   map[string]any{"triggers": []any{}},
		},
		"transferMode": "ReportEvents",
	}); err != nil {
		return nil, err
	}
	raw, err := p.Request(
		ctx,
		"Tracing.requestMemoryDump",
		map[string]any{"levelOfDetail": "detailed"},
	)
	if _, ended := p.Request(ctx, "Tracing.end", nil); err == nil {
		err = ended
	}
	if err != nil {
		return nil, err
	}
	var dumped struct {
		Success bool `json:"success"`
	}
	if err := json.Unmarshal(raw, &dumped); err != nil {
		return nil, fmt.Errorf("engine: devtools: %w", err)
	}
	if !dumped.Success {
		return nil, errors.New("engine: the memory dump failed")
	}
	select {
	case <-complete:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	mu.Lock()
	defer mu.Unlock()
	return events, nil
}

func (p *Page) Eval(ctx context.Context, expr string) (string, error) {
	raw, err := p.Request(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return "", err
	}
	var out struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("engine: devtools: %w", err)
	}
	if e := out.Exception; e != nil {
		return "", fmt.Errorf("the page threw: %s", cmp.Or(e.Exception.Description, e.Text))
	}
	var text string
	if json.Unmarshal(out.Result.Value, &text) == nil {
		return text, nil
	}
	if len(out.Result.Value) > 0 {
		return string(out.Result.Value), nil
	}
	return cmp.Or(out.Result.Description, out.Result.Type), nil
}

func (p *Page) Navigate(address string) error {
	return p.Call("Page.navigate", map[string]any{"url": address})
}

func (p *Page) Emulate(width, height int) error {
	return p.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false,
	})
}

func (p *Page) Done() <-chan struct{} { return p.done }

func (in *instance) zone() {
	in.mu.Lock()
	pages := make([]*Page, 0, len(in.pages))
	for _, p := range in.pages {
		pages = append(pages, p)
	}
	in.mu.Unlock()
	for _, p := range pages {
		p.zone()
	}
}

func (p *Page) zone() {
	name := tz.Name()
	if _, ok := tz.Named(name); !ok {
		return
	}
	if err := p.Call(
		"Emulation.setTimezoneOverride",
		map[string]any{"timezoneId": name},
	); err != nil {
		slog.Warn("the cast engine page kept its time zone", "zone", name, "err", err)
	}
}

func (h *Hidable) Show() error { return h.activate(h.target) }

func (h *Hidable) Hide(background color.Color) error {
	if err := h.in.conn.call(h.managementSession, "Runtime.evaluate", map[string]any{
		"expression": `document.documentElement.style.background = "` + hex(background) + `"`,
	}); err != nil {
		return err
	}
	return h.activate(h.management)
}

func (h *Hidable) activate(target string) error {
	return h.in.conn.call("", "Target.activateTarget", map[string]any{"targetId": target})
}

func (p *Page) Close() error {
	var errs []error
	for _, tab := range p.tabs {
		errs = append(
			errs,
			p.in.conn.call("", "Target.closeTarget", map[string]any{"targetId": tab}),
		)
	}
	return errors.Join(errs...)
}

func (p *Page) end() { p.ended.Do(func() { close(p.done) }) }
