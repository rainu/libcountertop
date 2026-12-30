package youtube

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/cast/preferences"
	"github.com/ygelfand/libcountertop/pkg/settings/schema"
)

type stalling struct{ first string }

func (s stalling) RoundTrip(req *http.Request) (*http.Response, error) {
	r, w := io.Pipe()
	go func() {
		_, _ = io.WriteString(w, s.first)
		<-req.Context().Done()
		w.CloseWithError(req.Context().Err())
	}()
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Body:       r,
		Header:     http.Header{},
	}, nil
}

func TestAPollThatGoesSilentEndsAsQuiet(t *testing.T) {
	was := Quiet
	Quiet = 150 * time.Millisecond
	defer func() { Quiet = was }()

	s := &Session{
		long: &http.Client{Transport: stalling{first: "15\n[[4,[\"noop\"]]]\n"}},
		sid:  "S",
		gid:  "G",
	}
	var got []string
	start := time.Now()
	err := s.Poll(context.Background(), func(m Message) { got = append(got, m.Name) })
	if !errors.Is(err, ErrQuiet) {
		t.Fatalf("err %v", err)
	}
	if len(got) != 1 || got[0] != "noop" || s.aid != 4 {
		t.Errorf("got %v aid %d", got, s.aid)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

type recording struct{ forms []url.Values }

func (r *recording) RoundTrip(req *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(req.Body)
	v, _ := url.ParseQuery(string(b))
	r.forms = append(r.forms, v)
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Body:       io.NopCloser(strings.NewReader("")),
		Header:     http.Header{},
	}, nil
}

type canned struct {
	status int
	body   string
	asked  []*http.Request
	forms  []url.Values
}

func (c *canned) RoundTrip(req *http.Request) (*http.Response, error) {
	var form url.Values
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		form, _ = url.ParseQuery(string(b))
	}
	c.asked = append(c.asked, req)
	c.forms = append(c.forms, form)
	return &http.Response{
		StatusCode: c.status,
		Status:     http.StatusText(c.status),
		Body:       io.NopCloser(strings.NewReader(c.body)),
		Header:     http.Header{},
	}, nil
}

func TestANewScreenComesWithItsSecret(t *testing.T) {
	c := &canned{status: http.StatusOK, body: `{"screenId":"sid","screenIdSecret":"sec"}`}
	got, err := NewScreenID(context.Background(), &http.Client{Transport: c})
	if err != nil || got.ID != "sid" || got.Secret != "sec" {
		t.Fatalf("got %+v err %v", got, err)
	}
	if c.asked[0].URL.Query().Get("enable_screen_id_secret_generation") != "true" {
		t.Errorf("asked %s", c.asked[0].URL)
	}

	c = &canned{status: http.StatusOK, body: "sid"}
	if _, err := NewScreenID(context.Background(), &http.Client{Transport: c}); err == nil {
		t.Error("a screen id without a secret was taken")
	}
}

func TestBindAndPairingSendTheScreenSecret(t *testing.T) {
	screen := Screen{ID: "sid", Secret: "sec", Device: "dev", Theme: ThemeYouTube}
	c := &canned{
		status: http.StatusOK,
		body:   "35\n[[0,[\"c\",\"SID\",\"\",8]],[1,[\"S\",\"GID\"]]]\n",
	}
	h := &http.Client{Transport: c}
	if _, err := Bind(context.Background(), h, h, screen, Token{Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	q := c.asked[0].URL.Query()
	if q.Get("screenIdSecret") != "sec" || q.Get("enforce_screen_id_secret_validation") != "true" {
		t.Errorf("bind asked %v", q)
	}

	if err := RegisterPairingCode(context.Background(), h, screen, "code"); err != nil {
		t.Fatal(err)
	}
	f := c.forms[1]
	if f.Get("screenId") != "sid" || f.Get("screenIdSecret") != "sec" ||
		f.Get("enforce_screen_id_secret_validation") != "true" {
		t.Errorf("pairing sent %v", f)
	}
}

func TestAForbiddenAnswerIsARefusal(t *testing.T) {
	c := &canned{status: http.StatusForbidden, body: "Invalid or missing screen id secret."}
	_, err := LoungeToken(context.Background(), &http.Client{Transport: c}, "sid")
	if !errors.Is(err, ErrRefused) || errors.Is(err, ErrExpired) {
		t.Fatalf("err %v", err)
	}
}

func TestASavedScreenWithoutItsSecretIsNotOffered(t *testing.T) {
	k := &screens{id: preferences.YouTube{Video: schema.LoungeScreen{ID: "v"}}}
	if _, _, ok := k.screen("233637DE"); ok {
		t.Error("a screen without its secret was offered")
	}
}

func TestTheScreenNamesItsCastDevice(t *testing.T) {
	rec := &recording{}
	dev := cast.Device{ID: "266a1baa915744d5e2531b227c645271"}
	st := &station{ctx: context.Background(), env: cast.Env{Device: dev}}
	st.bind(&Session{short: &http.Client{Transport: rec}, screen: Screen{Device: "lounge-uuid"}})

	st.discovery()
	if len(rec.forms) != 1 {
		t.Fatalf("%d posts", len(rec.forms))
	}
	f := rec.forms[0]
	if f.Get("req0__sc") != "setDiscoveryDeviceId" ||
		f.Get("req0_discoveryDeviceId") != "266A1BAA915744D5E2531B227C645271" ||
		f.Get("req0_loungeDeviceId") != "lounge-uuid" ||
		f.Get("req0_castCloudDeviceId") != dev.CloudID() {
		t.Errorf("sent %v", f)
	}
}

func TestTheServersDiscoveryEchoIsNotAnswered(t *testing.T) {
	rec := &recording{}
	st := &station{
		ctx: context.Background(),
		env: cast.Env{Device: cast.Device{ID: "266a1baa915744d5e2531b227c645271"}},
	}
	st.bind(&Session{short: &http.Client{Transport: rec}})

	st.handle(Message{Name: "onSetDiscoveryDeviceId"})
	if len(rec.forms) != 0 {
		t.Errorf("answered with %v", rec.forms)
	}
}

func TestNothingPlayingReportsStateZero(t *testing.T) {
	rec := &recording{}
	st := &station{ctx: context.Background()}
	st.bind(&Session{short: &http.Client{Transport: rec}})

	st.report(st.state())
	if len(rec.forms) != 1 {
		t.Fatalf("%d posts", len(rec.forms))
	}
	f := rec.forms[0]
	if f.Get("req0__sc") != "nowPlaying" || f.Get("req0_videoId") != "" ||
		f.Get(
			"req1__sc",
		) != "onStateChange" || f.Get("req1_state") != "0" || f.Get("req1_playabilityStatus") != "OK" {
		t.Errorf("sent %v", f)
	}
}

func TestACancelledPollIsNotQuiet(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		long: &http.Client{Transport: stalling{first: "15\n[[4,[\"noop\"]]]\n"}},
		sid:  "S",
		gid:  "G",
	}
	err := s.Poll(ctx, func(Message) { cancel() })
	if errors.Is(err, ErrQuiet) {
		t.Fatalf("err %v", err)
	}
}
