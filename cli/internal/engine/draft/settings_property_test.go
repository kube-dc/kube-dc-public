package draft

import (
	"context"
	"errors"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// Whatever a person changes after an import, the export reads back as the
// draft (WriteSettings checks it and refuses otherwise; this test reads it
// back again on its own), and a preserved key's line is written back as it
// was read unless the export had to become a saved spec and names it.
func TestExportAfterRandomEditsReadsBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("credential file paths are absolute Unix paths in the form's rule")
	}
	keys := inventoryKeys(t)
	texts := []string{"", "eth1", "192.0.2.5", "192.0.2.0/24", "node-1", "node-2", "10", "1500", "value", "node-1,node-2"}
	refused := map[string]int{}
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 7))
		file := inventoryFile(t, keys, seed%2 == 0)
		s := newSettingsSession(t, nil)
		res := importOK(t, s, file)
		if seed%3 == 0 {
			trustAll(t, s, res.UnconfirmedHostKeys)
		}
		lines := map[string]string{}
		for _, l := range strings.Split(file, "\n") {
			if k, _, ok := strings.Cut(l, "="); ok {
				lines[strings.TrimSpace(k)] = l
			}
		}
		st, _ := s.Draft()
		fs := fields(st)
		for range 1 + r.IntN(6) {
			f := fs[r.IntN(len(fs))]
			var v string
			switch {
			case len(f.Options) > 0:
				v = f.Options[r.IntN(len(f.Options))].Value
			case f.Kind == 2: // toggle
				v = []string{"true", "false"}[r.IntN(2)]
			default:
				v = texts[r.IntN(len(texts))]
			}
			cur, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
			_, _ = s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: cur.Revision, Changes: []protocol.FieldChange{{ID: f.ID, Value: v}}})
		}
		out, err := s.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
		var pe *protocol.Error
		if errors.As(err, &pe) && pe.Code == protocol.CodeBlocked {
			refused[pe.Data.Reason]++
			if pe.Data.Reason == "does-not-read-back" {
				gap := false
				for _, k := range knownExportGaps {
					gap = gap || strings.Contains(pe.Message, ": "+k+" would")
				}
				if !gap {
					t.Errorf("seed %d: %s", seed, pe.Message)
				}
			}
			continue
		}
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		back := newSettingsSession(t, nil)
		again := importOK(t, back, out.Content)
		trustAll(t, back, again.UnconfirmedHostKeys)
		a, _ := s.Draft()
		b, _ := back.Draft()
		am, _ := a.ConfigMap()
		bm, _ := b.ConfigMap()
		// A credential file path that names no file is written as typed and
		// asked for again when read.
		for _, k := range b.DroppedCredentialRefs {
			bm[k] = am[k]
		}
		if !mapsEqual(am, bm) {
			var diff []string
			for k := range am {
				if bm[k] != am[k] {
					diff = append(diff, k+"="+am[k]+" vs "+bm[k])
				}
			}
			for k := range bm {
				if _, ok := am[k]; !ok {
					diff = append(diff, k+" only after reading back: "+bm[k])
				}
			}
			t.Errorf("seed %d: the export does not read back as the draft: %v", seed, diff)
		}
		dropped := map[string]bool{}
		for _, k := range out.DroppedKeys {
			dropped[k] = true
		}
		for _, k := range res.PreservedKeys {
			if dropped[k] {
				continue
			}
			if !strings.Contains(out.Content, lines[k]+"\n") {
				t.Errorf("seed %d: preserved %s was not written back as read", seed, k)
			}
		}
	}
	t.Logf("exports refused: %v", refused)
}

// knownExportGaps are the settings the form holds in a way no settings file
// reads back as: a GPU or HAMi version field cleared with the platform on
// compiles an empty version, while a file without the key reads as the
// default (the ledger records it). Export refuses such a draft and names the
// key. The GPU shared allocator was one until DT2.09: see
// TestGPUAllocatorSurvivesTurningThePlatformOn.
var knownExportGaps = []string{"GPU_OPERATOR_VERSION", "NVIDIA_DRIVER_VERSION", "NVIDIA_TOOLKIT_VERSION", "HAMI_VERSION", "HAMI_KUBE_SCHEDULER_VERSION"}

