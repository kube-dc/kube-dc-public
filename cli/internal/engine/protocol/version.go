package protocol

import "fmt"

// Version is the protocol version. It is independent of the engine's release
// version.
type Version struct {
	// Major changes when a message stops meaning what it meant, or a required
	// field, method or event is removed.
	Major int `json:"major"`
	// Minor changes when methods, events, optional fields or enum values are
	// added. A reader ignores fields and events it does not know.
	Minor int `json:"minor"`
}

// Current is the version this package describes.
//
// 1.0 is the first stable version. What a later 1.x may add, and what needs
// 2.0, is the compatibility rule in docs/internal/desktop-engine-protocol.md,
// "Versions". The 0.x versions came before it and carry no promise.
var Current = Version{Major: 1, Minor: 0}

func (v Version) String() string { return fmt.Sprintf("%d.%d", v.Major, v.Minor) }

// Compatible reports whether a front end speaking app can work with an engine
// speaking engine. It returns nil when it can. Both sides call it: the engine
// when it answers engine.initialize, a front end when it reads engine.hello.
//
// From 1.0 on, the major versions must match and the engine may be at most one
// minor version older than the front end, so that an engine already installed
// on a bastion keeps working after the app updates. A newer engine is
// accepted: minor versions only add. A 0.x version is a development version
// from before 1.0: it works only with the same 0.x version, never with a 1.x
// one.
func Compatible(app, engine Version) error {
	for _, v := range []Version{app, engine} {
		if v.Major < 0 || v.Minor < 0 {
			return fmt.Errorf("protocol %s is not a version: neither number may be negative", v)
		}
	}
	if app.Major != engine.Major {
		if app.Major == 0 || engine.Major == 0 {
			return fmt.Errorf("front end protocol %s cannot talk to engine protocol %s: a 0.x version comes from before the stable protocol 1.0 and works only with the same 0.x version", app, engine)
		}
		return fmt.Errorf("front end protocol %s cannot talk to engine protocol %s: different major version", app, engine)
	}
	if app.Major == 0 {
		if app.Minor != engine.Minor {
			return fmt.Errorf("front end protocol %s cannot talk to engine protocol %s: versions before 1.0 must match exactly", app, engine)
		}
		return nil
	}
	if engine.Minor < app.Minor-1 {
		return fmt.Errorf("engine protocol %s is more than one minor version older than front end protocol %s", engine, app)
	}
	return nil
}
