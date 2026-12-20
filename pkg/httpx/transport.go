// Package httpx builds the HTTP transport used for Trac and GitLab.
//
// It limits how long a request may wait, not how long it may take: a server
// that stops answering fails the request, but a large attachment that keeps
// moving may take as long as it needs.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// Limits are the waiting limits of a transport.
type Limits struct {
	// Connect limits opening the TCP connection and the TLS handshake.
	Connect time.Duration
	// ResponseHeader limits the wait for the response headers once the
	// request has been sent.
	ResponseHeader time.Duration
	// Stall limits how long a connection may carry no data in either
	// direction while a request is in progress (upload or download).
	Stall time.Duration
}

// DefaultLimits are the limits for requests to Trac and GitLab.
var DefaultLimits = Limits{
	Connect:        30 * time.Second,
	ResponseHeader: 2 * time.Minute,
	Stall:          2 * time.Minute,
}

// Shared is the transport with DefaultLimits. Reuse it so clients share
// connections.
var Shared http.RoundTripper = NewTransport(DefaultLimits)

// NewTransport returns a transport that fails a request when the server stops
// answering for longer than the limits. Errors name the server.
func NewTransport(l Limits) http.RoundTripper {
	dialer := &net.Dialer{Timeout: l.Connect, KeepAlive: 30 * time.Second}
	base := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &stallConn{Conn: conn, stall: l.Stall}, nil
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second, // shorter than Stall, so idle connections close before their deadline
		TLSHandshakeTimeout:   l.Connect,
		ResponseHeaderTimeout: l.ResponseHeader,
		ExpectContinueTimeout: time.Second,
	}
	return &namedErrors{base: base}
}

// stallConn moves the connection deadline forward on every read and write, so
// it only expires when no data moves for the stall limit. A write also moves
// the read deadline, because a request was just sent and an answer is due.
type stallConn struct {
	net.Conn
	stall time.Duration
}

func (c *stallConn) Read(p []byte) (int, error) {
	if c.stall > 0 {
		_ = c.SetReadDeadline(time.Now().Add(c.stall))
	}
	return c.Conn.Read(p)
}

func (c *stallConn) Write(p []byte) (int, error) {
	if c.stall > 0 {
		_ = c.SetDeadline(time.Now().Add(c.stall))
	}
	return c.Conn.Write(p)
}

// namedErrors says in plain words which server stopped answering. Errors while
// reading a response body also get the server's name, which http.Client only
// adds to errors of the request itself.
type namedErrors struct {
	base http.RoundTripper
}

func (t *namedErrors) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, explain(req.URL.Host, err)
	}
	resp.Body = &namedBody{ReadCloser: resp.Body, host: req.URL.Host}
	return resp, nil
}

type namedBody struct {
	io.ReadCloser
	host string
}

func (b *namedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		if isTimeout(err) {
			return n, explain(b.host, err)
		}
		return n, fmt.Errorf("reading response from %s: %w", b.host, err)
	}
	return n, err
}

// TimeoutError reports a server that stopped answering. It does not unwrap
// to the network error on purpose: the GitLab library retries temporary
// network errors even for requests that create objects, and a create that
// timed out may still have happened on the server.
type TimeoutError struct {
	Host  string
	Cause string
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("%s stopped answering: %s", e.Host, e.Cause)
}

// Timeout reports true, so callers can tell a timeout from other failures.
func (e *TimeoutError) Timeout() bool { return true }

// explain turns a timeout into a TimeoutError and leaves other errors alone.
func explain(host string, err error) error {
	if isTimeout(err) {
		return &TimeoutError{Host: host, Cause: err.Error()}
	}
	return err
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
