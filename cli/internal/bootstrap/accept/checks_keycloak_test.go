package accept

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCheckLegacyTokenExchange(t *testing.T) {
	// The two answers are those of Keycloak 26.8.0 with and without `preview`.
	for name, tc := range map[string]struct {
		body string
		want Outcome
	}{
		"legacy exchange on": {`{"error":"invalid_request","error_description":"Invalid token"}`, Fail},
		"standard only":      {`{"error":"invalid_request","error_description":"Standard token exchange is not enabled for the requested client"}`, Pass},
		"no exchange at all": {`{"error":"unsupported_grant_type","error_description":"Unsupported grant_type"}`, Pass},
		"another answer":     {`{"error":"invalid_client"}`, Skipped},
		"not JSON":           {`<html>503</html>`, Skipped},
	} {
		t.Run(name, func(t *testing.T) {
			var asked *http.Request
			var form url.Values
			o := Options{Domain: "example.com", httpClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				b, _ := io.ReadAll(r.Body)
				asked = r
				form, _ = url.ParseQuery(string(b))
				return &http.Response{StatusCode: 400, Status: "400 Bad Request", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})}}
			got := checkLegacyTokenExchange(context.Background(), o)
			if got.Outcome != tc.want || got.Required {
				t.Fatalf("got %+v, want outcome %v and not required", got, tc.want)
			}
			if asked.URL.Host != "login.example.com" || form.Get("client_secret") != "" || form.Get("subject_token") != "not-a-token" {
				t.Fatalf("unexpected request to %s with %v", asked.URL, form)
			}
		})
	}
	if got := checkLegacyTokenExchange(context.Background(), Options{}); got.Outcome != Skipped {
		t.Fatalf("without a domain: %+v", got)
	}
}
