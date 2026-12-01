package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/k8sapi"
)

type fakeAppAPI struct {
	apps, builds map[string]*k8sapi.Object
	// noAPI: the installation does not serve the Application API.
	noAPI bool
	// noGroup: the group version is not served at all (discovery 404).
	noGroup bool
	// discoveryErr: the discovery read fails (not a 404).
	discoveryErr error
	// listErr, when set, is what List answers.
	listErr error
	patches []any
	deleted []string
	created []map[string]any
	logs    map[string]string
}

func appObj(t *testing.T, js string) *k8sapi.Object {
	t.Helper()
	var o k8sapi.Object
	if err := json.Unmarshal([]byte(js), &o); err != nil {
		t.Fatal(err)
	}
	return &o
}

func appNotFound() error { return &k8sapi.APIError{Status: http.StatusNotFound, Message: "not found"} }

func (f *fakeAppAPI) store(r k8sapi.Resource) map[string]*k8sapi.Object {
	if r.Plural == "applicationbuilds" {
		return f.builds
	}
	return f.apps
}
func (f *fakeAppAPI) List(_ context.Context, r k8sapi.Resource, _ string) (*k8sapi.ObjectList, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out k8sapi.ObjectList
	for _, o := range f.store(r) {
		out.Items = append(out.Items, *o)
	}
	return &out, nil
}
func (f *fakeAppAPI) Get(_ context.Context, r k8sapi.Resource, _, name string) (*k8sapi.Object, error) {
	if o, ok := f.store(r)[name]; ok {
		return o, nil
	}
	return nil, appNotFound()
}
func (f *fakeAppAPI) Patch(_ context.Context, _ k8sapi.Resource, _, _ string, p map[string]any) error {
	f.patches = append(f.patches, p)
	return nil
}
func (f *fakeAppAPI) PatchJSON(_ context.Context, _ k8sapi.Resource, _, _ string, ops []map[string]any) error {
	f.patches = append(f.patches, ops)
	return nil
}
func (f *fakeAppAPI) CreateGenerated(_ context.Context, _ k8sapi.Resource, _, gen string, spec map[string]any) (*k8sapi.Object, error) {
	f.created = append(f.created, spec)
	return &k8sapi.Object{Metadata: k8sapi.ObjectMeta{Name: gen + "x1"}}, nil
}
func (f *fakeAppAPI) DeleteUID(_ context.Context, _ k8sapi.Resource, _, name, uid string) error {
	f.deleted = append(f.deleted, name+"@"+uid)
	return nil
}
func (f *fakeAppAPI) ServedResources(context.Context, string) ([]string, error) {
	if f.discoveryErr != nil {
		return nil, f.discoveryErr
	}
	if f.noGroup {
		return nil, appNotFound()
	}
	if f.noAPI {
		return nil, nil
	}
	return []string{"applications", "applicationbuilds"}, nil
}
func (f *fakeAppAPI) PodLog(_ context.Context, _, pod string, _ int) (string, error) {
	if l, ok := f.logs[pod]; ok {
		return l, nil
	}
	return "", appNotFound()
}

const webApp = `{"metadata":{"name":"web","uid":"u1","generation":2},"spec":{"source":{"github":{"repository":"o/web"}},"run":{"type":"Web","port":80}},
"status":{"phase":"Ready","url":"https://web.example.test","deployed":{"release":3,"commit":"0123456789abcdef0123456789abcdef01234567"},
"releases":[{"number":3},{"number":2},{"number":1}],"build":{"latest":{"name":"web-3","phase":"Succeeded"}},
"conditions":[{"type":"Ready","status":"True","reason":"Ready","observedGeneration":2}]}}`

func appWorld(t *testing.T) *fakeAppAPI {
	return &fakeAppAPI{apps: map[string]*k8sapi.Object{"web": appObj(t, webApp)}, builds: map[string]*k8sapi.Object{}, logs: map[string]string{}}
}

func TestAppRowsListApplications(t *testing.T) {
	f := appWorld(t)
	f.apps["web-pr-4"] = appObj(t, `{"metadata":{"name":"web-pr-4"},"spec":{"preview":{"of":{"name":"web"},"pullRequest":4}}}`)
	rows, err := appList(context.Background(), f, "acme-web")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "web" || rows[0].Release != 3 || rows[0].Commit != "0123456" || rows[0].Phase != "Ready" {
		t.Fatalf("rows %+v: a preview is not listed", rows)
	}
	var b bytes.Buffer
	_ = printAppRows(&b, rows)
	if !strings.Contains(b.String(), "web") || strings.Contains(b.String(), "KIND") {
		t.Fatal(b.String())
	}
}