// Every option of every choice field, every toggle both ways and every text
// field cleared, one at a time after an import of the whole inventory, as a
// clone source and as a saved spec: the export reads back as the draft, and
// every key the import listed as preserved is written back as read, unless
// the export names it in droppedKeys.
func TestEveryFieldChangeKeepsPreservedKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("credential file paths are absolute Unix paths in the form's rule")
	}
	keys := inventoryKeys(t)
	refused := map[string]int{}
	type baseline struct {
		saved     bool
		overrides map[string]string
	}
	bases := []baseline{{false, nil}, {true, nil}}
	for _, o := range realistic {
		bases = append(bases, baseline{false, o}, baseline{true, o})
	}
	for _, base := range bases {
		saved := base.saved
		file := inventoryFile(t, keys, saved, base.overrides)
		lines := map[string]string{}
		for _, l := range strings.Split(file, "\n") {
			if k, _, ok := strings.Cut(l, "="); ok {
				lines[strings.TrimSpace(k)] = l
			}
		}
		probe := newSettingsSession(t, nil)
		importOK(t, probe, file)
		st, _ := probe.Draft()
		type change struct{ id, value string }
		var changes []change
		for _, f := range fields(st) {
			switch {
			case len(f.Options) > 0:
				for _, o := range f.Options {
					changes = append(changes, change{f.ID, o.Value})
				}
			case f.Kind == 2:
				changes = append(changes, change{f.ID, "true"}, change{f.ID, "false"})
			default:
				changes = append(changes, change{f.ID, ""})
			}
		}
		for _, ch := range changes {
			s := newSettingsSession(t, nil)
			res := importOK(t, s, file)
			trustAll(t, s, res.UnconfirmedHostKeys)
			cur, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
			if _, err := s.SpecSet(context.Background(), protocol.SpecSetParams{Revision: cur.Revision, Changes: []protocol.FieldChange{{ID: ch.id, Value: ch.value}}}); err != nil {
				continue // refused by the form, e.g. a migration outside install
			}
			out, err := s.SpecExport(context.Background(), protocol.SpecExportParams{Format: protocol.FormatEnv})
			var pe *protocol.Error
			if errors.As(err, &pe) && pe.Code == protocol.CodeBlocked {
				refused[pe.Data.Reason]++
				if pe.Data.Reason == "does-not-read-back" {
					gap := false
					for _, k := range knownExportGaps {
						gap = gap || strings.Contains(pe.Message, ": "+k+" would")
					}
					if !gap {
						t.Errorf("saved=%v %s=%q: %s", saved, ch.id, ch.value, pe.Message)
					}
				}
				continue
			}
			if err != nil {
				t.Fatalf("saved=%v %s=%q: %v", saved, ch.id, ch.value, err)
			}
			for _, k := range res.PreservedKeys {
				if !slices.Contains(out.DroppedKeys, k) && !strings.Contains(out.Content, lines[k]+"\n") {
					t.Errorf("saved=%v %s=%q: preserved %s was not written back as read", saved, ch.id, ch.value, k)
				}
			}
			// Read back, the file is a draft just as valid, with the same
			// input hash: what ConfigMap cannot see is checked too.
			draftState, _ := s.SpecGet(context.Background(), protocol.SpecGetParams{})
			back := newSettingsSession(t, nil)
			again := importOK(t, back, out.Content)
			trustAll(t, back, again.UnconfirmedHostKeys)
			backState, _ := back.SpecGet(context.Background(), protocol.SpecGetParams{})
			if backState.Valid != draftState.Valid || backState.InputHash != draftState.InputHash {
				t.Errorf("saved=%v %s=%q: read back valid %v hash %q, draft valid %v hash %q", saved, ch.id, ch.value, backState.Valid, backState.InputHash, draftState.Valid, draftState.InputHash)
			}
		}
	}
	t.Logf("exports refused: %v", refused)
}
