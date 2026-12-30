package kubeconfig

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shalb/kube-dc/cli/internal/config"
)

// A change that another program (kubectl, an older kube-dc) makes between the
// read and the save of an update survives it.
func TestUpdateKeepsAChangeMadeMeanwhile(t *testing.T) {
	for _, existing := range []bool{true, false} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		t.Setenv("KUBECONFIG", filepath.Join(home, "config"))
		m, err := NewManager()
		if err != nil {
			t.Fatal(err)
		}
		if existing {
			if err := m.Save(&Config{APIVersion: "v1", Kind: "Config"}); err != nil {
				t.Fatal(err)
			}
		}
		times := 0
		afterRead = func() {
			if times++; times > 1 {
				return
			}
			cfg, err := m.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Contexts = append(cfg.Contexts, NamedContext{Name: "theirs"})
			if err := m.Save(cfg); err != nil {
				t.Fatal(err)
			}
		}
		err = m.AddKubeDCContext(AddContextParams{Server: "https://kube-api.example.test:6443", ClusterName: "c", UserName: "u", ContextName: "ours"})
		afterRead = func() {}
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := m.Load()
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Contexts) != 2 || times != 2 {
			t.Errorf("existing %v: contexts %+v after %d reads", existing, cfg.Contexts, times)
		}
		if left, _ := filepath.Glob(filepath.Join(home, "*.tmp")); len(left) != 0 {
			t.Errorf("left: %v", left)
		}
	}
}

func TestKeepCurrentContext(t *testing.T) {
	cfg := &Config{}
	p := AddContextParams{ClusterName: "c", UserName: "u", ContextName: "first", SetCurrent: true, KeepCurrent: true}
	applyContext(cfg, p)
	p.ContextName = "second"
	applyContext(cfg, p)
	if cfg.CurrentContext != "first" {
		t.Errorf("current context %q", cfg.CurrentContext)
	}
}

// Without the lock (another process holds it, here for longer than an update
// waits) an update still works, as before the lock existed.
func TestUpdateGoesOnWithoutTheLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("KUBECONFIG", filepath.Join(home, "config"))
	if err := os.Mkdir(filepath.Join(home, ".kube-dc"), 0700); err != nil {
		t.Fatal(err)
	}
	defer config.LockKubeconfig()()
	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m.AddKubeDCContext(AddContextParams{ClusterName: "c", UserName: "u", ContextName: "x"}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < 4*time.Second || took > 20*time.Second {
		t.Errorf("the update took %s", took)
	}
}
