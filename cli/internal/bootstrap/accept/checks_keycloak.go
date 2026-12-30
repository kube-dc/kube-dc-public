package accept

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// checkLegacyTokenExchange reports a Keycloak that runs its legacy token
// exchange (feature token-exchange:v1, which `preview` turns on). With it a
// public client such as kube-dc gives a refresh token to anyone who holds one
// of its access tokens (shalb/kube-dc#1096).
//
// It asks a public client every realm has to exchange a string that is not a
// token, so it needs no account and changes nothing: legacy exchange rejects
// the token, the standard one refuses the client before it looks at the token.
//
// It is not required: a CloudSigma installation signs people in through the
// legacy exchange, and there the finding is known.
func checkLegacyTokenExchange(ctx context.Context, o Options) Check {
	const name = "keycloak/token-exchange"
	skip := func(detail string) Check { return Check{Name: name, Outcome: Skipped, Detail: detail} }
	if strings.TrimSpace(o.Domain) == "" {
		return skip("no domain known; pass --domain to check the sign-in service")
	}
	client := o.httpClient
	if client == nil {
		client, _ = frontDoorClient(ctx, o)
	}
	form := url.Values{
		"client_id":          {"admin-cli"},
		"grant_type":         {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":      {"not-a-token"},
		"subject_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
	}
	endpoint := "https://login." + o.Domain + "/realms/master/protocol/openid-connect/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return skip(err.Error())
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return skip(err.Error())
	}
	defer resp.Body.Close()
	var answer struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&answer); err != nil {
		return skip(fmt.Sprintf("%s answered %s without a readable reason", endpoint, resp.Status))
	}
	switch {
	case strings.HasPrefix(answer.Description, "Standard token exchange is not enabled"),
		answer.Error == "unsupported_grant_type":
		return Check{Name: name, Outcome: Pass, Detail: "legacy token exchange is off"}
	case answer.Description == "Invalid token":
		return Check{Name: name, Outcome: Fail,
			Detail: "legacy token exchange is on: whoever holds an access token can get a refresh token with it",
			Fix: "remove `preview` and `token-exchange` from KEYCLOAK_FEATURES (default: organization,cimd); Keycloak restarts once. " +
				"Keep them on a CloudSigma installation, whose marketplace sign-in needs them"}
	}
	return skip(fmt.Sprintf("%s answered %s: %q", endpoint, resp.Status, answer.Error))
}
