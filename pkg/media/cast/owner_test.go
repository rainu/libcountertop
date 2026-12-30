package cast

import (
	"context"
	"testing"
)

type owner struct {
	got []Message
}

func (*owner) Name() string         { return "engine" }
func (*owner) Namespaces() []string { return nil }
func (*owner) Run(context.Context)  {}
func (*owner) Owns(a App) bool      { return a.ID != "C35B0678" }
func (o *owner) Receive(_ *Application, m Message) ([]Message, error) {
	o.got = append(o.got, m)
	return nil, nil
}

func TestAnOwnerTakesTheWholeTransportOfAnAppWithoutAProtocol(t *testing.T) {
	o := &owner{}
	r := NewReceiver("Kitchen")
	r.Register(o)

	out, err := r.Receive(
		from(SenderID, NSReceiver, `{"type":"LAUNCH","requestId":1,"appId":"9AC194DC"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Destination != Broadcast {
		t.Fatalf("the launch gave %+v before the app was ready, want only the broadcast", out)
	}
	transport := status(t, out[0].Payload).Applications[0].TransportID

	for _, m := range []Message{
		toApp(SenderID, transport, NSConnection, `{"type":"CONNECT"}`),
		toApp(SenderID, transport, NSMedia, `{"type":"LOAD","requestId":2,"media":{"contentId":"x"}}`),
		toApp(SenderID, transport, "urn:x-cast:com.plexapp.plexcast", `{"type":"HELLO"}`),
	} {
		if _, err := r.Receive(m); err != nil {
			t.Fatal(err)
		}
	}
	if len(o.got) != 3 {
		t.Fatalf("the owner got %d of the three messages on the app's transport", len(o.got))
	}
	if !r.senders[SenderID] {
		t.Error("a sender connecting to an owned app is not known to the receiver")
	}
	if r.Media() != nil {
		t.Error("the receiver loaded media for an app it does not own")
	}

	sent := r.Advertise("9AC194DC", "Plex", []string{NSMedia, "urn:x-cast:com.plexapp.plexcast"})
	if len(sent) != 2 || sent[0].Destination != SenderID || sent[1].Destination != Broadcast {
		t.Fatalf("advertising sent %+v, want the launch's answer and the broadcast", sent)
	}
	if h, _ := Kind(sent[0].Payload); h.RequestID != 1 {
		t.Errorf("the launch was answered as request %d", h.RequestID)
	}
	for _, m := range sent {
		app := status(t, m.Payload).Applications[0]
		if app.DisplayName != "Plex" || len(app.Namespaces) != 2 ||
			app.Namespaces[1].Name != "urn:x-cast:com.plexapp.plexcast" {
			t.Errorf("after advertising, the app is %+v", app)
		}
	}
	if again := r.Advertise("9AC194DC", "Plex", []string{NSMedia}); len(again) != 1 {
		t.Errorf("advertising again sent %d messages, want only the broadcast", len(again))
	}
}

func TestALaunchIsAnsweredWhenItsAppEndsBeforeItIsReady(t *testing.T) {
	r := NewReceiver("Kitchen")
	r.Register(&owner{})
	if _, err := r.Receive(
		from(SenderID, NSReceiver, `{"type":"LAUNCH","requestId":7,"appId":"9AC194DC"}`),
	); err != nil {
		t.Fatal(err)
	}
	var answers []Message
	for _, m := range r.End() {
		if m.Destination == SenderID {
			answers = append(answers, m)
		}
	}
	if len(answers) != 1 {
		t.Fatalf("the launch got %d answers, want one", len(answers))
	}
	if h, _ := Kind(answers[0].Payload); h.RequestID != 7 || h.Type != TypeLaunchFail {
		t.Errorf("the launch was answered with %s", answers[0].Payload)
	}
}

func TestAnAppTheOwnerTurnsDownStaysWithTheReceiver(t *testing.T) {
	o := &owner{}
	r := NewReceiver("Kitchen")
	r.Register(o)
	r.Player = &player{}

	out := answered(
		t,
		r,
		from(SenderID, NSReceiver, `{"type":"LAUNCH","requestId":1,"appId":"C35B0678"}`),
	)
	transport := status(t, out.Payload).Applications[0].TransportID
	if _, err := r.Receive(toApp(SenderID, transport, NSMedia,
		`{"type":"LOAD","requestId":2,"media":{"contentId":"http://x/a.mp3"}}`)); err != nil {
		t.Fatal(err)
	}
	if len(o.got) != 0 || r.Media() == nil {
		t.Errorf("the owner got %d messages and the receiver loaded %v", len(o.got), r.Media())
	}
}