func TestAppRollbackPinsTheReleaseBeforeTheRunningOne(t *testing.T) {
	f := appWorld(t)
	var b bytes.Buffer
	if err := appRollback(context.Background(), f, "ns", "web", 0, &b); err != nil {
		t.Fatal(err)
	}
	merge, ok := f.patches[0].(map[string]any)
	if !ok {
		t.Fatalf("no spec.release yet: a merge patch with the uid, got %#v", f.patches[0])
	}
	if js, _ := json.Marshal(merge); string(js) != `{"metadata":{"uid":"u1"},"spec":{"release":{"pin":{"release":2}}}}` {
		t.Fatal(string(js))
	}
	if err := appRollback(context.Background(), f, "ns", "web", 9, &b); err == nil || !strings.Contains(err.Error(), "release 9") {
		t.Fatalf("an unkept release: %v", err)
	}
	if err := appRollback(context.Background(), f, "ns", "web", 3, &b); err == nil || !strings.Contains(err.Error(), "already runs") {
		t.Fatalf("the running release: %v", err)
	}
	// With spec.release: a JSON patch of the pin only (the attempt stays).
	f.apps["web"].Spec["release"] = map[string]any{"attempt": float64(2)}
	f.patches = nil
	if err := appRollback(context.Background(), f, "ns", "web", 1, &b); err != nil {
		t.Fatal(err)
	}
	ops := f.patches[0].([]map[string]any)
	if ops[0]["path"] != "/metadata/uid" || ops[1]["path"] != "/spec/release/pin" {
		t.Fatalf("%v", ops)
	}
}

func TestAppResumeRetryPauseAndCancel(t *testing.T) {
	f := appWorld(t)
	var b bytes.Buffer
	if err := appResume(context.Background(), f, "ns", "web", &b); err == nil {
		t.Fatal("resume without a pin")
	}
	f.apps["web"].Spec["release"] = map[string]any{"pin": map[string]any{"release": float64(2)}}
	if err := appResume(context.Background(), f, "ns", "web", &b); err != nil {
		t.Fatal(err)
	}
	ops := f.patches[len(f.patches)-1].([]map[string]any)
	if ops[1]["op"] != "test" || ops[1]["value"] != int64(2) || ops[2]["op"] != "remove" {
		t.Fatalf("%v", ops)
	}
	if err := appReleaseRetry(context.Background(), f, "ns", "web", &b); err == nil || !strings.Contains(err.Error(), "no release command") {
		t.Fatalf("%v", err)
	}
	f.apps["web"].Spec["run"].(map[string]any)["releaseCommand"] = []any{"migrate"}
	f.apps["web"].Spec["release"] = map[string]any{"attempt": float64(4)}
	if err := appReleaseRetry(context.Background(), f, "ns", "web", &b); err != nil {
		t.Fatal(err)
	}
	ops = f.patches[len(f.patches)-1].([]map[string]any)
	if ops[1]["value"] != int64(4) || ops[2]["value"] != int64(5) {
		t.Fatalf("attempt read 4, written 5: %v", ops)
	}
	if err := appSuspend(context.Background(), f, "ns", "web", true, &b); err != nil {
		t.Fatal(err)
	}
	n := len(f.patches)
	if err := appSuspend(context.Background(), f, "ns", "web", false, &b); err != nil || len(f.patches) != n {
		t.Fatal("unpause of an app not paused writes nothing")
	}
	f.builds["web-3"] = appObj(t, `{"metadata":{"name":"web-3","uid":"b3"},"spec":{"applicationRef":{"name":"web"}},"status":{"phase":"Rejected"}}`)
	if err := appCancel(context.Background(), f, "ns", "web-3", &b); err == nil || !strings.Contains(err.Error(), "has ended") {
		t.Fatalf("%v", err)
	}
	f.builds["web-4"] = appObj(t, `{"metadata":{"name":"web-4","uid":"b4"},"spec":{"applicationRef":{"name":"web"}},"status":{"phase":"Running"}}`)
	if err := appCancel(context.Background(), f, "ns", "web-4", &b); err != nil {
		t.Fatal(err)
	}
}

