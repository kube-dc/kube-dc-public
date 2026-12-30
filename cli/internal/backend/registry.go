package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

var registryPassword = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)

// RegistryHost accepts only a DNS registry authority, optionally with a port.
// No URL scheme, credentials, path, command flags or Docker Hub shorthand.
func RegistryHost(authority string) bool {
	host, port, hasPort := strings.Cut(authority, ":")
	if hasPort {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
			return false
		}
	}
	if !strings.Contains(host, ".") || len(host) > 253 || net.ParseIP(host) != nil || strings.HasSuffix(host, ".localhost") {
		return false
	}
	for _, part := range strings.Split(host, ".") {
		if len(validation.IsDNS1123Label(part)) != 0 {
			return false
		}
	}
	return true
}

// RegistryLogin uses the authenticated managed-services endpoint. The token
// and the legacy shell command are never returned to the CLI output layer.
// Discard all server error bodies and redirect targets.
func (c *Client) RegistryLogin(ctx context.Context, namespace, name, expectedHost string, login func(string, io.Reader) error) error {
	if len(validation.IsDNS1123Label(namespace)) != 0 || len(validation.IsDNS1123Label(name)) != 0 || (expectedHost != "" && !RegistryHost(expectedHost)) || login == nil {
		return errors.New("invalid registry login target")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/ui/v1/managed-services/"+namespace+"/instances/"+name+"/registry-token", nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil || c.AccessToken == "" {
		return errors.New("registry login requires a verified HTTPS backend and tenant sign-in")
	}
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("could not reach the registry login API over HTTPS")
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest:
		return errors.New("select a managed container registry in this Project")
	case http.StatusServiceUnavailable:
		return errors.New("registry sign-in is unavailable, check your sign-in and the Organization registry setup")
	case http.StatusUnauthorized:
		return errors.New("registry sign-in expired or unavailable, sign in with kube-dc login")
	case http.StatusForbidden:
		return errors.New("registry login denied for this Project")
	case http.StatusNotFound:
		return errors.New("registry or registry login API not found")
	case http.StatusConflict:
		return errors.New("registry is not ready")
	case http.StatusTooManyRequests:
		return errors.New("too many registry login requests, retry later")
	default:
		return fmt.Errorf("registry login API returned HTTP %d", resp.StatusCode)
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var reply struct {
		Host      string    `json:"host"`
		Username  string    `json:"username"`
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &reply) != nil || !RegistryHost(reply.Host) || reply.Username != "kube-dc" || !registryPassword.MatchString(reply.Token) || !reply.ExpiresAt.After(time.Now()) {
		return errors.New("invalid or expired registry login response")
	}
	if expectedHost != "" && reply.Host != expectedHost {
		return errors.New("registry address changed, check the selected Project and registry endpoint")
	}
	return login(reply.Host, strings.NewReader(reply.Token+"\n"))
}
