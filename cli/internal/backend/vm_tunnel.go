package backend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gorilla/websocket"
)

const vmTunnelPath = "/api/ui/v1/vm/tunnel"

// VMTunnelTicket authorizes one TCP connection to a VM port until redemption
// or expiry (about 30 seconds). It is a bearer secret: never print it.
type VMTunnelTicket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
	Port      int       `json:"port"`
	VMUID     string    `json:"vmUID"`
}

// Valid reports whether the ticket can still be redeemed.
func (t *VMTunnelTicket) Valid(now time.Time) bool {
	return t != nil && validVMSSHRelayBearer(t.Ticket) && t.ExpiresAt.After(now.Add(2*time.Second)) &&
		!t.ExpiresAt.After(now.Add(35*time.Second))
}

// GuestCredentials is the login the platform keeps on a VM.
type GuestCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func vmAPIPath(namespace, vm, action string) string {
	return "/api/ui/v1/vm/" + pathEscape(namespace) + "/machines/" + pathEscape(vm) + "/" + action
}

// IssueVMTunnel asks for a one-use RDP tunnel ticket to a Windows VM. The
// backend requires permission to update the VM. vmUID, when set, pins the VM.
func (c *Client) IssueVMTunnel(ctx context.Context, namespace, vm, vmUID string) (*VMTunnelTicket, error) {
	if _, _, err := c.verifiedVMSSHOrigin(); err != nil {
		return nil, err
	}
	body := struct {
		Kind string `json:"kind"`
		UID  string `json:"uid,omitempty"`
	}{Kind: "rdp", UID: vmUID}
	var result VMTunnelTicket
	if err := c.doWithLimit(ctx, "POST", vmAPIPath(namespace, vm, "tunnels"), body, &result, 16*1024); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			// Error bodies carry no ticket; show the backend's reason.
			if msg, ok := apiErr.Details["message"].(string); ok && msg != "" {
				return nil, fmt.Errorf("the backend declined the RDP tunnel (HTTP %d): %s", apiErr.Status, msg)
			}
			return nil, fmt.Errorf("the backend declined the RDP tunnel (HTTP %d)", apiErr.Status)
		}
		return nil, fmt.Errorf("could not obtain an RDP tunnel ticket from the backend")
	}
	if !result.Valid(time.Now()) || result.Port != 3389 {
		return nil, fmt.Errorf("the backend returned an unusable RDP tunnel ticket")
	}
	return &result, nil
}

// OpenVMTunnel redeems a tunnel ticket. Binary frames carry the TCP bytes;
// text frames are control messages.
func (c *Client) OpenVMTunnel(ctx context.Context, ticket string) (*websocket.Conn, error) {
	return c.openRelayPath(ctx, vmTunnelPath, ticket, "RDP tunnel")
}

// VMGuestCredentials reads the platform's guest login for a VM with the
// caller's token.
func (c *Client) VMGuestCredentials(ctx context.Context, namespace, vm string) (*GuestCredentials, error) {
	var out struct {
		GuestCredentials
		Data *GuestCredentials `json:"data"`
	}
	if err := c.doWithLimit(ctx, "GET", vmAPIPath(namespace, vm, "credentials"), nil, &out, 16*1024); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			return nil, fmt.Errorf("read guest credentials (HTTP %d)", apiErr.Status)
		}
		return nil, fmt.Errorf("read guest credentials: %w", err)
	}
	if out.Data != nil {
		return out.Data, nil
	}
	return &out.GuestCredentials, nil
}
