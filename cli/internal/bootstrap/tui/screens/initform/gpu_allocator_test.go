package initform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/config"
	"github.com/shalb/kube-dc/cli/internal/bootstrap/formspec"
	"github.com/shalb/kube-dc/cli/internal/engine/draft"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// fileAllocator is the GPU shared allocator a settings file installs, read
// as `bootstrap init --config` reads it, and whether the file names one.
func fileAllocator(t *testing.T, content, home string) (clusterinit.GPUSharedAllocator, bool) {
	t.Helper()
	homeDir := func() (string, error) { return home, nil }
	st, _, err := formspec.ReadSettings(content, homeDir)
	if err != nil {
		t.Fatalf("the file does not read back: %v\n%s", err, content)
	}
	o, err := st.DraftOptions()
	if err != nil {
		t.Fatal(err)
	}
	env, err := config.ParseEnv(strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	_, named := env.AsMap()["GPU_SHARED_ALLOCATOR"]
	return o.GPUSharedAllocator, named
}

// DT2.09: a form opened with the GPU platform off, whose platform is then
// turned on, keeps the allocator init was opened with (--gpu-shared-allocator,
// or init's default, auto, when the person chose none). 'S' saves a file
// that installs that allocator, and the engine, given the same sequence,
// exports a file with the same one.
func TestTurningGPUsOnAfterOpeningKeepsTheAllocator(t *testing.T) {
	for _, tc := range []struct {
		name   string
		chosen clusterinit.GPUSharedAllocator
		want   clusterinit.GPUSharedAllocator
	}{
		{"none chosen", "", clusterinit.GPUSharedAllocatorAuto},
		{"dra", clusterinit.GPUSharedAllocatorDRA, clusterinit.GPUSharedAllocatorDRA},
		{"device plugin", clusterinit.GPUSharedAllocatorLegacy, clusterinit.GPUSharedAllocatorLegacy},
		{"auto", clusterinit.GPUSharedAllocatorAuto, clusterinit.GPUSharedAllocatorAuto},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			// init opens the form over its flag defaults, with the flag the
			// person gave, and the GPU platform off.
			opened := func() *clusterinit.InitOptions {
				o := clusterinit.InitDefaults()
				clusterinit.DefaultFleetRepo(o, os.UserHomeDir)
				if tc.chosen != "" {
					o.GPUSharedAllocator = tc.chosen
				}
				return o
			}
			m := NewEmbeddedPanel(opened(), "", nil)
			m.ConfigureServices(PanelServices{})
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			m.draftPath = filepath.Join(t.TempDir(), "draft.env")
			typeInto(t, m, "Accelerators", "GPU platform", "enabled")
			m.Update(tea.KeyPressMsg{Code: 'S', Text: "S"})
			body, err := os.ReadFile(m.draftPath)
			if err != nil {
				t.Fatalf("'S' wrote no file (%s): %v", m.notice, err)
			}
			if got, named := fileAllocator(t, string(body), home); got != tc.want || !named {
				t.Fatalf("the saved file installs allocator %q (named=%v), want %q:\n%s", got, named, tc.want, body)
			}
			// What the form plans with is what the file installs.
			if o, err := m.st.draftOptions(); err != nil || o.GPUSharedAllocator != tc.want {
				t.Fatalf("the form plans with %q (%v), want %q", o.GPUSharedAllocator, err, tc.want)
			}

			// The same sequence through the engine.
			b, err := draft.Backend{Initial: func() *formspec.State { return formspec.InitialState(opened()) }}.Open(context.Background(), nil, protocol.ClientInfo{})
			if err != nil {
				t.Fatal(err)
			}
			session := b.(*draft.Session)
			if _, err := session.SpecSet(context.Background(), protocol.SpecSetParams{Revision: 1, Changes: []protocol.FieldChange{{ID: "accelerators.gpu-platform", Value: "enabled"}}}); err != nil {
				t.Fatal(err)
			}
			out, err := session.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
			if err != nil {
				t.Fatalf("the engine refuses the export: %v", err)
			}
			if got, named := fileAllocator(t, out.Content, home); got != tc.want || !named {
				t.Fatalf("the engine's file installs allocator %q (named=%v), want %q:\n%s", got, named, tc.want, out.Content)
			}
		})
	}
}
