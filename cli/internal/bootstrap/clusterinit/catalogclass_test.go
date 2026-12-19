package clusterinit

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

type switchFixture struct {
	sync.Mutex
	classes  []map[string]any
	requests []string
	failure  int
}

func switchObject(kind, name string) map[string]any {
	return map[string]any{"apiVersion": "v1", "kind": kind, "metadata": map[string]any{"name": name, "uid": "uid-" + name, "resourceVersion": "41"}}
}
func switchSC(p preparedVMStorage, active bool) map[string]any {
	sc := switchObject("StorageClass", p.class)
	sc["provisioner"], sc["volumeBindingMode"], sc["reclaimPolicy"] = p.driver, "Immediate", "Delete"
	meta := sc["metadata"].(map[string]any)
	meta["labels"] = map[string]string{"storage.kube-dc.com/tier": "primary"}
	ann := map[string]string{preparedSnapshot: p.snapshot, "storage.kube-dc.com/capabilities": "snapshot, rwx-block"}
	if active {
		ann[preparedOptIn] = "true"
	}
	meta["annotations"] = ann
	return sc
}
func (f *switchFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	w.Header().Set("Content-Type", "application/json")
	send := func(obj any) { _ = json.NewEncoder(w).Encode(obj) }
	path := r.URL.Path
	name := path[strings.LastIndex(path, "/")+1:]
	switch {
	case path == "/api/v1/namespaces/kube-system":
		send(switchObject("Namespace", name))
	case path == "/apis/storage.k8s.io/v1/storageclasses":
		send(map[string]any{"apiVersion": "storage.k8s.io/v1", "kind": "StorageClassList", "metadata": map[string]string{}, "items": f.classes})
	case strings.Contains(path, "/volumesnapshotclasses/"):
		v := switchObject("VolumeSnapshotClass", name)
		v["driver"], v["deletionPolicy"] = "site.csi.test", "Retain"
		send(v)
	case strings.Contains(path, "/storageprofiles/"):
		v := switchObject("StorageProfile", name)
		v["status"] = map[string]any{"claimPropertySets": []any{map[string]any{"volumeMode": "Block", "accessModes": []string{"ReadWriteMany"}}}}
		send(v)
	case r.Method == "PATCH" && strings.HasPrefix(path, "/apis/storage.k8s.io/v1/storageclasses/"):
		var body struct {
			Metadata struct {
				UID, ResourceVersion string
				Annotations          map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		for _, sc := range f.classes {
			meta := sc["metadata"].(map[string]any)
			if meta["name"] != name {
				continue
			}
			val, exists := body.Metadata.Annotations[preparedOptIn]
			if !exists || len(body.Metadata.Annotations) != 1 || meta["uid"] != body.Metadata.UID || meta["resourceVersion"] != body.Metadata.ResourceVersion {
				http.Error(w, "missing identity fence", 400)
				return
			}
			preview := r.URL.Query().Get("dryRun") == "All"
			f.requests = append(f.requests, fmt.Sprintf("%t %s %v", preview, name, val))
			if !preview && name == "new" && f.failure != 0 {
				w.WriteHeader(f.failure)
				reason := "Conflict"
				if f.failure == 504 {
					reason = "Timeout"
				}
				send(map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "reason": reason, "code": f.failure})
				return
			}
			ann := meta["annotations"].(map[string]string)
			saved, was := ann[preparedOptIn]
			if val == nil {
				delete(ann, preparedOptIn)
			} else {
				ann[preparedOptIn] = val.(string)
			}
			if !preview {
				meta["resourceVersion"] = "42"
			}
			send(sc)
			if preview {
				if was {
					ann[preparedOptIn] = saved
				} else {
					delete(ann, preparedOptIn)
				}
			}
			return
		}
		http.Error(w, "class missing", 404)
	default:
		http.Error(w, "unexpected API call", 404)
	}
}

func TestSwitchClassWithVerifiedServer(t *testing.T) {
	old := preparedVMStorage{class: "old", snapshot: "old-retain", driver: "site.csi.test", external: true}
	next := preparedVMStorage{class: "new", snapshot: "new-retain", driver: "site.csi.test", external: true}
	preview := []string{"true old <nil>", "true new true"}
	both := []string{"true old <nil>", "true new true", "false old <nil>", "false new true"}
	for _, tc := range []struct {
		name    string
		failure int
		want    []string
		wantErr string
	}{
		{"preview", 0, preview, ""},
		{"apply", 0, both, ""},
		{"conflict", 409, append(slices.Clone(both), "false old true"), "source restored"},
		{"ambiguous", 504, both, "inspect both"},
		{"missing opt-in", 0, nil, "differs from the saved source"},
		{"resume preview", 0, []string{"true new true"}, ""},
		{"resume apply", 0, []string{"true new true", "false new true"}, ""},
		{"resume replaced", 0, nil, "original external class UIDs"},
		{"resume active", 0, nil, "no prepared opt-in"},
		{"wrong cluster", 0, nil, "cluster identity"},
		{"duplicate", 0, nil, "multiple classes"},
		{"bad target", 0, nil, "Immediate"},
		{"implicit source", 0, []string{"true new true", "false new true"}, ""},
		{"implicit rollback", 0, []string{"true old <nil>", "false old <nil>"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from, to := old, next
			if tc.name == "implicit source" {
				from.external = false
			}
			if tc.name == "implicit rollback" {
				to.external = false
			}
			f := &switchFixture{classes: []map[string]any{switchSC(from, from.external), switchSC(to, tc.name == "duplicate")}, failure: tc.failure}
			if tc.name == "bad target" {
				f.classes[1]["volumeBindingMode"] = "WaitForFirstConsumer"
			}
			srv := httptest.NewTLSServer(http.HandlerFunc(f.serve))
			defer srv.Close()
			ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
			c, err := dynamic.NewForConfig(&rest.Config{Host: srv.URL, TLSClientConfig: rest.TLSClientConfig{CAData: ca}, QPS: 100, Burst: 100})
			if err != nil {
				t.Fatal(err)
			}
			uid := "uid-kube-system"
			if tc.name == "wrong cluster" {
				uid = "other"
			}
			var resume string
			if strings.HasPrefix(tc.name, "resume ") {
				resume = "uid-old,uid-new"
			}
			if tc.name == "missing opt-in" || (resume != "" && tc.name != "resume active") {
				f.classes[0] = switchSC(from, false)
			}
			if tc.name == "resume replaced" {
				f.classes[1]["metadata"].(map[string]any)["uid"] = "uid-replaced"
			}
			apply := tc.name != "preview" && tc.name != "resume preview"
			err = switchPrepared(context.Background(), c, uid, from, to, resume, apply, io.Discard)
			if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("unexpected result: %v", err)
			}
			f.Lock()
			defer f.Unlock()
			if !slices.Equal(f.requests, tc.want) {
				t.Fatalf("writes %v want %v", f.requests, tc.want)
			}
		})
	}
}
