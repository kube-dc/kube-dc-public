package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gorilla/websocket"
)

const tunnelsPath = "/api/ui/v1/tunnels/"

// TunnelTarget is an object of a Project and one of its TCP ports. The UID
// pins it: a replaced object of the same name is refused.
type TunnelTarget struct {
	Kind string // service or vm
	Name string
	UID  string
	Port int
}

// TunnelRefused is the backend's answer to a connection it does not open.
type TunnelRefused struct {
	Status  int
	Reason  string
	Message string
}

func (e *TunnelRefused) Error() string { return e.Message }

// TunnelsOffered says whether the installation has access tunnels. An older
// one answers and does not mention them.
func (c *Client) TunnelsOffered(ctx context.Context) (bool, error) {
	var info struct {
		AccessTunnel struct {
			Enabled bool `json:"enabled"`
		} `json:"accessTunnel"`
	}
	err := c.doWithLimit(ctx, http.MethodGet, "/api/platform/info", nil, &info, 1<<20)
	return info.AccessTunnel.Enabled, err
}

// OpenTunnel asks for one TCP connection to a target with the caller's own
// token. What goes over the WebSocket is in package forward.
func (c *Client) OpenTunnel(ctx context.Context, namespace string, t TunnelTarget) (*websocket.Conn, error) {
	query := url.Values{"kind": {t.Kind}, "name": {t.Name}, "uid": {t.UID}, "port": {strconv.Itoa(t.Port)}}
	conn, response, err := c.dialVerified(ctx, url.URL{Path: tunnelsPath + namespace, RawQuery: query.Encode()}, c.AccessToken)
	if err == nil {
		return conn, nil
	}
	if response == nil {
		return nil, err
	}
	defer response.Body.Close()
	refused := &TunnelRefused{Status: response.StatusCode}
	// The dialer keeps the beginning of the body only, which is enough.
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	var said struct{ Reason, Message string }
	if json.Unmarshal(body, &said) == nil && said.Reason != "" && said.Message != "" {
		refused.Reason, refused.Message = said.Reason, said.Message
	} else if response.StatusCode == http.StatusNotFound {
		refused.Reason, refused.Message = "not-available", "This installation has no access tunnel yet."
	} else {
		refused.Reason, refused.Message = "unavailable", fmt.Sprintf("The cloud answered with status %d.", response.StatusCode)
	}
	return nil, refused
}
