package formspec

import (
	"testing"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// allocatorOf is the Shared GPU allocator st compiles, and the one its
// settings file names ("" when it names none).
func allocatorOf(t *testing.T, st *State) (compiled, file string) {
	t.Helper()
	o, err := st.DraftOptions()
	if err != nil {
		t.Fatal(err)
	}
	m, err := st.ConfigMap()
	if err != nil {
		t.Fatal(err)
	}
	return string(o.GPUSharedAllocator), m[KeyGPUSharedAllocator]
}

// DT2.09: the form keeps the allocator it was opened with while the GPU
// platform is off, so turning the platform on compiles that allocator and
// writes it, instead of an empty one (the legacy device plugin) that the
// file it writes does not name.
func TestGPUAllocatorIsKeptWhileThePlatformIsOff(t *testing.T) {
	for _, chosen := range []clusterinit.GPUSharedAllocator{"", clusterinit.GPUSharedAllocatorDRA, clusterinit.GPUSharedAllocatorLegacy} {
		o := clusterinit.InitDefaults()
		if chosen != "" {
			o.GPUSharedAllocator = chosen
		}
		want := string(o.GPUSharedAllocator)
		st := InitialState(o)
		// Off, the form plans with the allocator init plans with for the
		// same input, and its file names none.
		applied := clusterinit.InitDefaults()
		if err := st.Apply(applied); err != nil {
			t.Fatal(err)
		}
		if string(applied.GPUSharedAllocator) != want {
			t.Fatalf("%q: off, the form plans with %q", chosen, applied.GPUSharedAllocator)
		}
		if _, file := allocatorOf(t, st); file != "" {
			t.Fatalf("%q: off, the file names allocator %q", chosen, file)
		}
		on := st.Clone()
		on.GPUPlatform = string(clusterinit.GPUPlatformEnabled)
		if compiled, file := allocatorOf(t, on); compiled != want || file != want {
			t.Fatalf("%q: on, the form compiles %q and writes %q, want %q", chosen, compiled, file, want)
		}
	}
}

// The raw settings editor rebuilds the form from its settings file, which
// names no allocator while the GPU platform is off: an edit of another key
// keeps the form's allocator, an edit of the allocator sets it, and removing
// it gives what a file without the key installs, init's default.
func TestGPUAllocatorSurvivesTheSettingsEditor(t *testing.T) {
	o := clusterinit.InitDefaults()
	o.GPUSharedAllocator = clusterinit.GPUSharedAllocatorDRA
	st := InitialState(o)
	on := func(s State) string {
		t.Helper()
		s.GPUPlatform = string(clusterinit.GPUPlatformEnabled)
		compiled, file := allocatorOf(t, &s)
		if compiled != file {
			t.Fatalf("the form compiles %q and writes %q", compiled, file)
		}
		return compiled
	}
	next, err := st.EditedConfig("CLUSTER_NAME", "east", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := on(next); got != "dra" {
		t.Fatalf("another key's edit gives %q", got)
	}
	next, err = next.EditedConfig(KeyGPUSharedAllocator, "hami-device-plugin", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := on(next); got != "hami-device-plugin" {
		t.Fatalf("the allocator's edit gives %q", got)
	}
	next, err = next.EditedConfig(KeyGPUSharedAllocator, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := on(next); got != "auto" {
		t.Fatalf("removing the allocator gives %q", got)
	}
	// With the platform on, the file names the allocator: the same holds.
	st.GPUPlatform = string(clusterinit.GPUPlatformEnabled)
	next, err = st.EditedConfig("CLUSTER_NAME", "east", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := on(next); got != "dra" {
		t.Fatalf("on, another key's edit gives %q", got)
	}
	next, err = next.EditedConfig(KeyGPUSharedAllocator, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := on(next); got != "auto" {
		t.Fatalf("on, removing the allocator gives %q", got)
	}
}
