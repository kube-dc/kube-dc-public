package backend

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

// VPN access API (/api/vpn/orgs/{organization}/...). The contract is
// ui/backend/openapi/paths/vpn.yaml in the kube-dc repository. Errors are
// {code, message}; they come back as *VPNError.

// vpnMaxResponse bounds a VPN response: a profile with its certificates is a
// few KiB, a device list of a large Organization well under this.
const vpnMaxResponse = 4 << 20

// VPNError is a refusal of the VPN API, such as NoProject or DeviceLimit.
type VPNError struct {
	Status  int
	Code    string
	Message string
}

func (e *VPNError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("VPN access answered %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// vpnError turns the API's {code, message} body into a *VPNError. Any other
// error is returned unchanged.
func vpnError(err error) error {
	var api *APIError
	if !errors.As(err, &api) {
		return err
	}
	out := &VPNError{Status: api.Status}
	if code, ok := api.Details["code"].(string); ok {
		out.Code = code
	}
	if msg, ok := api.Details["message"].(string); ok {
		out.Message = msg
	}
	if out.Code == "" && out.Message == "" {
		if api.Status >= 300 && api.Status < 400 {
			out.Message = "The cloud answered with a redirect, which is not followed."
			return out
		}
		if api.Status == 404 {
			// The backend answers 404 before anything else when VPN
			// access is off on the installation.
			out.Code, out.Message = "NotFound", "VPN access is not available on this installation, or the item does not exist."
			return out
		}
		return err
	}
	return out
}

// VPNProject is a Project a gateway reaches.
type VPNProject struct {
	Name    string `json:"name" yaml:"name"`
	CIDR    string `json:"cidr" yaml:"cidr"`
	DNSZone string `json:"dnsZone,omitempty" yaml:"dnsZone,omitempty"`
}

// VPNEndpointPort is one engine's port on the gateway address.
type VPNEndpointPort struct {
	Engine    string `json:"engine" yaml:"engine"`
	Transport string `json:"transport" yaml:"transport"`
	Port      int    `json:"port" yaml:"port"`
}

// VPNEndpoint is where clients connect.
type VPNEndpoint struct {
	Host  string            `json:"host,omitempty" yaml:"host,omitempty"`
	Ports []VPNEndpointPort `json:"ports,omitempty" yaml:"ports,omitempty"`
}

// VPNCount is a current value and its limit.
type VPNCount struct {
	Current int `json:"current" yaml:"current"`
	Limit   int `json:"limit,omitempty" yaml:"limit,omitempty"`
}

// VPNGateway is a gateway as the caller sees it.
type VPNGateway struct {
	Name            string       `json:"name" yaml:"name"`
	Engines         []string     `json:"engines" yaml:"engines"`
	Exposure        string       `json:"exposure" yaml:"exposure"`
	Phase           string       `json:"phase,omitempty" yaml:"phase,omitempty"`
	Endpoint        *VPNEndpoint `json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	Mode            string       `json:"mode" yaml:"mode"`
	ProfilesAllowed bool         `json:"profilesAllowed" yaml:"profilesAllowed"`
	ProfileDays     int          `json:"profileDays" yaml:"profileDays"`
	AppSessionHours int          `json:"appSessionHours" yaml:"appSessionHours"`
	MaxPerPerson    int          `json:"maxPerPerson" yaml:"maxPerPerson"`
	Devices         VPNCount     `json:"devices" yaml:"devices"`
	Projects        []VPNProject `json:"projects" yaml:"projects"`
	ReachKnown      bool         `json:"reachKnown" yaml:"reachKnown"`
}

// VPNDevice is a registered device or downloadable profile.
type VPNDevice struct {
	ID            string `json:"id" yaml:"id"`
	UID           string `json:"uid" yaml:"uid"`
	Gateway       string `json:"gateway" yaml:"gateway"`
	Name          string `json:"name,omitempty" yaml:"name,omitempty"`
	Owner         string `json:"owner" yaml:"owner"`
	Kind          string `json:"kind" yaml:"kind"`
	Engine        string `json:"engine" yaml:"engine"`
	TunnelAddress string `json:"tunnelAddress" yaml:"tunnelAddress"`
	CreatedAt     string `json:"createdAt" yaml:"createdAt"`
	ExpiresAt     string `json:"expiresAt" yaml:"expiresAt"`
	Phase         string `json:"phase,omitempty" yaml:"phase,omitempty"`
	Reason        string `json:"reason,omitempty" yaml:"reason,omitempty"`
	LastHandshake string `json:"lastHandshake,omitempty" yaml:"lastHandshake,omitempty"`
}

// VPNConnection is what a client needs besides its private key.
type VPNConnection struct {
	Engine         string `json:"engine" yaml:"engine"`
	Host           string `json:"host" yaml:"host"`
	Port           int    `json:"port" yaml:"port"`
	Transport      string `json:"transport" yaml:"transport"`
	TunnelAddress  string `json:"tunnelAddress" yaml:"tunnelAddress"`
	GatewayAddress string `json:"gatewayAddress" yaml:"gatewayAddress"`
	// MTU is the largest tunnel MTU the gateway takes (WireGuard), or 0
	// while the gateway has not reported it.
	MTU             int          `json:"mtu,omitempty" yaml:"mtu,omitempty"`
	ServerPublicKey string       `json:"serverPublicKey,omitempty" yaml:"serverPublicKey,omitempty"`
	CA              string       `json:"ca,omitempty" yaml:"ca,omitempty"`
	Certificate     string       `json:"certificate,omitempty" yaml:"certificate,omitempty"`
	TLSCrypt        string       `json:"tlsCrypt,omitempty" yaml:"-"`
	ServerName      string       `json:"serverName,omitempty" yaml:"serverName,omitempty"`
	Routes          []string     `json:"routes" yaml:"routes"`
	DNSZones        []string     `json:"dnsZones,omitempty" yaml:"dnsZones,omitempty"`
	Projects        []VPNProject `json:"projects,omitempty" yaml:"projects,omitempty"`
	ExpiresAt       string       `json:"expiresAt" yaml:"expiresAt"`
}

// VPNProfile is a profile file with a placeholder where the device's
// private key goes: the platform never has the key.
type VPNProfile struct {
	FileName              string `json:"fileName" yaml:"fileName"`
	Content               string `json:"content" yaml:"content"`
	PrivateKeyPlaceholder string `json:"privateKeyPlaceholder" yaml:"privateKeyPlaceholder"`
}

// VPNRegistration is the answer to a registration.
type VPNRegistration struct {
	Device     VPNDevice     `json:"device" yaml:"device"`
	Connection VPNConnection `json:"connection" yaml:"connection"`
	Profile    *VPNProfile   `json:"profile,omitempty" yaml:"profile,omitempty"`
}

// VPNRegisterRequest registers a device. It carries a public key or a
// certificate request, never a private key.
type VPNRegisterRequest struct {
	Gateway            string `json:"gateway"`
	Engine             string `json:"engine"`
	Kind               string `json:"kind"`
	Name               string `json:"name,omitempty"`
	WireGuardPublicKey string `json:"wireguardPublicKey,omitempty"`
	CertificateRequest string `json:"certificateRequest,omitempty"`
	Subject            string `json:"subject,omitempty"`
}

func vpnPath(org string, parts ...string) string {
	p := "/api/vpn/orgs/" + pathEscape(org)
	for _, s := range parts {
		p += "/" + pathEscape(s)
	}
	return p
}

// VPNGateways lists the Organization's gateways and what each reaches for
// the caller. UsableVPNGateways keeps those the caller could use.
func (c *Client) VPNGateways(ctx context.Context, org string) ([]VPNGateway, error) {
	var out struct {
		Gateways []VPNGateway `json:"gateways"`
	}
	if err := c.doWithLimit(ctx, "GET", vpnPath(org, "gateways"), nil, &out, vpnMaxResponse); err != nil {
		return nil, vpnError(err)
	}
	return out.Gateways, nil
}

// UsableVPNGateways leaves out a gateway known to reach none of the caller's
// Projects; one whose reach cannot be checked now is kept. An Organization
// admin issuing a profile for someone else looks at every gateway instead:
// the service decides for that person.
func UsableVPNGateways(gws []VPNGateway) []VPNGateway {
	usable := make([]VPNGateway, 0, len(gws))
	for _, g := range gws {
		if !g.ReachKnown || len(g.Projects) > 0 {
			usable = append(usable, g)
		}
	}
	return usable
}

// VPNDevices lists the caller's devices; all lists every device of the
// Organization (Organization admins). gateway, when set, keeps one gateway's.
func (c *Client) VPNDevices(ctx context.Context, org string, all bool, gateway string) ([]VPNDevice, error) {
	q := url.Values{}
	if all {
		q.Set("all", "true")
	}
	if gateway != "" {
		q.Set("gateway", gateway)
	}
	p := vpnPath(org, "devices")
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	var out struct {
		Devices []VPNDevice `json:"devices"`
	}
	if err := c.doWithLimit(ctx, "GET", p, nil, &out, vpnMaxResponse); err != nil {
		return nil, vpnError(err)
	}
	return out.Devices, nil
}

// VPNRegister registers a device or a downloadable profile.
func (c *Client) VPNRegister(ctx context.Context, org string, req VPNRegisterRequest) (*VPNRegistration, error) {
	var out VPNRegistration
	if err := c.doWithLimit(ctx, "POST", vpnPath(org, "devices"), req, &out, vpnMaxResponse); err != nil {
		return nil, vpnError(err)
	}
	return &out, nil
}

// VPNRenew gives a WireGuard app device a new expiry, and wakes its gateway.
// A device that has ended is refused as NotRenewable: register again.
func (c *Client) VPNRenew(ctx context.Context, org, id string) (*VPNDevice, error) {
	var out VPNDevice
	if err := c.doWithLimit(ctx, "POST", vpnPath(org, "devices", id, "renew"), nil, &out, vpnMaxResponse); err != nil {
		return nil, vpnError(err)
	}
	return &out, nil
}

// VPNRevoke revokes a device: its sessions end and it cannot connect again.
func (c *Client) VPNRevoke(ctx context.Context, org, id string) error {
	if err := c.doWithLimit(ctx, "DELETE", vpnPath(org, "devices", id), nil, nil, vpnMaxResponse); err != nil {
		return vpnError(err)
	}
	return nil
}
