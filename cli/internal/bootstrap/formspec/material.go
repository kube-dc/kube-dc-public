package formspec

import (
	"errors"
	"fmt"
	"os"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
)

// The draft's material and input hash. A path in the form names a file on
// the host that runs init; these functions read it there.

// Home returns the home directory of the host init runs on, as
// os.UserHomeDir does. The default fleet path is under it.
type Home func() (string, error)

// initOptions compiles s the way `bootstrap init` receives it: over init's
// flag defaults (clusterinit.InitDefaults), with the defaults init fills in
// before it validates (clusterinit.DefaultFleetRepo, against home).
func (s *State) initOptions(home Home) (*clusterinit.InitOptions, error) {
	o := clusterinit.InitDefaults()
	if err := s.Apply(o); err != nil {
		return nil, err
	}
	clusterinit.DefaultFleetRepo(o, home)
	return o, nil
}

// PlanInput compiles s into the options `bootstrap init` plans with, as far
// as they follow from the input: initOptions, then init's own validation
// step (InitOptions.Validate, which also normalises device paths and device
// lists), then clusterinit.BindInputMaterial. Only regular files are read.
// The default fleet path is under this host's home directory.
func (s *State) PlanInput(getenv clusterinit.Getenv) (*clusterinit.InitOptions, error) {
	return s.PlanInputFrom(getenv, os.UserHomeDir)
}

// PlanInputFrom is PlanInput with the home directory the default fleet path
// is under.
func (s *State) PlanInputFrom(getenv clusterinit.Getenv, home Home) (*clusterinit.InitOptions, error) {
	o, err := s.initOptions(home)
	if err != nil {
		return nil, err
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	if err := bindMaterial(o, getenv); err != nil {
		return nil, err
	}
	return o, nil
}

// PlanInputHash is the input hash of the plan init builds from s:
// clusterinit.BuildPlan over PlanInput. What init derives at run time from a
// live host or registry is not in it (see the protocol document).
func (s *State) PlanInputHash(getenv clusterinit.Getenv) (string, error) {
	return s.PlanInputHashFrom(getenv, os.UserHomeDir)
}

// PlanInputHashFrom is PlanInputHash with the home directory the default
// fleet path is under.
func (s *State) PlanInputHashFrom(getenv clusterinit.Getenv, home Home) (string, error) {
	o, err := s.PlanInputFrom(getenv, home)
	if err != nil {
		return "", err
	}
	plan, err := clusterinit.BuildPlan(o, clusterinit.FleetState{})
	if err != nil {
		return "", err
	}
	return plan.InputHash, nil
}

// MaterialProblem is the problem a draft has when the material it names
// cannot be bound, or nil when it can. It reads nothing while a credential
// file field already has an error, or while the draft does not compile;
// Problems reports those. It checks what init's preflight checks, which the
// terminal installer leaves to init after Review.
func (s *State) MaterialProblem(getenv clusterinit.Getenv) *Problem {
	for _, f := range Fields() {
		if f.Section == "Certificates" && f.IsVisible(s) && FieldError(f, s) != "" {
			return nil
		}
	}
	o, err := s.DraftOptions()
	if err != nil {
		return nil
	}
	err = bindMaterial(o, getenv)
	var me *clusterinit.InputMaterialError
	if !errors.As(err, &me) {
		return nil
	}
	field := "certificates.tls-mode"
	switch me.Material {
	case clusterinit.MaterialWildcardTLS:
		field = "certificates.tls-cert"
	case clusterinit.MaterialTrustedCA:
		field = "certificates.trusted-ca-bundle"
	}
	return &Problem{Section: "Certificates", Field: field, Message: me.Error(), label: "Certificates: "}
}

// bindMaterial is clusterinit.BindInputMaterial for a draft: every file it
// would read must first be a regular file, the form's own rule
// (ValidateCredentialFile), so that a FIFO, a device or a directory is never
// opened. A file replaced between the check and the read is the one case
// left; callers read outside any lock.
func bindMaterial(o *clusterinit.InitOptions, getenv clusterinit.Getenv) error {
	for _, f := range materialFiles(o) {
		if fi, err := os.Stat(f.path); err != nil || !fi.Mode().IsRegular() {
			return &clusterinit.InputMaterialError{Material: f.material, Err: fmt.Errorf("%s is not a regular file on this host", f.what)}
		}
	}
	return clusterinit.BindInputMaterial(o, getenv, nil)
}

type materialFile struct{ material, what, path string }

// materialFiles are the files BindInputMaterial reads for o. Messages about
// them name the file's role, never its path: an operator may have pasted a
// secret where a path belongs.
func materialFiles(o *clusterinit.InitOptions) []materialFile {
	var out []materialFile
	add := func(material, what, path string) {
		if path != "" {
			out = append(out, materialFile{material, what, path})
		}
	}
	if o.TLSMode == clusterinit.TLSModeBYOWildcard {
		add(clusterinit.MaterialWildcardTLS, "the wildcard certificate file", o.TLSCert)
		add(clusterinit.MaterialWildcardTLS, "the wildcard key file", o.TLSKey)
	}
	if o.TLSMode == clusterinit.TLSModeACMEDNS01Route53 {
		add(clusterinit.MaterialDNS01Route53, "the Route53 secret key file", o.DNS01Route53SecretKeyFile)
	}
	add(clusterinit.MaterialDNS01Cloudflare, "the Cloudflare API token file", o.DNS01CloudflareAPITokenFile)
	add(clusterinit.MaterialTrustedCA, "the private CA bundle file", o.TrustedCABundle)
	return out
}
