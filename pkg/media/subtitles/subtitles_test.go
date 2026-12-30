package subtitles

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Eyevinn/go-608/carriage"
	"github.com/Eyevinn/go-608/cta608"
	"golang.org/x/text/encoding/charmap"
)

const srt = "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:03,500\r\n<i>Xin chào</i>\r\nbạn khỏe không?\r\n\r\n" +
	"2\r\n00:00:03,000 --> 00:00:05,000\r\n{\\an8}Phía trên\r\n\r\n" +
	"3\r\n00:01:00,000 --> 00:01:02,000\r\nMột phút\r\n"

const captured = "1\n00:00:01,768 --> 00:00:05,872\n" +
	"<font face=\"Monospace\">{\\an7}When I got here, this was\nclearly a CPS situation.</font>\n"

func TestCaptionsNeverStartedHaveNoLine(t *testing.T) {
	var c Captions
	for range 2 {
		if text, _, changes := c.Line("", time.Second); text != "" || changes {
			t.Fatalf("got %q, changes %v", text, changes)
		}
	}
}

func TestGivenCuesShowUntilNoneAreGiven(t *testing.T) {
	var c Captions
	c.Give("video", []Cue{
		{Start: 2 * time.Second, End: 3 * time.Second, Text: "two"},
		{Start: time.Second, End: 2 * time.Second, Text: "one"},
	})
	if text, until, changes := c.Line("video", 1500*time.Millisecond); text != "one" ||
		until != 500*time.Millisecond || !changes {
		t.Errorf("got %q for %v, changes %v", text, until, changes)
	}
	if text, _, _ := c.Line("another", 1500*time.Millisecond); text != "" {
		t.Errorf("another video shows %q", text)
	}
	c.Give("video", nil)
	if text, _, _ := c.Line("video", 1500*time.Millisecond); text != "" {
		t.Errorf("still shows %q", text)
	}
}

func TestParseReadsSRTWithTagsGone(t *testing.T) {
	cues, err := Parse([]byte(srt), "vie")
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 3 {
		t.Fatalf("got %d cues: %+v", len(cues), cues)
	}
	if cues[0].Start != time.Second || cues[0].End != 3500*time.Millisecond ||
		cues[0].Text != "Xin chào\nbạn khỏe không?" {
		t.Errorf("first cue %+v", cues[0])
	}
	if cues[1].Text != "Phía trên" {
		t.Errorf("tags left in %q", cues[1].Text)
	}
	cues, err = Parse([]byte(captured), "")
	if err != nil || len(cues) != 1 ||
		cues[0].Text != "When I got here, this was\nclearly a CPS situation." {
		t.Fatalf("captured broadcast captions: %+v %v", cues, err)
	}
}

func TestParseReadsWebVTTAndSSA(t *testing.T) {
	vtt := "WEBVTT\n\nNOTE made by hand\n\n00:05.250 --> 00:07.000 align:start\nHello there\n"
	cues, err := Parse([]byte(vtt), "en")
	if err != nil || len(cues) != 1 || cues[0].Start != 5250*time.Millisecond ||
		cues[0].Text != "Hello there" {
		t.Fatalf("vtt: %+v %v", cues, err)
	}
	ssa := "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\n" +
		"Format: Name, Fontname, Fontsize\nStyle: Default,Arial,20\n\n[Events]\n" +
		"Format: Layer, Start, End, Style, Text\n" +
		"Dialogue: 0,0:00:02.00,0:00:04.00,Default,{\\b1}Bold words\n"
	cues, err = Parse([]byte(ssa), "en")
	if err != nil || len(cues) != 1 || cues[0].Start != 2*time.Second ||
		cues[0].Text != "Bold words" {
		t.Fatalf("ssa: %+v %v", cues, err)
	}
}

func TestOldCodePagesFollowTheLanguage(t *testing.T) {
	for _, c := range []struct {
		lang, text string
		page       *charmap.Charmap
	}{
		{"fre", "Café crème", charmap.Windows1252},
		{"ru", "Привет", charmap.Windows1251},
		{"pol", "Zażółć", charmap.Windows1250},
		{"el", "Καλημέρα", charmap.Windows1253},
	} {
		raw, err := c.page.NewEncoder().String("1\n00:00:01,000 --> 00:00:02,000\n" + c.text + "\n")
		if err != nil {
			t.Fatal(err)
		}
		cues, err := Parse([]byte(raw), c.lang)
		if err != nil || cues[0].Text != c.text {
			t.Errorf("%s: %+v %v", c.lang, cues, err)
		}
	}
}

