package auth

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
)

// TokenErrorKind sorts a failed token request by what the caller may do next.
type TokenErrorKind int

const (
	// TokenOther is any failure that is neither of the kinds below: the
	// provider refused the request for another reason, or answered with
	// something that is not a token response.
	TokenOther TokenErrorKind = iota
	// TokenInvalidGrant is the provider's confirmed refusal of the grant
	// (RFC 6749 section 5.2, "invalid_grant"): the refresh token or the
	// authorization code is no longer usable. For a refresh, the session has
	// ended.
	TokenInvalidGrant
	// TokenRetryable is a failure that says nothing about the grant: the
	// request could not be sent or answered (transport failure, timeout), or
	// the provider answered 429 or 5xx.
	TokenRetryable
)

// TokenError is the error of a token request, and of reading the metadata that
// comes before it. Its message never contains the
// response body, a token, or the provider's error_description: providers can
// echo the presented credential there.
type TokenError struct {
	Kind TokenErrorKind
	// Status is the HTTP status, 0 when no response was received.
	Status int
	// Code is the OAuth "error" value of the response, when it had one.
	Code string
	// Sent reports whether the request may have reached the provider. It is
	// false only when the request certainly did not leave this process (for
	// example a refused connection).
	Sent bool
	err  error
}

func (e *TokenError) Error() string {
	switch {
	case e.Status == 0 && e.err != nil:
		return fmt.Sprintf("the identity provider could not be reached: %s", transportSummary(e.err))
	case e.Code != "":
		return fmt.Sprintf("the identity provider refused the request (HTTP %d, %s)", e.Status, safeCode(e.Code))
	case e.Status != 0:
		return fmt.Sprintf("the identity provider answered HTTP %d", e.Status)
	default:
		return "the identity provider returned an invalid token response"
	}
}

func (e *TokenError) Unwrap() error { return e.err }

// IsInvalidGrant reports whether err is the provider's confirmed refusal of
// the grant.
func IsInvalidGrant(err error) bool {
	var te *TokenError
	return errors.As(err, &te) && te.Kind == TokenInvalidGrant
}

// IsRetryable reports whether err is a token-request failure that says
// nothing about the grant.
func IsRetryable(err error) bool {
	var te *TokenError
	return errors.As(err, &te) && te.Kind == TokenRetryable
}

// knownCodes are the OAuth error codes a token endpoint may return (RFC 6749
// section 5.2, RFC 8628 section 3.5, RFC 8693, RFC 9449). Only these are ever
// printed: a provider can put anything in "error", a presented credential
// included.
var knownCodes = map[string]bool{
	"invalid_request": true, "invalid_client": true, "invalid_grant": true,
	"unauthorized_client": true, "unsupported_grant_type": true, "invalid_scope": true,
	"authorization_pending": true, "slow_down": true, "access_denied": true, "expired_token": true,
	"invalid_target": true, "invalid_dpop_proof": true, "use_dpop_nonce": true,
	"temporarily_unavailable": true, "server_error": true,
}

// safeCode returns code when it is a known OAuth error code, and a fixed text
// otherwise.
func safeCode(code string) string {
	if knownCodes[code] {
		return code
	}
	return "unrecognized error code"
}

// transportSummary names the kind of a transport failure with a fixed text.
// It never prints the error itself: net/http quotes the response's Location
// header in some of its errors, and a provider controls that header.
func transportSummary(err error) string {
	var netErr net.Error
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &dnsErr):
		return "the host name could not be resolved"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &certErr), errors.As(err, &unknownAuthority), errors.As(err, &hostnameErr), errors.As(err, &invalidCert):
		return "its TLS certificate is not trusted for this host"
	default:
		return "the connection failed"
	}
}

// maxTokenResponse bounds a token endpoint's answer. A token response is a
// few kilobytes.
const maxTokenResponse = 1 << 20

// postToken sends one form to a token endpoint and decodes the answer. It
// does not follow redirects whatever the client is configured to do: a 307
// or 308 would re-send the form, with its refresh token, authorization code or
// verifier, to the redirect target. client's transport and timeout are used.
func postToken(ctx context.Context, client *http.Client, tokenURL string, form url.Values) (*TokenResponse, error) {
	// The request goes to the transport directly: no redirect is followed,
	// and net/http's client never parses a Location header (it fails on a
	// malformed one before any redirect policy applies). A 3xx answer is then
	// an ordinary refusal.
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	if client.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, client.Timeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, &TokenError{Kind: TokenOther, err: err}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	// One request per connection: bytes a server sends after its answer can
	// then never reach net/http's log of unsolicited responses, which
	// would print them.
	req.Close = true
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, &TokenError{Kind: TokenRetryable, Sent: !notSent(err), err: err}
	}
	defer resp.Body.Close()
	// Only a 200 or an error status has a body worth reading. A redirect, a
	// protocol switch (whose "body" is the raw connection, which no timeout
	// bounds) or any other status is refused from its status alone.
	if resp.StatusCode != http.StatusOK && (resp.StatusCode < 400 || resp.StatusCode > 599) {
		return nil, &TokenError{Kind: TokenOther, Status: resp.StatusCode, Sent: true}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponse+1))
	if err != nil {
		return nil, &TokenError{Kind: TokenRetryable, Status: 0, Sent: true, err: err}
	}
	if resp.StatusCode != http.StatusOK {
		// The OAuth error code counts only from an answer that is in the
		// size limit and is one JSON object with exactly one string
		// "error": an ambiguous answer must not end a session.
		code, ok := "", false
		if len(body) <= maxTokenResponse {
			code, ok = oauthErrorCode(body)
		}
		e := &TokenError{Kind: TokenOther, Status: resp.StatusCode, Sent: true}
		if ok {
			e.Code = code
		}
		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			e.Kind = TokenRetryable
		case resp.StatusCode == http.StatusBadRequest && ok && code == "invalid_grant":
			e.Kind = TokenInvalidGrant
		}
		return nil, e
	}
	if len(body) > maxTokenResponse {
		return nil, &TokenError{Kind: TokenOther, Status: resp.StatusCode, Sent: true}
	}
	token, ok := decodeTokenResponse(body)
	if !ok {
		return nil, &TokenError{Kind: TokenOther, Status: resp.StatusCode, Sent: true}
	}
	return token, nil
}

