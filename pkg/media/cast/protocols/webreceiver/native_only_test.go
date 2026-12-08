package webreceiver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ygelfand/libcountertop/pkg/media/cast"
)

// Removing the URL-specific browser backend must not remove generic Cast.
func TestLegacyYouTubeEndpointRemovedAndCastPlaysRetained(t *testing.T) {
	r := New(cast.Env{}, Options{})
	for _, path := range []string{"/youtube", "/youtube/"} {
		out := httptest.NewRecorder()
		r.handler().ServeHTTP(out, httptest.NewRequest(http.MethodGet, path, nil))
		if out.Code != http.StatusNotFound {
			t.Fatalf("%s returned %d", path, out.Code)
		}
	}
	out := httptest.NewRecorder()
	r.handler().ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/plays?type=video/mp4", nil))
	if out.Code != http.StatusOK || out.Body.String() != "false" {
		t.Fatal(out.Code, out.Body.String())
	}
}
