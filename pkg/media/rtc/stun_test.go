package rtc

import (
	"context"
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"time"
)

const stunCookie = 0x2112A442

func stunServer(t *testing.T, seen net.IP, port uint16) string {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 20 {
				continue
			}
			out := binary.BigEndian.AppendUint16(nil, 0x0101)
			out = binary.BigEndian.AppendUint16(out, 12)
			out = append(out, buf[4:20]...)
			out = binary.BigEndian.AppendUint16(out, 0x0020)
			out = binary.BigEndian.AppendUint16(out, 8)
			out = append(out, 0, 1)
			out = binary.BigEndian.AppendUint16(out, port^(stunCookie>>16))
			out = binary.BigEndian.AppendUint32(
				out,
				binary.BigEndian.Uint32(seen.To4())^stunCookie,
			)
			_, _ = conn.WriteTo(out, from)
		}
	}()
	return "stun:" + conn.LocalAddr().String()
}

func answerWith(t *testing.T, stun ...string) string {
	t.Helper()
	a, err := New(Media{Audio: &tone{freq: 440}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := New(Media{Audio: &tone{freq: 660}}, nil, stun...)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	offer, err := a.Offer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := b.Accept(ctx, offer)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func TestTheAnswerCarriesThePublicAddressStunSees(t *testing.T) {
	url := stunServer(t, net.IPv4(203, 0, 113, 5), 50000)
	if got := answerWith(t, url); !strings.Contains(got, "203.0.113.5 50000 typ srflx") {
		t.Errorf("no public address in the answer:\n%s", got)
	}
	if got := answerWith(t); strings.Contains(got, "srflx") {
		t.Errorf("a public address without a stun server:\n%s", got)
	}
}

func TestASilentStunServerDoesNotHoldTheAnswerLong(t *testing.T) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	got := answerWith(t, "stun:"+conn.LocalAddr().String())
	if took := time.Since(start); took > stunWait+time.Second {
		t.Errorf("answered after %v, want about %v", took, stunWait)
	}
	if !strings.Contains(got, "typ host") {
		t.Errorf("no local address in the answer:\n%s", got)
	}
}
