package stremioapp

import (
	"testing"

	"github.com/ygelfand/libcountertop/pkg/display/shell"
)

func TestTheHomePageStaysUpWhileACodeWaits(t *testing.T) {
	waiting := true
	p := &Page{name: "home", signing: func() bool { return waiting }}
	if p.Timeout() != signWait {
		t.Fatalf("waiting: %v", p.Timeout())
	}
	waiting = false
	if p.Timeout() != shell.AppTimeout {
		t.Fatalf("not waiting: %v", p.Timeout())
	}
}
