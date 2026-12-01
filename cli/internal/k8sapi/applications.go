package k8sapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// AppsGroupVersion serves the Application API (Application, ApplicationBuild).
const AppsGroupVersion = "apps.kube-dc.com/v1alpha1"

// The Application API's resources, operated by `kube-dc app`.
var (
	Applications      = Resource{AppsGroupVersion, "applications", "Application"}
	ApplicationBuilds = Resource{AppsGroupVersion, "applicationbuilds", "ApplicationBuild"}
)

// PatchJSON applies a JSON patch (RFC 6902) to r/name: the CLI tests the
// object's uid and the field it changes in the same request, not the
// resourceVersion, which the controller's status writes keep moving.
func (c *Client) PatchJSON(ctx context.Context, r Resource, namespace, name string, ops []map[string]any) error {
	return c.do(ctx, http.MethodPatch, r.path(namespace)+"/"+url.PathEscape(name), ops, nil, "application/json-patch+json")
}

// CreateGenerated creates an object of r with metadata.generateName (the
// API server picks the name) and returns it.
func (c *Client) CreateGenerated(ctx context.Context, r Resource, namespace, generateName string, spec map[string]any) (*Object, error) {
	var out Object
	in := map[string]any{"apiVersion": r.GroupVersion, "kind": r.Kind,
		"metadata": map[string]any{"generateName": generateName, "namespace": namespace}, "spec": spec}
	return &out, c.do(ctx, http.MethodPost, r.path(namespace), in, &out, "")
}

// DeleteUID deletes r/name only while it is the object of that uid
// (DeleteOptions preconditions): a replaced object is not deleted unseen.
func (c *Client) DeleteUID(ctx context.Context, r Resource, namespace, name, uid string) error {
	opts := map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]any{"uid": uid}}
	return c.do(ctx, http.MethodDelete, r.path(namespace)+"/"+url.PathEscape(name), opts, nil, "")
}

// GetDeployment reads a Deployment (apps/v1) as an Object.
func (c *Client) GetDeployment(ctx context.Context, namespace, name string) (*Object, error) {
	var out Object
	return &out, c.do(ctx, http.MethodGet, "/apis/apps/v1/namespaces/"+url.PathEscape(namespace)+"/deployments/"+url.PathEscape(name), nil, &out, "")
}

// PodLog returns the last tailLines lines of a pod's log.
func (c *Client) PodLog(ctx context.Context, namespace, pod string, tailLines int) (string, error) {
	u := c.APIServerURL + "/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods/" + url.PathEscape(pod) + "/log?tailLines=" + strconv.Itoa(tailLines)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	if c.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("GET pod log: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &APIError{Status: resp.StatusCode, Raw: string(raw)}
	}
	return string(raw), nil
}
