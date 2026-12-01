package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// Unsupported is a Backend with no work behind it: its sessions answer every
// request with CodeUnsupported and name the work package that brings the
// method. With it the handshake, engine.cancel and engine.shutdown work end to
// end before any of the engine's services is connected.
type Unsupported struct{}

// Open returns a session with a random ID.
func (Unsupported) Open(context.Context, Frontend, protocol.ClientInfo) (Session, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, fmt.Errorf("cannot name the session: %w", err)
	}
	return UnsupportedSession{SessionID: "s-" + hex.EncodeToString(b[:])}, nil
}

// UnsupportedSession answers every request with CodeUnsupported. A session
// that implements part of the protocol embeds it and overrides the methods it
// offers.
type UnsupportedSession struct {
	// SessionID is what ID returns.
	SessionID string
}

// Work packages of the desktop delivery plan, named in the answers so a
// person who meets one knows what is missing.
const (
	wpServiceLayer = "DT2.03"
	wpPrompts      = "DT2.05"
	wpConfigFile   = "DT2.07"
	wpRemoteEngine = "DT4"
	// The demo engine (DT2.04) serves checks, discovery, the plan and runs
	// with synthetic data; a live engine gets them with the install.
	wpInstall = "DT5"
)

func notYet(method, workPackage string) *protocol.Error {
	return &protocol.Error{
		Code:    protocol.CodeUnsupported,
		Message: fmt.Sprintf("%s is not available in this engine yet; work package %s adds it", method, workPackage),
		Data:    &protocol.ErrorData{Reason: "not-implemented"},
	}
}

// ID returns SessionID.
func (s UnsupportedSession) ID() string { return s.SessionID }

// Close does nothing.
func (UnsupportedSession) Close() {}

func (UnsupportedSession) SpecDescribe(context.Context, protocol.SpecDescribeParams) (protocol.SpecDescribeResult, error) {
	return protocol.SpecDescribeResult{}, notYet(protocol.MethodSpecDescribe, wpServiceLayer)
}

func (UnsupportedSession) SpecGet(context.Context, protocol.SpecGetParams) (protocol.SpecState, error) {
	return protocol.SpecState{}, notYet(protocol.MethodSpecGet, wpServiceLayer)
}

func (UnsupportedSession) SpecSet(context.Context, protocol.SpecSetParams) (protocol.SpecState, error) {
	return protocol.SpecState{}, notYet(protocol.MethodSpecSet, wpServiceLayer)
}

func (UnsupportedSession) SpecImport(context.Context, protocol.SpecImportParams) (protocol.SpecImportResult, error) {
	return protocol.SpecImportResult{}, notYet(protocol.MethodSpecImport, wpConfigFile)
}

func (UnsupportedSession) SpecExport(context.Context, protocol.SpecExportParams) (protocol.SpecExportResult, error) {
	return protocol.SpecExportResult{}, notYet(protocol.MethodSpecExport, wpConfigFile)
}

func (UnsupportedSession) HostsList(context.Context, protocol.HostsListParams) (protocol.HostsListResult, error) {
	return protocol.HostsListResult{}, notYet(protocol.MethodHostsList, wpServiceLayer)
}

func (UnsupportedSession) HostsSet(context.Context, protocol.HostsSetParams) (protocol.HostsListResult, error) {
	return protocol.HostsListResult{}, notYet(protocol.MethodHostsSet, wpServiceLayer)
}

func (UnsupportedSession) HostsTrust(context.Context, protocol.HostsTrustParams) (protocol.HostsListResult, error) {
	return protocol.HostsListResult{}, notYet(protocol.MethodHostsTrust, wpPrompts)
}

func (UnsupportedSession) HostsDiscover(context.Context, protocol.HostsDiscoverParams) (protocol.HostsDiscoverResult, error) {
	return protocol.HostsDiscoverResult{}, notYet(protocol.MethodHostsDiscover, wpInstall)
}

func (UnsupportedSession) ChecksRun(context.Context, protocol.ChecksRunParams) (protocol.ReadinessReport, error) {
	return protocol.ReadinessReport{}, notYet(protocol.MethodChecksRun, wpInstall)
}

func (UnsupportedSession) PlanPreview(context.Context, protocol.PlanPreviewParams) (protocol.PlanPreview, error) {
	return protocol.PlanPreview{}, notYet(protocol.MethodPlanPreview, wpInstall)
}

func (UnsupportedSession) RunStart(context.Context, protocol.RunStartParams) (protocol.RunStartResult, error) {
	return protocol.RunStartResult{}, notYet(protocol.MethodRunStart, wpInstall)
}

func (UnsupportedSession) RunStatus(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
	return protocol.RunStatus{}, notYet(protocol.MethodRunStatus, wpInstall)
}

func (UnsupportedSession) RunCancel(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
	return protocol.RunStatus{}, notYet(protocol.MethodRunCancel, wpInstall)
}

func (UnsupportedSession) RunPause(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
	return protocol.RunStatus{}, notYet(protocol.MethodRunPause, wpInstall)
}

func (UnsupportedSession) RunResume(context.Context, protocol.RunRef) (protocol.RunStatus, error) {
	return protocol.RunStatus{}, notYet(protocol.MethodRunResume, wpInstall)
}

func (UnsupportedSession) SessionList(context.Context, protocol.SessionListParams) (protocol.SessionListResult, error) {
	return protocol.SessionListResult{}, notYet(protocol.MethodSessionList, wpRemoteEngine)
}

func (UnsupportedSession) SessionAttach(context.Context, protocol.SessionAttachParams) (protocol.SessionAttachResult, error) {
	return protocol.SessionAttachResult{}, notYet(protocol.MethodSessionAttach, wpRemoteEngine)
}
