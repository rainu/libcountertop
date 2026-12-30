package hls

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
	mp4codecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mp4/codecs"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
	tscodecs "github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts/codecs"
)

func openSegment(t *testing.T, picture bool, o Options) (*Stream, error) {
	t.Helper()
	sound := &mpegts.Track{Codec: &tscodecs.MPEG4Audio{Config: mpeg4audio.AudioSpecificConfig{
		Type: mpeg4audio.ObjectTypeAACLC, SampleRate: 48000, ChannelConfig: 2,
	}}}
	tracks := []*mpegts.Track{sound}
	video := &mpegts.Track{Codec: &tscodecs.H265{}}
	if picture {
		tracks = append(tracks, video)
	}
	var buf bytes.Buffer
	w := &mpegts.Writer{W: &buf, Tracks: tracks}
	if err := w.Initialize(); err != nil {
		t.Fatal(err)
	}
	for i := range int64(4) {
		if picture {
			if err := w.WriteH265(video, i*1920, i*1920, [][]byte{{0x26, 0x01, 0xaf}}); err != nil {
				t.Fatal(err)
			}
		}
		silence := []byte{0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c}
		if err := w.WriteMPEG4Audio(sound, i*1920, [][]byte{silence}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/live.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n" +
			"#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:1.0,\n/seg.ts\n"))
	})
	mux.HandleFunc("/seg.ts", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(buf.Bytes())
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := Open(ctx, srv.URL+"/live.m3u8", o)
	if err == nil {
		t.Cleanup(s.Close)
	}
	return s, err
}

func TestAStreamWithOnlyHEVCVideoIsRefusedByName(t *testing.T) {
	_, err := openSegment(t, true, Options{})
	refused, ok := errors.AsType[UnplayableVideo](err)
	if !ok || refused != "H265" {
		t.Fatalf("err %v, want H265 refused", err)
	}
	if want := "This stream's video is H265, which can't play here"; err.Error() != want {
		t.Errorf("message %q, want %q", err, want)
	}
}

func TestSoundStillOpensWithoutAPlayablePicture(t *testing.T) {
	for name, c := range map[string]struct {
		picture bool
		o       Options
	}{
		"a radio channel":        {false, Options{}},
		"HEVC played sound only": {true, Options{SoundOnly: true}},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := openSegment(t, c.picture, c.o)
			if err != nil {
				t.Fatal(err)
			}
			if s.Width != 0 {
				t.Errorf("width %d, want no picture", s.Width)
			}
		})
	}
}

func TestFragmentedTracksNameTheVideoThatCannotPlay(t *testing.T) {
	hevc := &fmp4.InitTrack{ID: 1, Codec: &mp4codecs.H265{}}
	avc := &fmp4.InitTrack{ID: 2, Codec: &mp4codecs.H264{}}
	aac := &fmp4.InitTrack{ID: 3, Codec: &mp4codecs.MPEG4Audio{}}
	for _, c := range []struct {
		tracks []*fmp4.InitTrack
		want   []string
	}{
		{[]*fmp4.InitTrack{hevc, aac}, []string{"H265"}},
		{[]*fmp4.InitTrack{hevc, avc, aac}, nil},
		{[]*fmp4.InitTrack{aac}, nil},
	} {
		if got := unseenTracks(c.tracks); !slices.Equal(got, c.want) {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
