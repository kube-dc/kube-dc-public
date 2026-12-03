package main

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/ports"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func TestBootstrapInitPreflightRejectsMissingIngressBeforeWritingPlan(t *testing.T) {
	planPath := filepath.Join(t.TempDir(), "plan.json")
	args := append(filterArgs(validEast1Args(), "--set=KUBE_OVN_GW_NODES="), "--plan-file", planPath)
	out, err := runInitCmd(t, args)
	if err == nil || !strings.Contains(err.Error(), "ingress node set is empty") {
		t.Fatalf("expected the missing ingress error, got %v\n%s", err, out)
	}
	if _, err := os.Stat(planPath); !os.IsNotExist(err) {
		t.Fatalf("blocked dry run wrote its plan: %v", err)
	}
}

func TestBootstrapInitPreflightChecksLiveNodesWithoutWriting(t *testing.T) {
	for _, tc := range []struct {
		name, kernel, node, wantError string
	}{
		{name: "Ubuntu GA kernel", kernel: "6.8.0-60-generic", node: "host6-a", wantError: "Ceph storage needs Linux 7.0"},
		{name: "missing node", kernel: "7.0.0-44-generic", node: "other", wantError: "ingress nodes not found"},
		{name: "both invalid", kernel: "6.8.0-60-generic", node: "other", wantError: "Ceph storage needs Linux 7.0"},
		{name: "ready", kernel: "7.0.0-44-generic", node: "host6-a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("KUBE_DC_MOCK", "")
			host := bootstrapInitNodeFixture(t, tc.node, tc.kernel)
			args := append(filterArgs(filterArgs(validEast1Args(), "--object-storage-mode"), "--set=KUBE_OVN_MASTER_NODES="),
				"--set=KUBE_OVN_MASTER_NODES="+host,
				"--object-storage-mode=rook-ceph-local",
				"--rook-osd-node=host6-a",
				"--rook-osd-size-gb=500",
				"--managed-services=off",
			)
			out, err := runInitCmd(t, args)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("want %q, got %v\n%s", tc.wantError, err, out)
				}
				if tc.name == "both invalid" && !strings.Contains(err.Error(), "ingress nodes not found") {
					t.Fatalf("expected both blockers: %v", err)
				}
				return
			}
			if err != nil || !strings.Contains(out, "Ceph kernel gate: PASS") || !strings.Contains(out, "Ingress node selection: PASS") {
				t.Fatalf("expected both preflights to pass, got %v\n%s", err, out)
			}
			if !strings.Contains(out, "report 11.5 vCPU and 25 GiB allocatable memory") ||
				!strings.Contains(out, "1 of these node(s) have yet to report Ready") ||
				!strings.Contains(out, "WARNING: Allocatable capacity is below the Ceph and monitoring lab planning budget of 12 vCPU and 27 GiB") {
				t.Fatalf("expected a capacity warning based on node allocatable, got %s", out)
			}
		})
	}
}

func TestBootstrapInitPreflightBlocksApplyBeforeFleetWrites(t *testing.T) {
	t.Setenv("KUBE_DC_MOCK", "")
	host := bootstrapInitNodeFixture(t, "host6-a", "6.8.0-60-generic")
	repo := t.TempDir()
	args := filterArgs(filterArgs(filterArgs(validEast1Args(), "--dry-run"),
		"--object-storage-mode"), "--set=KUBE_OVN_MASTER_NODES=")
	args = append(args, "--yes",
		"--set=KUBE_OVN_MASTER_NODES="+host,
		"--object-storage-mode=rook-ceph-local",
		"--rook-osd-node=host6-a",
		"--rook-osd-size-gb=500",
	)
	out, err := runInitCmdWithRepo(t, repo, args)
	if err == nil || !strings.Contains(err.Error(), "Ceph storage needs Linux 7.0") {
		t.Fatalf("expected early Ceph refusal, got %v\n%s", err, out)
	}
	files, err := os.ReadDir(repo)
	if err != nil || len(files) != 0 {
		t.Fatalf("blocked apply changed the Fleet checkout: %v, %v", files, err)
	}
}

type fixedNodeAllocation ports.NodeAllocatable

func (a fixedNodeAllocation) NodeAllocatable(context.Context) (ports.NodeAllocatable, error) {
	return ports.NodeAllocatable(a), nil
}

