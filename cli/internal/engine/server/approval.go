package server

import (
	"context"
	"fmt"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/bootstrap/clusterinit"
	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// The rules of the two prompts that approve something, in one place, so that
// every session asks and checks them the same way: the demo engine now, a
// live one with the install (DT5).

// ConfirmPlan asks the person to approve plan with prompt.confirm and returns
// nil only for an approval of exactly that plan: approved, the same plan
// hash, and, when the plan wipes a disk, the devices' stable identities typed
// exactly. Any other answer is a *protocol.Error of CodeRefused. An error of
// the prompt itself, such as no front end that asks a person, is returned as
// it is.
//
// The answer approves the plan that was shown, by its hash. The caller checks
// afterwards that the current plan still has that hash before it changes
// anything, and runs the plan that was approved.
func ConfirmPlan(ctx context.Context, front Frontend, title string, plan protocol.PlanPreview) error {
	typed, err := TypedConfirmation(plan.Effects)
	if err != nil {
		return err
	}
	// A person approves what they are shown. A plan whose text the
	// connection would redact (a value it keeps secret appears in it) is not
	// put to them: they would approve something they cannot read.
	shown := []string{plan.PlanHash, title, typed}
	for _, e := range plan.Effects {
		shown = append(shown, string(e.Kind), e.Target, e.Summary, e.Subject)
	}
	if err := hidden(front, shown...); err != nil {
		return err
	}
	answer, err := front.PromptConfirm(ctx, protocol.ConfirmPromptParams{PlanHash: plan.PlanHash, Title: title,
		Effects: plan.Effects, TypedConfirmation: typed})
	if err != nil {
		return err
	}
	refused := func(reason, message, next string) error {
		return &protocol.Error{Code: protocol.CodeRefused, Message: message,
			Data: &protocol.ErrorData{Reason: reason, NextAction: next}}
	}
	// What the person sent is not repeated: these messages name the plan the
	// engine showed, never the answer.
	switch {
	case !answer.Approved:
		return refused("declined", "the plan was not approved, so nothing was changed",
			"Review the plan and start the run again when it is right.")
	case answer.PlanHash != plan.PlanHash:
		return refused("plan-hash-mismatch", fmt.Sprintf("the approval is not for plan %s, the one that was shown, so nothing was changed", plan.PlanHash),
			"Preview the plan again and approve the plan you reviewed.")
	case typed != "" && answer.Typed != typed:
		return refused("typed-confirmation-mismatch", "the text typed to confirm the disk wipe is not the devices' stable identities, so nothing was changed",
			"Type the stable identity of every device the plan wipes, exactly as shown.")
	}
	return nil
}

// TypedConfirmation is the text a person types to approve effects: the
// stable identities of the devices they wipe, in their order, joined by ", ".
// It is empty when nothing is wiped. A wipe without a stable identity, the
// installer's "wwn:..." or "path:/dev/disk/by-id/...", cannot be approved: a
// device path can change between the check and the write.
func TypedConfirmation(effects []protocol.Effect) (string, error) {
	var ids []string
	for _, e := range effects {
		if e.Kind != protocol.EffectDiskWipe {
			continue
		}
		subject := strings.TrimSpace(e.Subject)
		// The installer's stable identities (setup.DiskFact.StableID): a
		// WWN, or a /dev/disk/by-id path. Never a plain device path.
		if !stableID(subject) {
			return "", &protocol.Error{Code: protocol.CodeBlocked,
				Message: fmt.Sprintf("a disk wipe on %s does not name the device's stable identity, so it cannot be approved", e.Target),
				Data:    &protocol.ErrorData{Reason: "disk-identity-missing", NextAction: "Inspect the host again so the plan names the device by its stable identity."}}
		}
		ids = append(ids, subject)
	}
	return strings.Join(ids, ", "), nil
}

// stableID reports whether s is a stable identity in the installer's form,
// with something after its prefix.
func stableID(s string) bool {
	for _, prefix := range []string{"wwn:", "path:/dev/disk/by-id/"} {
		if rest, ok := strings.CutPrefix(s, prefix); ok && strings.TrimSpace(rest) != "" {
			return true
		}
	}
	return false
}

// HostKeyTrusted decides whether key, which the host at sshTarget presented,
// may be used, by the rule of the terminal installer and the SSH adapter:
//
//   - A host with a pinned key is trusted only with that key. Any other key
//     is a *protocol.Error of CodeHostKeyMismatch, and it is never offered to
//     the person: trust is not relaxed for a mismatch.
//   - A host without a pin is offered to the person with prompt.hostKey.
//     trusted is the answer. A front end that does not ask a person is not
//     asked: the host stays untrusted.
//
// prompted reports whether the person was asked; the caller pins the key
// when trusted and prompted are both true.
func HostKeyTrusted(ctx context.Context, front Frontend, hostID, sshTarget, pinned string, key protocol.HostKey) (trusted, prompted bool, err error) {
	if !validFingerprint(key.FingerprintSHA256) {
		return false, false, &protocol.Error{Code: protocol.CodeBlocked,
			Message: fmt.Sprintf("host %s presented no SHA256 host-key fingerprint the engine can check", hostID),
			Data:    &protocol.ErrorData{Reason: "host-key-unreadable", NextAction: "Check the SSH server on the host and inspect it again."}}
	}
	switch {
	case pinned == key.FingerprintSHA256:
		return true, false, nil
	case pinned != "":
		return false, false, &protocol.Error{Code: protocol.CodeHostKeyMismatch,
			Message: fmt.Sprintf("host %s (%s) presented host key %s, not the pinned %s; the connection is refused", hostID, sshTarget, key.FingerprintSHA256, pinned),
			Data: &protocol.ErrorData{Reason: "host-key-mismatch",
				NextAction: "Check the host's key from a trusted console. If the host was re-installed, export the draft, import it on a new connection, where its old pin is listed and not applied, and trust the new key there."}}
	case !front.Client().Prompts:
		return false, false, nil
	}
	if err := hidden(front, hostID, sshTarget, key.Address, key.Algorithm, key.FingerprintSHA256); err != nil {
		return false, false, err
	}
	answer, err := front.PromptHostKey(ctx, protocol.HostKeyPromptParams{HostID: hostID, SSHTarget: sshTarget, Key: key})
	if err != nil {
		return false, true, err
	}
	if answer.Trust && answer.FingerprintSHA256 != key.FingerprintSHA256 {
		// What the person sent is not repeated, as for prompt.confirm: the
		// message names the key the engine showed.
		return false, true, &protocol.Error{Code: protocol.CodeRefused,
			Message: fmt.Sprintf("the trust is not for host key %s, the one host %s presented, so nothing was pinned", key.FingerprintSHA256, hostID),
			Data: &protocol.ErrorData{Reason: "fingerprint-mismatch",
				NextAction: "Inspect the host again and confirm the key it presents."}}
	}
	return answer.Trust, true, nil
}

// hidden refuses an approval whose text the connection would redact: a
// value it keeps secret, such as one found in an imported settings file,
// appears in it, so the person would be asked to approve a "[REDACTED]".
// It refuses early, with the same error the server gives when the encoded
// prompt itself would be redacted (a value registered meanwhile).
func hidden(front Frontend, shown ...string) error {
	for _, s := range shown {
		if s != "" && front.Redacts(s) {
			return redactedApproval()
		}
	}
	return nil
}

// redactedApproval is the refusal of a prompt.confirm or prompt.hostKey that
// would reach the person with a value replaced by RedactedMarker.
func redactedApproval() *protocol.Error {
	return &protocol.Error{Code: protocol.CodeBlocked,
		Message: "what the person would be asked to approve holds a value this connection keeps secret, so it would be shown as [REDACTED]; nothing was asked",
		Data: &protocol.ErrorData{Reason: "redacted-content",
			NextAction: "Change the setting that holds that value, or continue on a new connection."}}
}

// validFingerprint is the installer's rule for a SHA256 host-key
// fingerprint.
func validFingerprint(fp string) bool {
	return fp != "" && clusterinit.ValidateSSHHostKeyField(fp) == nil
}
