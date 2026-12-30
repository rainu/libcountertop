package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func dying(t *testing.T) *conn {
	t.Helper()
	upgrade := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = ws.ReadMessage()
		_ = ws.Close()
	}))
	t.Cleanup(srv.Close)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return newConn(ws)
}

func TestARequestFailsWhenTheEngineDiesBeforeAnswering(t *testing.T) {
	c := dying(t)
	go func() { _ = c.read() }()
	done := make(chan error, 1)
	go func() {
		_, err := c.request(context.Background(), "", "Target.createTarget", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the request succeeded on a dead connection")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request is still waiting on a dead connection")
	}
}

func evaluating(t *testing.T, result string) *Page {
	t.Helper()
	return faked(t, func(message) ([]event, string) { return nil, result })
}

type event struct {
	method string
	params string
}

func faked(t *testing.T, answer func(message) ([]event, string)) *Page {
	t.Helper()
	upgrade := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			var m message
			if err := ws.ReadJSON(&m); err != nil {
				return
			}
			events, result := answer(m)
			_ = ws.WriteJSON(map[string]any{"id": m.ID, "result": json.RawMessage(result)})
			for _, e := range events {
				_ = ws.WriteJSON(map[string]any{
					"sessionId": m.SessionID,
					"method":    e.method,
					"params":    json.RawMessage(e.params),
				})
			}
		}
	}))
	t.Cleanup(srv.Close)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := newConn(ws)
	t.Cleanup(c.close)
	in := &instance{conn: c, pages: map[string]*Page{}}
	p := &Page{in: in, name: "home", session: "S1", done: make(chan struct{})}
	in.pages[p.session] = p
	c.event = in.event
	go func() { _ = c.read() }()
	return p
}

func TestAMemoryDumpGathersTheTracingEvents(t *testing.T) {
	var asked []string
	p := faked(t, func(m message) ([]event, string) {
		asked = append(asked, m.Method)
		switch m.Method {
		case "Tracing.requestMemoryDump":
			return nil, `{"dumpGuid":"0x1","success":true}`
		case "Tracing.end":
			return []event{
				{"Tracing.dataCollected", `{"value":[{"ph":"v","pid":7}]}`},
				{"Tracing.dataCollected", `{"value":[{"ph":"M","pid":7}]}`},
				{"Tracing.tracingComplete", `{}`},
			}, `{}`
		}
		return nil, `{}`
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events, err := p.MemoryDump(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || string(events[0]) != `{"ph":"v","pid":7}` {
		t.Fatalf("events %s", events)
	}
	if strings.Join(asked, " ") != "Tracing.start Tracing.requestMemoryDump Tracing.end" {
		t.Errorf("asked %v", asked)
	}
}

func TestAFailedMemoryDumpStillEndsTracing(t *testing.T) {
	var ended bool
	p := faked(t, func(m message) ([]event, string) {
		switch m.Method {
		case "Tracing.requestMemoryDump":
			return nil, `{"dumpGuid":"0x1","success":false}`
		case "Tracing.end":
			ended = true
		}
		return nil, `{}`
	})
	if _, err := p.MemoryDump(context.Background()); err == nil || !ended {
		t.Fatalf("err %v, tracing ended %t", err, ended)
	}
}

func TestEvalPrintsTheValueOrWhatThePageThrew(t *testing.T) {
	for _, c := range []struct {
		result, want, threw string
	}{
		{`{"result":{"type":"string","value":"froggy"}}`, "froggy", ""},
		{`{"result":{"type":"number","value":42}}`, "42", ""},
		{`{"result":{"type":"undefined"}}`, "undefined", ""},
		{
			`{"result":{"type":"object"},"exceptionDetails":{"text":"Uncaught","exception":{"description":"ReferenceError: x is not defined"}}}`,
			"",
			"the page threw: ReferenceError: x is not defined",
		},
	} {
		got, err := evaluating(t, c.result).Eval(context.Background(), "x")
		if c.threw != "" {
			if err == nil || err.Error() != c.threw {
				t.Errorf("%s: err %v", c.result, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v", c.result, got, err)
		}
	}
}

func TestARequestOnAClosedConnectionFailsAtOnce(t *testing.T) {
	c := dying(t)
	c.close()
	_, err := c.request(context.Background(), "", "Target.createTarget", nil)
	if !errors.Is(err, errClosed) {
		t.Fatalf("err %v", err)
	}
}
