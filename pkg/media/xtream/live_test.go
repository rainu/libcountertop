package xtream

import (
	"net/http"
	"testing"
)

func TestALiveURLLeadsBackToItsChannel(t *testing.T) {
	c, err := NewClient("http://tv.example:8080/", "a b", "p/w", http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := c.LiveChannel(c.LiveURL(101)); !ok || id != 101 {
		t.Fatalf("channel %d, %v", id, ok)
	}
	other, _ := NewClient("http://tv.example:8080/", "someone", "else", http.DefaultClient)
	for _, u := range []string{
		other.LiveURL(101),
		"http://tv.example:8080/movie/a%20b/p%2Fw/101.mp4",
		"https://www.youtube.com/watch?v=abc",
	} {
		if id, ok := c.LiveChannel(u); ok {
			t.Fatalf("%q read as channel %d", u, id)
		}
	}
}