// decodeTokenResponse reads a token endpoint's success answer strictly: one
// JSON object, each member this CLI uses at most once and of its type (no
// null), a non-empty access token, and a refresh token that is either absent
// or non-empty. A provider that keeps the refresh token omits it; an empty or
// repeated one is ambiguous, and the answer is refused rather than guessed.
func decodeTokenResponse(body []byte) (*TokenResponse, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var t TokenResponse
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := tok.(string)
		if !ok {
			return nil, false
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, false
		}
		var dst any
		switch key {
		case "access_token":
			dst = &t.AccessToken
		case "refresh_token":
			dst = &t.RefreshToken
		case "id_token":
			dst = &t.IDToken
		case "token_type":
			dst = &t.TokenType
		case "scope":
			dst = &t.Scope
		case "expires_in":
			dst = &t.ExpiresIn
		case "refresh_expires_in":
			dst = &t.RefreshExpiresIn
		case "error":
			// A success answer that names an error contradicts itself.
			return nil, false
		default:
			continue
		}
		if seen[key] || string(bytes.TrimSpace(raw)) == "null" {
			return nil, false
		}
		seen[key] = true
		if err := json.Unmarshal(raw, dst); err != nil {
			return nil, false
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	if t.AccessToken == "" || (seen["refresh_token"] && t.RefreshToken == "") {
		return nil, false
	}
	return &t, true
}

// oauthErrorCode reads the "error" member of an OAuth error answer. It
// reports false unless body is exactly one JSON object whose members decode
// and which has exactly one "error" member, a string.
func oauthErrorCode(body []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", false
	}
	code, found := "", 0
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return "", false
		}
		key, ok := tok.(string)
		if !ok {
			return "", false
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return "", false
		}
		switch key {
		case "access_token", "refresh_token", "id_token":
			// An error answer that also carries tokens contradicts itself.
			return "", false
		}
		if key == "error" {
			found++
			if string(bytes.TrimSpace(value)) == "null" {
				return "", false
			}
			if err := json.Unmarshal(value, &code); err != nil {
				return "", false
			}
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false // something after the object
	}
	return code, found == 1
}

// notSent reports whether a transport error certainly happened before the
// request was written: the connection was never established.
func notSent(err error) bool {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return true
	}
	return false
}

// ProviderMetadata is what a login reads of a realm's OpenID Provider
// metadata (/.well-known/openid-configuration).
type ProviderMetadata struct {
	Issuer string `json:"issuer"`
	// IssParameterSupported is RFC 9207's
	// authorization_response_iss_parameter_supported.
	IssParameterSupported bool `json:"authorization_response_iss_parameter_supported"`
}

// FetchProviderMetadata reads a realm's provider metadata with client, without
// following redirects.
func FetchProviderMetadata(ctx context.Context, client *http.Client, keycloakURL, realm string) (*ProviderMetadata, error) {
	noRedirects := *client
	noRedirects.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, Issuer(keycloakURL, realm)+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := noRedirects.Do(req)
	if err != nil {
		return nil, &TokenError{Kind: TokenRetryable, err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		kind := TokenOther
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			kind = TokenRetryable
		}
		return nil, &TokenError{Kind: kind, Status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponse+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxTokenResponse {
		return nil, fmt.Errorf("provider metadata is too large")
	}
	md, ok := decodeMetadata(body)
	if !ok {
		return nil, fmt.Errorf("provider metadata is invalid")
	}
	return md, nil
}

// decodeMetadata reads the two members a login uses strictly: one JSON
// object, "issuer" a non-empty string and the RFC 9207 flag a boolean, each at
// most once and never null. A document that omits the flag gets RFC 9207's
// default (false). Anything else is invalid, and the login then requires
// "iss" (see OAuthFlow.Login).
func decodeMetadata(body []byte) (*ProviderMetadata, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var md ProviderMetadata
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := tok.(string)
		if !ok {
			return nil, false
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, false
		}
		var dst any
		switch key {
		case "issuer":
			dst = &md.Issuer
		case "authorization_response_iss_parameter_supported":
			dst = &md.IssParameterSupported
		default:
			continue
		}
		if seen[key] || string(bytes.TrimSpace(raw)) == "null" {
			return nil, false
		}
		seen[key] = true
		if err := json.Unmarshal(raw, dst); err != nil {
			return nil, false
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF || md.Issuer == "" {
		return nil, false
	}
	return &md, true
}
