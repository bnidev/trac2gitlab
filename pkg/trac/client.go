package trac

import (
	"fmt"
	"log/slog"
	"net/http"
	neturl "net/url"
	"slices"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/pkg/httpx"
	"github.com/bnidev/trac2gitlab/pkg/xmlrpc"
)

// transport carries every request to Trac. Tests replace it to use short limits.
var transport http.RoundTripper = httpx.Shared

type Client struct {
	rpc       *xmlrpc.Client
	url       string // the XML-RPC endpoint, without credentials
	onWarning func(ConversionWarning)
}

type basicAuthTransport struct {
	username string
	password string
	base     http.RoundTripper
}

func (t *basicAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.SetBasicAuth(t.username, t.password)
	return t.base.RoundTrip(clone)
}

// redactURL drops any user:password from a URL, so it can go into a message.
func redactURL(raw string) string {
	u, err := neturl.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

// NewTracClient creates a new Trac XML-RPC client.
func NewTracClient(config *config.Config) (*Client, error) {
	url := fmt.Sprintf("%s%s", config.Trac.BaseURL, config.Trac.RPCPath)

	slog.Debug("Creating Trac XML-RPC client", "url", url)

	rt := transport
	username, password := config.Trac.Username, config.Trac.Password
	if config.Trac.HtaccessUser != "" {
		username, password = config.Trac.HtaccessUser, config.Trac.HtaccessPass
	}
	if username != "" {
		rt = &basicAuthTransport{
			username: username,
			password: password,
			base:     rt,
		}
	}
	rpcClient, err := xmlrpc.NewClient(url, rt)
	if err != nil {
		return nil, err
	}
	return &Client{rpc: rpcClient, url: redactURL(url)}, nil
}

// CheckPluginVersion checks the Trac XML-RPC plugin version.
func (c *Client) CheckPluginVersion() ([]int64, error) {
	var version []int64
	err := c.rpc.Call("system.getAPIVersion", nil, &version)
	return version, err
}

// GetAvailableMethods retrieves the list of available XML-RPC methods from the Trac server.
func (c *Client) GetAvailableMethods() ([]string, error) {
	var methods []string
	err := c.rpc.Call("system.listMethods", nil, &methods)
	if err != nil {
		return nil, err
	}

	return methods, nil
}

// GetAttachmentList retrieves the list of attachments for a given ticket ID.
func (c *Client) ValidateExpectedMethods() error {
	methods, err := c.GetAvailableMethods()
	if err != nil {
		if strings.Contains(err.Error(), "bad status code - 404") {
			return fmt.Errorf("no XML-RPC endpoint at %s (HTTP 404). Check the RPC path, usually /xmlrpc or /login/xmlrpc, "+
				"and that the XML-RPC plugin is installed and enabled. Trac 1.4 and newer need the plugin from trac-hacks.org, not PyPI", c.url)
		}
		return fmt.Errorf("failed to get available methods: %w", err)
	}

	expected := []string{"ticket.get", "ticket.query", "wiki.getPage"}
	for _, want := range expected {
		if !slices.Contains(methods, want) {
			return fmt.Errorf("missing expected method: %s", want)
		}
	}

	slog.Debug("Trac XML-RPC plugin method validation successful. All expected methods are available.")
	return nil
}

// ValidatePluginVersion checks if the Trac XML-RPC plugin version is compatible.
func (c *Client) ValidatePluginVersion() error {
	version, err := c.CheckPluginVersion()
	if err != nil {
		return fmt.Errorf("failed to check plugin version: %w", err)
	}

	if len(version) < 3 {
		return fmt.Errorf("unexpected version format: %v", version)
	}

	epoch, major, minor := version[0], version[1], version[2]

	// Required minimum version
	const requiredEpoch = 1
	const requiredMajor = 1
	const requiredMinor = 9

	if epoch < requiredEpoch ||
		(epoch == requiredEpoch && major < requiredMajor) ||
		(epoch == requiredEpoch && major == requiredMajor && minor < requiredMinor) {
		return fmt.Errorf(
			"incompatible Trac XML-RPC plugin version: %d.%d.%d (minimum required: %d.%d.%d)",
			epoch, major, minor, requiredEpoch, requiredMajor, requiredMinor,
		)
	}

	formattedVersion := fmt.Sprintf("%d.%d.%d", epoch, major, minor)
	slog.Debug("Trac XML-RPC plugin version check successful", "version", formattedVersion)
	return nil
}
