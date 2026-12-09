package urlplayer

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
	"github.com/ygelfand/libcountertop/pkg/media/playback"
)

// Exercise complete decode, not merely the first picture: MPEG-PS seeks can
// expose both a partial audio packet and non-random-access video preroll.
func TestNativeFixtureSeekRegression(t *testing.T) {
	helper, root := os.Getenv("ECHOLOCAL_NATIVE_HELPER"), os.Getenv("ECHOLOCAL_NATIVE_FIXTURES")
	if helper == "" || root == "" {
		t.Skip("explicit synthetic native fixtures required")
	}
	server := httptest.NewServer(http.FileServer(http.Dir(root)))
	defer server.Close()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		t.Run(entry.Name(), func(t *testing.T) {
			for _, at := range []time.Duration{0, 6 * time.Second, 2 * time.Second} {
				t.Run(at.String(), func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
					defer cancel()
					p := New(
						Options{
							Native: &Native{Helper: helper},
							Screen: true,
							HTTP:   server.Client(),
						},
					)
					tr := p.track(cast.Media{ContentID: server.URL + "/" + entry.Name()}, nil, at)
					defer tr.close()
					if err := tr.openNative(ctx); err != nil {
						t.Fatal(err)
					}
					var pictures atomic.Int64
					done := make(chan error, 1)
					go func() {
						for {
							data, pts, err := tr.picture.Next(ctx)
							if err != nil {
								done <- err
								return
							}
							if len(data) == 0 || (tr.picture.Codec == playback.RGBA && pts < at) {
								done <- errors.New("invalid seek picture")
								tr.close()
								return
							}
							pictures.Add(1)
						}
					}()
					samples := 0
					for {
						pcm, err := tr.dec.next()
						samples += len(pcm) / 2
						if errors.Is(err, io.EOF) {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
					}
					if err := <-done; !errors.Is(err, io.EOF) {
						t.Fatal(err)
					}
					if pictures.Load() == 0 || samples == 0 {
						t.Fatal("seek lost audio or video")
					}
					d := tr.dec.(*nativeDecoder)
					<-d.done
					if d.cmd.ProcessState == nil {
						t.Fatal("helper not reaped")
					}
					t.Logf("pictures=%d pcm_frames=%d", pictures.Load(), samples)
				})
			}
		})
	}
}

func TestNativeSeekDiagnostic(t *testing.T) {
	for _, code := range []string{"SEEK_UNSUPPORTED", "INVALID_COMPRESSED_DATA"} {
		message := nativeMessage(nativeFailure(code))
		if !strings.Contains(message, "[ "+code+" ]") || len(message) < len(code)+30 {
			t.Fatal("missing actionable diagnostic")
		}
	}
}

// Rejected transport seeks must not replace the current track or lose controls.
func TestRejectedSeekKeepsPlaybackUsable(t *testing.T) {
	output := &fakeOutput{}
	p := New(Options{Output: output})
	raw := serve(t, "audio/wav", wavFile(outRate, ramp(outRate)), false)
	if err := p.Load(cast.Media{ContentID: raw}, 0, true); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	output.wait(t, "play")
	before := p.cur
	if err := p.Seek(5 * time.Second); err == nil {
		t.Fatal("non-range source accepted seek")
	}
	if p.cur != before {
		t.Fatal("rejected seek replaced current source")
	}
	if err := p.Pause(); err != nil {
		t.Fatal(err)
	}
	if err := p.Play(); err != nil {
		t.Fatal(err)
	}
	if err := p.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := p.Load(
		cast.Media{ContentID: serve(t, "audio/wav", wavFile(outRate, ramp(outRate)), true)},
		0,
		true,
	); err != nil {
		t.Fatal(err)
	}
	output.wait(t, "play pause resume stop play")
}

func TestNativeHTTPSAndUnavailableSeek(t *testing.T) {
	helper, root := os.Getenv("ECHOLOCAL_NATIVE_HELPER"), os.Getenv("ECHOLOCAL_NATIVE_FIXTURES")
	if helper == "" || root == "" {
		t.Skip("explicit native fixtures required")
	}
	tls := httptest.NewTLSServer(http.FileServer(http.Dir(root)))
	defer tls.Close()
	for _, name := range []string{"ps-mpeg1-mp2.mpg", "ps-mpeg2-ac3.mpg", "mp4-h264-aac-lc.mp4"} {
		for _, at := range []time.Duration{0, 6 * time.Second, 2 * time.Second} {
			t.Run(name+"/"+at.String(), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				p := New(Options{Native: &Native{Helper: helper}, Screen: true, HTTP: tls.Client()})
				tr := p.track(cast.Media{ContentID: tls.URL + "/" + name}, nil, at)
				defer tr.close()
				if err := tr.begin(ctx); err != nil {
					t.Fatal(err)
				}
				if _, pts, err := tr.picture.Next(
					ctx,
				); err != nil ||
					tr.picture.Codec == playback.RGBA && pts < at {
					t.Fatal("HTTPS seek failed", err)
				}
				if name == "mp4-h264-aac-lc.mp4" && tr.format != MP4 {
					t.Fatal("ordinary MP4 route changed")
				}
			})
		}
	}
	data, err := os.ReadFile(root + "/ps-mpeg1-mp2.mpg")
	if err != nil {
		t.Fatal(err)
	}
	sequential := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) }),
	)
	defer sequential.Close()
	p := New(Options{Native: &Native{Helper: helper}, Screen: true, HTTP: sequential.Client()})
	tr := p.track(cast.Media{ContentID: sequential.URL}, nil, 6*time.Second)
	if err := tr.openNative(tr.ctx); !strings.Contains(nativeMessage(err), "SEEK_UNSUPPORTED") {
		t.Fatal("non-range seek did not explain limitation", err)
	}
	tr.close()
	restarted := p.track(cast.Media{ContentID: sequential.URL}, nil, 0)
	defer restarted.close()
	if err := restarted.openNative(restarted.ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := restarted.picture.Next(restarted.ctx); err != nil {
		t.Fatal("playback after unavailable seek failed", err)
	}
}