func TestAppDelete(t *testing.T) {
	var b bytes.Buffer
	f := appWorld(t)
	if err := appDelete(context.Background(), f, "ns", "web", false, &b); err != nil || strings.Join(f.deleted, ",") != "web@u1" {
		t.Fatalf("deleted %v, pinned to the uid read: %v", f.deleted, err)
	}
	// Deleted, the volume kept unless asked.
	f = appWorld(t)
	f.apps["web"].Spec["run"].(map[string]any)["volume"] = map[string]any{"size": "1Gi", "path": "/data"}
	f.apps["web"].Spec["deletionPolicy"] = map[string]any{"volume": "Delete"}
	b.Reset()
	if err := appDelete(context.Background(), f, "ns", "web", false, &b); err != nil {
		t.Fatal(err)
	}
	ops := f.patches[0].([]map[string]any)
	if ops[2]["value"] != "Retain" || len(f.deleted) != 1 || !strings.Contains(b.String(), "is kept") {
		t.Fatalf("%v %v %s", ops, f.deleted, b.String())
	}
	// Keeping the volume also drops the legacy finalizer (an older controller
	// reads it as "delete the claim").
	f = appWorld(t)
	f.apps["web"].Spec["run"].(map[string]any)["volume"] = map[string]any{"size": "1Gi", "path": "/data"}
	f.apps["web"].Metadata.Finalizers = []string{"other", "apps.kube-dc.com/volume"}
	if err := appDelete(context.Background(), f, "ns", "web", false, &b); err != nil {
		t.Fatal(err)
	}
	ops = f.patches[0].([]map[string]any)
	if last := ops[len(ops)-1]; last["op"] != "remove" || last["path"] != "/metadata/finalizers/1" {
		t.Fatalf("the legacy finalizer was not removed: %v", ops)
	}
	// Refused for a claim that is not its own: not managed.
	f = appWorld(t)
	f.apps["web"].Spec["run"].(map[string]any)["volume"] = map[string]any{"size": "1Gi", "path": "/data"}
	f.apps["web"].Metadata.Finalizers = []string{"apps.kube-dc.com/data-volume"}
	f.apps["web"].Status = map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "False", "reason": "NameInUse", "message": "a PersistentVolumeClaim named web-data exists and does not belong to this application"}}}
	b.Reset()
	if err := appDelete(context.Background(), f, "ns", "web", true, &b); err != nil || !strings.Contains(b.String(), "not this app's claim") || strings.Contains(b.String(), "kubectl delete pvc") {
		t.Fatalf("NameInUse: %v %s", err, b.String())
	}
	// --delete-volume: "goes with it" only for an app that carries the volume
	// finalizer (the controller deletes the claim only then).
	for _, c := range []struct {
		finalizers []string
		want       string
	}{{[]string{"apps.kube-dc.com/volume"}, "goes with it"}, {[]string{"apps.kube-dc.com/data-volume"}, "goes with it"}, {nil, "kubectl delete pvc web-data"}} {
		f = appWorld(t)
		f.apps["web"].Spec["run"].(map[string]any)["volume"] = map[string]any{"size": "1Gi", "path": "/data"}
		f.apps["web"].Metadata.Finalizers = c.finalizers
		b.Reset()
		if err := appDelete(context.Background(), f, "ns", "web", true, &b); err != nil || !strings.Contains(b.String(), c.want) {
			t.Fatalf("%v: %v %s", c.finalizers, err, b.String())
		}
	}
}

