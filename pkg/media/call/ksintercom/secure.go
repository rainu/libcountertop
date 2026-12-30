package ksintercom

import (
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/gorilla/websocket"

	"github.com/ygelfand/libcountertop/pkg/network/trust"
)

// handshake is the first byte of every TLS connection.
const handshake = 0x16

// Kiosks use self-signed certificates and never check each other's.
var unverified = &tls.Config{
	MinVersion:         tls.VersionTLS12,
	InsecureSkipVerify: true,
} //nolint:gosec // the shared key is what proves a kiosk

var (
	client = &http.Client{
		Timeout:   requestWait,
		Transport: &http.Transport{TLSClientConfig: unverified},
	}
	dialer = &websocket.Dialer{HandshakeTimeout: requestWait, TLSClientConfig: unverified}
)

func serving() (*tls.Config, error) {
	cert, err := trust.NewCertificate()
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	}, nil
}

func scheme(name string, secure bool) string {
	if secure {
		return name + "s"
	}
	return name
}

// listener takes plain and TLS connections on one port.
type listener struct {
	net.Listener
	config *tls.Config
}

func (l listener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &eitherConn{Conn: conn, config: l.config}, nil
}

// eitherConn settles on TLS or plain at the first byte read.
type eitherConn struct {
	net.Conn
	config *tls.Config

	once    sync.Once
	failed  error
	settled atomic.Pointer[net.Conn]
}

func (c *eitherConn) settle() {
	first := make([]byte, 1)
	if _, err := io.ReadFull(c.Conn, first); err != nil {
		c.failed = err
		return
	}
	var conn net.Conn = &replayed{Conn: c.Conn, r: io.MultiReader(bytes.NewReader(first), c.Conn)}
	if first[0] == handshake {
		conn = tls.Server(conn, c.config)
	}
	c.settled.Store(&conn)
}

func (c *eitherConn) current() net.Conn {
	if conn := c.settled.Load(); conn != nil {
		return *conn
	}
	return c.Conn
}

func (c *eitherConn) Read(b []byte) (int, error) {
	c.once.Do(c.settle)
	if c.failed != nil {
		return 0, c.failed
	}
	return c.current().Read(b)
}

func (c *eitherConn) Write(b []byte) (int, error) { return c.current().Write(b) }
func (c *eitherConn) Close() error                { return c.current().Close() }

type replayed struct {
	net.Conn
	r io.Reader
}

func (r *replayed) Read(b []byte) (int, error) { return r.r.Read(b) }
