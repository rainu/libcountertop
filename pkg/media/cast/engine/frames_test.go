package engine

import "testing"

func TestDetachedChildDoesNotCloseParent(t *testing.T) {
	p := &Page{session: "parent", target: "target", done: make(chan struct{})}
	in := &instance{pages: map[string]*Page{"parent": p, "child": p}}
	in.event("parent", "Target.detachedFromTarget", []byte(`{"sessionId":"child"}`))
	if in.pages["child"] != nil {
		t.Fatal("child mapping leaked")
	}
	select {
	case <-p.Done():
		t.Fatal("child closed parent")
	default:
	}
	in.pages["child"] = p
	in.event("", "Target.detachedFromTarget", []byte(`{"sessionId":"child"}`))
	select {
	case <-p.Done():
		t.Fatal("global child detach closed parent")
	default:
	}
	in.event("", "Target.detachedFromTarget", []byte(`{"sessionId":"parent"}`))
	select {
	case <-p.Done():
	default:
		t.Fatal("parent detach did not close parent")
	}
}