func TestReportInstallCapacityUsesSelectedProfile(t *testing.T) {
	const gib = 1 << 30
	for _, tc := range []struct {
		name, services string
		storage        clusterinit.RookMode
		nodes          fixedNodeAllocation
		want           string
		warn           bool
	}{
		{"services memory below budget", "on", clusterinit.RookCephLocal,
			fixedNodeAllocation{NodeCount: 1, MilliCPU: 15000, MemoryBytes: 47 * gib},
			"managed services, Ceph and monitoring planning budget of 15 vCPU and 48 GiB", true},
		{"services CPU below budget", "on", clusterinit.RookCephLocal,
			fixedNodeAllocation{NodeCount: 2, MilliCPU: 14999, MemoryBytes: 48 * gib},
			"managed services, Ceph and monitoring planning budget of 15 vCPU and 48 GiB", true},
		{"budget met", "on", clusterinit.RookCephLocal,
			fixedNodeAllocation{NodeCount: 2, MilliCPU: 15000, MemoryBytes: 48 * gib},
			"report 15 vCPU and 48 GiB allocatable memory", false},
		{"degraded monitoring", "off", clusterinit.RookDisabled,
			fixedNodeAllocation{NodeCount: 1, MilliCPU: 4000, MemoryBytes: 16 * gib},
			"storage-disabled profile suspends Mimir and Loki", false},
		{"unknown", "on", clusterinit.RookCephLocal,
			fixedNodeAllocation{NodeCount: 1, NodesWithoutAllocatable: 1}, "Installation capacity unverified", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			reportInstallCapacity(t.Context(), &out, tc.nodes, tc.services, tc.storage)
			if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), "WARNING") != tc.warn {
				t.Fatalf("output %q does not match expected warning=%v and message %q", out.String(), tc.warn, tc.want)
			}
		})
	}
}

type fakeInitKubeconfigSSH struct {
	ports.SSHClient
	config []byte
}

func (s fakeInitKubeconfigSSH) Fetch(context.Context, ports.SSHHost, string) ([]byte, error) {
	return s.config, nil
}

func TestBootstrapInitPreflightValidatesSSHKubeconfig(t *testing.T) {
	cfg := clientcmdapi.NewConfig()
	cluster := &clientcmdapi.Cluster{Server: "https://127.0.0.1:6443", CertificateAuthorityData: []byte("inline CA")}
	auth := &clientcmdapi.AuthInfo{ClientCertificateData: []byte("inline certificate"), ClientKeyData: []byte("inline key")}
	cfg.Clusters["default"], cfg.AuthInfos["default"] = cluster, auth
	cfg.Contexts["default"] = &clientcmdapi.Context{Cluster: "default", AuthInfo: "default"}
	cfg.CurrentContext = "default"
	o := &clusterinit.InitOptions{Name: "east1", Domain: "example.test", SSHHost: "root@rke2.example.test"}
	fetch := func() (*clientcmdapi.Config, error) {
		data, err := clientcmd.Write(*cfg)
		if err != nil {
			t.Fatal(err)
		}
		return fetchInitKubeconfigFromSSH(t.Context(), io.Discard, o, fakeInitKubeconfigSSH{config: data})
	}
	got, err := fetch()
	if err != nil {
		t.Fatal(err)
	}
	if got.Clusters["east1"].Server != "https://kube-api.example.test:6443" {
		t.Fatal("fetched kubeconfig did not use the target API endpoint")
	}

	auth.Exec = &clientcmdapi.ExecConfig{Command: "remote-selected-auth-helper"}
	if got, err := fetch(); got != nil || err == nil || !strings.Contains(err.Error(), "inline credentials") {
		t.Fatalf("SSH fetch accepted a local credential helper: %v", err)
	}
	auth.Exec = nil
	cluster.CertificateAuthority = "remote-selected-local-file.pem"
	if got, err := fetch(); got != nil || err == nil || !strings.Contains(err.Error(), "inline CA data") {
		t.Fatalf("SSH fetch accepted a local CA file: %v", err)
	}
}

func bootstrapInitNodeFixture(t *testing.T, name, kernel string) string {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/nodes" {
			t.Errorf("unexpected API request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(corev1.NodeList{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NodeList"},
			Items: []corev1.Node{{
				ObjectMeta: metav1.ObjectMeta{Name: name},
				Status: corev1.NodeStatus{
					NodeInfo: corev1.NodeSystemInfo{KernelVersion: kernel},
					Conditions: []corev1.NodeCondition{{
						Type: corev1.NodeReady, Status: corev1.ConditionFalse,
						Reason: "KubeletNotReady", Message: "container runtime network not ready: NetworkPluginNotReady",
					}},
					Allocatable: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("11500m"),
						corev1.ResourceMemory: resource.MustParse("25Gi"),
					},
				},
			}},
		}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	endpoint, err := url.Parse(server.URL)
	if err != nil || net.ParseIP(endpoint.Hostname()) == nil {
		t.Fatalf("invalid fixture endpoint %q: %v", server.URL, err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	config := clientcmdapi.NewConfig()
	config.Clusters["east1"] = &clientcmdapi.Cluster{Server: server.URL, CertificateAuthorityData: ca}
	config.Contexts["east1"] = &clientcmdapi.Context{Cluster: "east1"}
	config.CurrentContext = "east1"
	path := filepath.Join(t.TempDir(), "kubeconfig")
	if err := clientcmd.WriteToFile(*config, path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	return endpoint.Hostname()
}