func TestAppRebuildWaitAndLogs(t *testing.T) {
	f := appWorld(t)
	var b bytes.Buffer
	if err := appRebuild(context.Background(), f, "ns", "web", "main", &b); err == nil {
		t.Fatal("a branch name is not a commit")
	}
	if err := appRebuild(context.Background(), f, "ns", "web", "", &b); err != nil {
		t.Fatal(err)
	}
	if js, _ := json.Marshal(f.created[0]); string(js) != `{"applicationRef":{"name":"web","uid":"u1"},"reason":"Manual"}` {
		t.Fatal(string(js))
	}
	f.apps["img"] = appObj(t, `{"metadata":{"name":"img"},"spec":{"source":{"image":{"reference":"n:1"}}}}`)
	if err := appRebuild(context.Background(), f, "ns", "img", "", &b); err == nil {
		t.Fatal("an image app has nothing to build")
	}
	if err := appWait(context.Background(), f, "ns", "web", time.Second, time.Millisecond, &b); err != nil {
		t.Fatal(err)
	}
	f.apps["web"].Status["conditions"] = []any{map[string]any{"type": "Ready", "status": "False", "reason": "BuildFailed", "observedGeneration": float64(2)}}
	if err := appWait(context.Background(), f, "ns", "web", time.Second, time.Millisecond, &b); err == nil || !strings.Contains(err.Error(), "BuildFailed") {
		t.Fatalf("%v", err)
	}
	f.apps["web"].Status["conditions"] = []any{map[string]any{"type": "Ready", "status": "True", "reason": "Ready", "observedGeneration": float64(1)}}
	if err := appWait(context.Background(), f, "ns", "web", 20*time.Millisecond, time.Millisecond, &b); err == nil {
		t.Fatal("Ready of an older generation is not ready")
	}
	f.builds["web-3"] = appObj(t, `{"metadata":{"name":"web-3"},"spec":{"applicationRef":{"name":"web"}},"status":{"phase":"Failed","pod":{"name":"build-web-3"},"failure":{"logTail":"npm ERR!"}}}`)
	b.Reset()
	if err := appBuildLog(context.Background(), f, "ns", "web", "", 50, &b); err != nil || !strings.Contains(b.String(), "npm ERR!") {
		t.Fatalf("%v %s", err, b.String())
	}
	f.logs["build-web-3"] = "live log"
	b.Reset()
	_ = appBuildLog(context.Background(), f, "ns", "web", "web-3", 50, &b)
	if b.String() != "live log" {
		t.Fatal(b.String())
	}
	if err := appBuildLog(context.Background(), f, "ns", "other", "web-3", 50, &b); err == nil {
		t.Fatal("another app's build")
	}
}

func TestAppOperateCommandsAreOnTheAppGroup(t *testing.T) {
	names := map[string]bool{}
	for _, c := range appCmd().Commands() {
		n := strings.Fields(c.Use)[0]
		if names[n] {
			t.Fatalf("two %s commands on the app group", n)
		}
		names[n] = true
	}
	for _, gone := range []string{"migrate", "revert"} {
		if names[gone] {
			t.Fatalf("%s is still on the app group", gone)
		}
	}
	for _, want := range []string{"list", "status", "wait", "builds", "logs", "rebuild", "cancel", "rollback", "resume", "release", "pause", "unpause", "open", "delete"} {
		if !names[want] {
			t.Fatalf("no %s", want)
		}
	}
}

// Without the Application API, list and named commands say so; a missing
// Application is named as missing; no Applications list as [].
func TestAppCommandsWithoutTheApplicationAPI(t *testing.T) {
	f := appWorld(t)
	if err := appDelete(context.Background(), f, "ns", "gone", false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no Application gone in this project") {
		t.Fatalf("a missing Application: %v", err)
	}
	f.noAPI = true
	f.listErr = appNotFound()
	if _, err := appList(context.Background(), f, "ns"); !errors.Is(err, errNoApplicationAPI) {
		t.Fatalf("list without the API: %v", err)
	}
	if err := appDelete(context.Background(), f, "ns", "gone", false, &bytes.Buffer{}); !errors.Is(err, errNoApplicationAPI) {
		t.Fatalf("delete without the API: %v", err)
	}
	if !strings.Contains(errNoApplicationAPI.Error(), "GitHub Actions workflow") {
		t.Fatal(errNoApplicationAPI)
	}
	b, err := json.Marshal(appRows(nil))
	if err != nil || string(b) != "[]" {
		t.Fatalf("no rows: %s %v", b, err)
	}
	// The group version itself not served (its discovery read is a 404).
	f.noAPI, f.noGroup = false, true
	f.listErr = appNotFound()
	if _, err := appList(context.Background(), f, "ns"); !errors.Is(err, errNoApplicationAPI) {
		t.Fatalf("list without the group: %v", err)
	}
	if err := appDelete(context.Background(), f, "ns", "gone", false, &bytes.Buffer{}); !errors.Is(err, errNoApplicationAPI) {
		t.Fatalf("delete without the group: %v", err)
	}
	// A discovery read that fails: a named command does not claim the app
	// is missing.
	f.noGroup = false
	f.discoveryErr = &k8sapi.APIError{Status: http.StatusServiceUnavailable, Message: "unavailable"}
	if err := appDelete(context.Background(), f, "ns", "gone", false, &bytes.Buffer{}); err == nil || strings.Contains(err.Error(), "no Application gone") || strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("delete with discovery failing: %v", err)
	}
	f.discoveryErr = nil
	// A role that may not list Applications gets the refusal, not [].
	f.noGroup = false
	f.listErr = &k8sapi.APIError{Status: http.StatusForbidden, Message: "forbidden"}
	if rows, err := appList(context.Background(), f, "ns"); err == nil {
		t.Fatalf("a forbidden list answered %v", rows)
	}
}
