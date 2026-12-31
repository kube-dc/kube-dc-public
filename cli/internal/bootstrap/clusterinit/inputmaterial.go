package clusterinit

// Input material: the files and environment values an input refers to
// rather than holds. init reads them before it plans, validates each, and
// binds the plan to their fingerprints, so the input hash changes when the
// material does even though the settings file does not. Both init's
// preflight and the engine's draft go through BindInputMaterial.

// Getenv reads one environment value; os.Getenv in a real run.
type Getenv func(string) string

// WildcardTLSFor loads the byo-wildcard certificate and key o names, or
// returns (nil, nil) in another TLS mode.
func WildcardTLSFor(o *InitOptions) (*WildcardTLSMaterial, error) {
	if o.TLSMode != TLSModeBYOWildcard {
		return nil, nil
	}
	return LoadWildcardTLS(o.TLSCert, o.TLSKey, o.Domain)
}

// DNS01Route53For loads the acme-dns01-route53 solver config o names (the
// secret key from its file or the environment), or returns (nil, nil) in
// another TLS mode.
func DNS01Route53For(o *InitOptions, getenv Getenv) (*DNS01Route53Material, error) {
	if o.TLSMode != TLSModeACMEDNS01Route53 {
		return nil, nil
	}
	return LoadDNS01Route53(o.DNS01Route53ZoneID, o.DNS01Route53Region, o.DNS01Route53AccessKeyID,
		o.DNS01Route53SecretKeyFile, getenv(KubeDCDNS01SecretKeyEnv))
}

// DNS01CloudflareFor loads the Cloudflare DNS-01 solver config o names, or
// returns (nil, nil) when neither the dedicated mode nor the wildcard opt-in
// is in play.
func DNS01CloudflareFor(o *InitOptions, getenv Getenv) (*DNS01CloudflareMaterial, error) {
	return LoadDNS01Cloudflare(o.TLSMode, o.Domain, o.DNS01CloudflareZone,
		o.DNS01CloudflareAPITokenFile, getenv(KubeDCDNS01CloudflareTokenEnv))
}

// TrustedCAFor loads the private CA bundle o names, or returns (nil, nil)
// without one.
func TrustedCAFor(o *InitOptions) (*TrustedCAMaterial, error) {
	m, err := LoadTrustedCABundle(o.TrustedCABundle)
	if err != nil || m == nil || o.Mode != ModeInstall || o.Sets[openBaoModeKey] != "only" {
		return m, err
	}
	if services, err := ResolveManagedServices(o); err == nil && services.Mode == "on" {
		if err := validateServicePublisherCA(m); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// Input materials, as InputMaterialError names them.
const (
	MaterialWildcardTLS     = "wildcard-tls"
	MaterialDNS01Route53    = "dns01-route53"
	MaterialDNS01Cloudflare = "dns01-cloudflare"
	MaterialTrustedCA       = "trusted-ca"
)

// InputMaterialError is a material that could not be loaded or is not
// acceptable. Its text is the loader's own.
type InputMaterialError struct {
	Material string
	Err      error
}

func (e *InputMaterialError) Error() string { return e.Err.Error() }
func (e *InputMaterialError) Unwrap() error { return e.Err }

// BindInputMaterial loads, in this order, the byo-wildcard certificate and
// key, the Route53 secret key, the Cloudflare token and the private CA bundle
// that o names; validates each; and binds o to it: the fingerprints the input
// hash covers, the canonical Route53 region, and the Cloudflare zone and
// scope. bound (nil-safe) sees each material as soon as o is bound to it. The
// first failure stops the binding and is an *InputMaterialError.
func BindInputMaterial(o *InitOptions, getenv Getenv, bound func(material any)) error {
	report := func(m any) {
		if bound != nil {
			bound(m)
		}
	}
	if m, err := WildcardTLSFor(o); err != nil {
		return &InputMaterialError{MaterialWildcardTLS, err}
	} else if m != nil {
		// Bind the plan to THIS certificate, not merely the mode.
		o.TLSCertFingerprint = m.Fingerprint
		report(m)
	}
	if m, err := DNS01Route53For(o, getenv); err != nil {
		return &InputMaterialError{MaterialDNS01Route53, err}
	} else if m != nil {
		o.DNS01Route53Region = m.Region // canonicalized (default filled)
		o.DNS01SecretKeyFingerprint = m.Fingerprint
		report(m)
	}
	if m, err := DNS01CloudflareFor(o, getenv); err != nil {
		return &InputMaterialError{MaterialDNS01Cloudflare, err}
	} else if m != nil {
		o.DNS01CloudflareZone = m.Zone
		o.DNS01CloudflareScope = m.Scope
		o.DNS01CloudflareTokenFingerprint = m.Fingerprint
		report(m)
	}
	if m, err := TrustedCAFor(o); err != nil {
		return &InputMaterialError{MaterialTrustedCA, err}
	} else if m != nil {
		o.TrustedCAFingerprint = m.Fingerprint
		report(m)
	}
	return nil
}
