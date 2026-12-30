package backend

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/gorilla/websocket"
)

const vmSSHRelayPath = "/api/vm-ssh/relay"

var vmSSHRelayBearer = regexp.MustCompile(`^[a-zA-Z0-9_.~-]+$`)

func validVMSSHRelayBearer(ticket string) bool {
	return len(ticket) <= 8192 && vmSSHRelayBearer.MatchString(ticket)
}

// VMSSHCertificate contains the signed user certificate and the enrolled host
// key for the exact VM selected by the API. The private key stays in the CLI.
type VMSSHCertificate struct {
	VMUID              string            `json:"vmUID"`
	Username           string            `json:"username"`
	Host               string            `json:"host"`
	Port               int               `json:"port"`
	HostPublicKey      string            `json:"hostPublicKey"`
	HostKeyFingerprint string            `json:"hostKeyFingerprint"`
	Certificate        string            `json:"certificate"`
	ExpiresAt          time.Time         `json:"expiresAt"`
	Transport          string            `json:"transport,omitempty"`
	Relay              *VMSSHRelayTicket `json:"relay,omitempty"`
}

// VMSSHRelayTicket authorizes one native SSH tunnel until redemption or expiry.
type VMSSHRelayTicket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (t *VMSSHRelayTicket) Valid(now, certificateExpiry time.Time) bool {
	return t != nil && validVMSSHRelayBearer(t.Ticket) &&
		t.ExpiresAt.After(now) && !t.ExpiresAt.After(now.Add(35*time.Second)) && !t.ExpiresAt.After(certificateExpiry)
}

func (c *Client) IssueVMSSHCertificate(ctx context.Context, organization, project, vm, vmUID, publicKey string, relay bool) (*VMSSHCertificate, error) {
	if _, _, err := c.verifiedVMSSHOrigin(); err != nil {
		return nil, err
	}
	path := "/api/vm-ssh/orgs/" + pathEscape(organization) + "/projects/" + pathEscape(project) +
		"/vms/" + pathEscape(vm) + "/certificates"
	body := struct {
		VMUID     string `json:"vmUID,omitempty"`
		PublicKey string `json:"publicKey"`
		Transport string `json:"transport,omitempty"`
	}{VMUID: vmUID, PublicKey: publicKey}
	if relay {
		body.Transport = "relay"
	}

	// The certificate response establishes the host pin, and the request
	// carries a tenant bearer token. Keep both on the configured origin.
	client := *c
	httpClient := *c.http
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.http = &httpClient

	var result VMSSHCertificate
	if err := client.doWithLimit(ctx, http.MethodPost, path, body, &result, 32*1024); err != nil {
		if relay {
			// A response can include a one-use bearer ticket. Backend error
			// bodies and malformed success bodies must never reach stdout or stderr.
			var apiErr *APIError
			if errors.As(err, &apiErr) {
				return nil, fmt.Errorf("the backend declined private VM SSH (HTTP %d)", apiErr.Status)
			}
			return nil, fmt.Errorf("could not obtain a private VM SSH ticket from the backend")
		}
		return nil, err
	}
	return &result, nil
}

// OpenVMSSHRelay redeems a relay ticket on the configured backend origin.
func (c *Client) OpenVMSSHRelay(ctx context.Context, ticket string) (*websocket.Conn, error) {
	return c.openRelayPath(ctx, vmSSHRelayPath, ticket, "VM SSH relay")
}

// openRelayPath redeems a one-use relay ticket at path on the backend origin.
func (c *Client) openRelayPath(ctx context.Context, path, ticket, label string) (*websocket.Conn, error) {
	if !validVMSSHRelayBearer(ticket) {
		return nil, fmt.Errorf("invalid %s ticket", label)
	}
	conn, response, err := c.dialVerified(ctx, url.URL{Path: path}, ticket)
	if err != nil {
		if response != nil {
			response.Body.Close()
			return nil, fmt.Errorf("the backend declined the %s (HTTP %d)", label, response.StatusCode)
		}
		return nil, fmt.Errorf("open the verified %s: %w", label, err)
	}
	return conn, nil
}

// dialVerified opens a WebSocket on the backend origin with a bearer. The
// response is there when the backend answered something else.
func (c *Client) dialVerified(ctx context.Context, at url.URL, bearer string) (*websocket.Conn, *http.Response, error) {
	origin, tlsConfig, err := c.verifiedVMSSHOrigin()
	if err != nil {
		return nil, nil, err
	}
	dialer := websocket.Dialer{TLSClientConfig: tlsConfig.Clone(), HandshakeTimeout: 15 * time.Second}
	// A caller can cancel while the gateway is still upgrading the request.
	// Close the socket on cancellation as well as bounding the upgrade time.
	var stopDial func() bool
	dialer.NetDialContext = func(dialCtx context.Context, network, address string) (net.Conn, error) {
		socket, err := (&net.Dialer{}).DialContext(dialCtx, network, address)
		if err == nil {
			stopDial = context.AfterFunc(ctx, func() { _ = socket.Close() })
		}
		return socket, err
	}
	at.Scheme, at.Host = "wss", origin.Host
	// gorilla's DialContext returns non-101 responses without following redirects.
	conn, response, err := dialer.DialContext(ctx, at.String(), http.Header{"Authorization": {"Bearer " + bearer}})
	if stopDial != nil {
		stopDial()
	}
	return conn, response, err
}

func (c *Client) verifiedVMSSHOrigin() (*url.URL, *tls.Config, error) {
	origin, err := url.Parse(c.BaseURL)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.Opaque != "" || origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" {
		return nil, nil, fmt.Errorf("VM SSH requires a verified backend HTTPS origin")
	}
	transport, ok := c.http.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil || transport.TLSClientConfig.InsecureSkipVerify {
		return nil, nil, fmt.Errorf("VM SSH requires verified backend TLS")
	}
	return origin, transport.TLSClientConfig, nil
}
