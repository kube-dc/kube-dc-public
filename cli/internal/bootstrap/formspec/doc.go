// Package formspec is the install form without a screen: its fields and
// sections, the get and set of every field on the form State, visibility,
// validation and defaults, and the mapping between State and
// clusterinit.InitOptions (and through it the settings file).
//
// The terminal installer (tui/screens/initform) and the engine protocol
// (kube-dc engine) are both clients of this package, so the two front ends
// cannot drift. It imports no Bubble Tea, Lip Gloss or other terminal
// package, directly or through a dependency; a test enforces that.
//
// What stays with a front end is presentation and the work around the form:
// key handling, layout, discovery, readiness, sessions and actions. A field
// here only describes a value of the State.
package formspec