func TestALongCueStaysWhileManyOthersCome(t *testing.T) {
	cues := []Cue{{Start: 0, End: time.Minute, Text: "sign"}}
	for i := range 20 {
		at := time.Duration(i+1) * time.Second
		cues = append(cues, Cue{Start: at, End: at + 500*time.Millisecond, Text: "line"})
	}
	if got := Showing(cues, 15200*time.Millisecond); got != "sign\nline" {
		t.Errorf("got %q", got)
	}
	next, ok := nextChange(cues, 15200*time.Millisecond)
	if !ok || next != 15500*time.Millisecond {
		t.Errorf("next change %v %v", next, ok)
	}
	if _, ok := nextChange(cues, 2*time.Minute); ok {
		t.Error("a change after the last cue ended")
	}
}

func TestLanguagesOfEveryForm(t *testing.T) {
	for code, want := range map[string]string{
		"eng": "en", "en": "en", "vie": "vi", "vi": "vi", "fra": "fr", "pt-BR": "pt", "": "",
	} {
		if got := Language(code); got != want {
			t.Errorf("Language(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestSortPutsWantedLanguagesFirst(t *testing.T) {
	got := Sort([]Track{
		{URL: "https://s/fr", Lang: "fra"},
		{URL: "https://s/en", Lang: "en"},
		{URL: "https://s/vi", Lang: "vie"},
		{URL: "https://s/vi", Lang: "vie"},
		{Lang: "vie"},
	}, []string{"vi", "eng"}, 0)
	if len(got) != 3 || got[0].URL != "https://s/vi" || got[1].Lang != "en" || got[2].Lang != "fr" {
		t.Fatalf("tracks %+v", got)
	}
}

func TestNamesTellTracksApart(t *testing.T) {
	got := Names([]Track{
		{Lang: "eng"}, {Lang: "en", Label: "SDH"}, {Lang: "vie"}, {Lang: "vi"}, {Label: "CC"},
	}, func(code string) string { return strings.ToUpper(Language(code)) })
	want := []string{"EN 1", "EN · SDH", "VI 1", "VI 2", "CC"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("names %q, want %q", got, want)
		}
	}
}

func TestReadTakesGzipAndHidesTheAddress(t *testing.T) {
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = z.Write([]byte(srt))
	_ = z.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()
	cues, err := Read(context.Background(), srv.Client(), Track{URL: srv.URL + "/key=s3cret"})
	if err != nil || len(cues) != 3 {
		t.Fatalf("read %d cues, %v", len(cues), err)
	}
	if _, err = Read(
		context.Background(),
		srv.Client(),
		Track{URL: srv.URL + "/missing"},
	); err == nil ||
		strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("missing file gave %v", err)
	}
	if _, err = Read(
		context.Background(),
		srv.Client(),
		Track{URL: "http://127.0.0.1:1/key=s3cret"},
	); err == nil ||
		strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("unreachable file gave %v", err)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for range 200 {
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never happened", what)
}

func TestCaptionsShowTheFirstWantedTrack(t *testing.T) {
	var reads, changes atomic.Int32
	c := &Captions{
		Wanted:  func() []string { return []string{"vi", "en"} },
		Changed: func() { changes.Add(1) },
		Read: func(_ context.Context, tr Track) ([]Cue, error) {
			reads.Add(1)
			return Parse([]byte(srt), tr.Lang)
		},
	}
	c.Start("tt1")
	c.Offer("other", []Track{{URL: "https://s/x", Lang: "vie"}})
	if tracks, _, _ := c.State("tt1"); len(tracks) != 0 {
		t.Fatal("tracks for another video were kept")
	}
	c.Offer(
		"tt1",
		Sort(
			[]Track{{URL: "https://s/en", Lang: "eng"}, {URL: "https://s/vi", Lang: "vie"}},
			c.Wanted(),
			0,
		),
	)
	eventually(t, "the Vietnamese track read", func() bool {
		_, chosen, busy := c.State("tt1")
		return chosen == 0 && !busy
	})
	text, until, changes2 := c.Line("tt1", 2*time.Second)
	if text != "Xin chào\nbạn khỏe không?" || !changes2 || until != time.Second {
		t.Fatalf("line %q, next change in %v (%v)", text, until, changes2)
	}
	if text, _, _ := c.Line("tt2", 2*time.Second); text != "" {
		t.Error("another video showed this one's line")
	}
	c.Choose("tt1", -1)
	c.Start("tt2")
	c.Offer("tt2", []Track{{URL: "https://s/vi", Lang: "vie"}})
	if _, chosen, _ := c.State("tt2"); chosen != -1 {
		t.Error("subtitles came back on after the viewer turned them off")
	}
	if reads.Load() != 1 || changes.Load() == 0 {
		t.Errorf("%d reads, %d changes", reads.Load(), changes.Load())
	}
}

func TestCaptionsInTheVideoAreOfferedAndShown(t *testing.T) {
	c := &Captions{}
	c.Start("live")
	c.Heard("live", Cue{Start: time.Second, End: 11 * time.Second, Text: "HELLO"})
	tracks, chosen, _ := c.State("live")
	if len(tracks) != 1 || !tracks[0].InVideo() || chosen != -1 {
		t.Fatalf("tracks %+v chosen %d", tracks, chosen)
	}
	c.Choose("live", 0)
	c.Heard("live", Cue{Start: time.Second, End: 3 * time.Second, Text: "HELLO"})
	if text, until, _ := c.Line("live", 2*time.Second); text != "HELLO" || until != time.Second {
		t.Errorf("line %q until %v", text, until)
	}
	if text, _, _ := c.Line("live", 4*time.Second); text != "" {
		t.Errorf("a closed caption still shows %q", text)
	}
}

func TestTheChosenTrackSurvivesANewList(t *testing.T) {
	english := Track{URL: "http://subs/en", Lang: "eng"}
	french := Track{URL: "http://subs/fr", Lang: "fra"}
	german := Track{URL: "http://subs/de", Lang: "deu"}
	hello := Cue{Start: time.Second, End: 3 * time.Second, Text: "HELLO"}
	read := func(_ context.Context, t Track) ([]Cue, error) {
		return []Cue{{Start: time.Second, End: 3 * time.Second, Text: t.Lang}}, nil
	}

	t.Run("captions in the video, when files are found", func(t *testing.T) {
		c := &Captions{Read: read}
		c.Start("film")
		c.Heard("film", hello)
		c.Choose("film", 0)
		c.Offer("film", []Track{english, french})
		tracks, chosen, _ := c.State("film")
		if chosen < 0 || !tracks[chosen].InVideo() {
			t.Fatalf("track %d of %+v is chosen, want the one in the video", chosen, tracks)
		}
		if text, _, _ := c.Line("film", 2*time.Second); text != "HELLO" {
			t.Errorf("line %q", text)
		}
	})
	t.Run("a file that moved", func(t *testing.T) {
		c := &Captions{Read: read}
		c.Start("film")
		c.Offer("film", []Track{english, french})
		c.Choose("film", 1)
		c.Offer("film", []Track{french, english, german})
		if tracks, chosen, _ := c.State("film"); chosen != 0 {
			t.Errorf("track %d of %+v is chosen, want the French one", chosen, tracks)
		}
	})
	t.Run("a file that is gone from a shorter list", func(t *testing.T) {
		c := &Captions{Read: read}
		c.Start("film")
		c.Offer("film", []Track{english, french, german})
		c.Choose("film", 2)
		c.Offer("film", []Track{english})
		if _, chosen, busy := c.State("film"); chosen != -1 || busy {
			t.Errorf("track %d is chosen, busy %v, want none", chosen, busy)
		}
		c.Heard("film", hello)
	})
}

func popOn(text string) []byte {
	return cta608.Serialize([]cta608.Token{
		cta608.SetMode{Mode: cta608.PopOn}, cta608.Command{Op: cta608.ENM},
		cta608.PAC{Row: 15, Pen: cta608.Pen{Color: cta608.White}}, cta608.Chars{Text: text},
		cta608.Command{Op: cta608.EOC},
	}, cta608.SerializeOptions{})
}

func TestBroadcastCaptionsDecodeInPictureOrder(t *testing.T) {
	var heard []Cue
	b := &Broadcast{Heard: func(c Cue) { heard = append(heard, c) }}
	frame := 33 * time.Millisecond
	pairs := popOn("HELLO")
	var frames []time.Duration
	for i := range len(pairs) / 2 {
		frames = append(frames, time.Duration(i)*frame)
	}
	for i := 0; i+1 < len(frames); i += 2 {
		frames[i], frames[i+1] = frames[i+1], frames[i]
	}
	for _, at := range frames {
		n := int(at / frame)
		unit := carriage.FrameSEINALU(pairs[2*n:2*n+2], nil, 2, carriage.CodecAVC)
		b.Frame(at, [][]byte{{0x09, 0xf0}, unit})
	}
	last := frames[len(frames)-1]
	for i := 1; i <= 30; i++ {
		b.Frame(last+time.Duration(i)*frame, [][]byte{{0x09, 0xf0}})
	}
	if len(heard) != 1 || heard[0].Text != "HELLO" {
		t.Fatalf("heard %+v", heard)
	}
	eocPair := pairs[len(pairs)-2:]
	first := 0
	for !bytes.Equal(pairs[2*first:2*first+2], eocPair) {
		first++
	}
	if eoc := time.Duration(first) * frame; heard[0].Start != eoc {
		t.Errorf(
			"shown at %v, want the frame that carried the end of caption, %v",
			heard[0].Start,
			eoc,
		)
	}
}
