package xmlrpc

import (
	"net/http"

	"github.com/bnidev/trac2gitlab/pkg/httpx"
	"github.com/kolo/xmlrpc"
)

type Client struct {
	*xmlrpc.Client
}

// NewClient creates a new XML-RPC client for a given endpoint URL. A nil
// transport uses httpx.Shared, which fails requests to a server that stops
// answering.
func NewClient(url string, transport http.RoundTripper) (*Client, error) {
	if transport == nil {
		transport = httpx.Shared
	}

	client, err := xmlrpc.NewClient(url, transport)
	if err != nil {
		return nil, err
	}

	return &Client{client}, nil
}
