package protocol

// FieldKind says how a form field is edited.
type FieldKind string

const (
	// FieldText: free text.
	FieldText FieldKind = "text"
	// FieldSelect: one of Options, shown as a list.
	FieldSelect FieldKind = "select"
	// FieldRadio: one of Options, shown side by side with their descriptions.
	FieldRadio FieldKind = "radio"
	// FieldToggle: "true" or "false".
	FieldToggle FieldKind = "toggle"
)

// FieldOption is one allowed value of a select or radio field.
type FieldOption struct {
	// Value is what spec.set takes.
	Value string `json:"value"`
	// Label is what a person reads. Empty means show Value.
	Label string `json:"label,omitempty"`
	// Description explains the choice.
	Description string `json:"description,omitempty"`
}

// FormField describes one setting of the install form. The description is the
// engine's own, so every front end shows the same fields, in the same order,
// with the same help.
type FormField struct {
	// ID is stable across releases and is what spec.set and errors refer to.
	ID string `json:"id"`
	// Label is the field's name.
	Label string `json:"label"`
	// Description is one line of help.
	Description string `json:"description,omitempty"`
	// Kind says how the field is edited.
	Kind FieldKind `json:"kind"`
	// Options lists the allowed values of a select or radio field.
	Options []FieldOption `json:"options,omitempty"`
	// Required means an empty value is an error.
	Required bool `json:"required,omitempty"`
	// Advanced means the field has a safe default and can stay folded away.
	Advanced bool `json:"advanced,omitempty"`
	// ConfigKey is the cluster-config.env key this field writes, when it
	// writes exactly one.
	ConfigKey string `json:"configKey,omitempty"`
}

// FormSection groups fields under one step of the form.
type FormSection struct {
	// ID is stable across releases.
	ID string `json:"id"`
	// Title is the step's name.
	Title string `json:"title"`
	// Fields are in display order.
	Fields []FormField `json:"fields"`
}

// SpecDescribeParams asks for the form's shape.
type SpecDescribeParams struct{}

// SpecDescribeResult is the form's shape. It does not change during a
// conversation; which fields are visible does, and is part of SpecState.
type SpecDescribeResult struct {
	// Sections are in display order.
	Sections []FormSection `json:"sections"`
}

// FieldState is the current state of one field.
type FieldState struct {
	// ID names the field.
	ID string `json:"id"`
	// Value is the current value. Toggles are "true" or "false".
	Value string `json:"value"`
	// Visible is false when other choices make the field irrelevant.
	Visible bool `json:"visible"`
	// Error says why the value is not acceptable. Empty means it is.
	Error string `json:"error,omitempty"`
}

// SpecState is the whole draft.
type SpecState struct {
	// Revision increases with every accepted change. spec.set must name the
	// revision it edits.
	Revision int64 `json:"revision"`
	// Fields holds every field, visible or not, in form order.
	Fields []FieldState `json:"fields"`
	// Valid is true when no visible field has an error.
	Valid bool `json:"valid"`
	// InputHash identifies the compiled input. It is empty while the draft is
	// not valid.
	InputHash string `json:"inputHash,omitempty"`
}

// SpecGetParams asks for the draft.
type SpecGetParams struct{}

// FieldChange sets one field.
type FieldChange struct {
	// ID names the field.
	ID string `json:"id"`
	// Value is the new value.
	Value string `json:"value"`
}

// SpecSetParams edits the draft. All changes apply or none does. A value that
// fails validation is still stored, with its error, so a person can keep
// typing; an unknown field or option is refused with CodeInvalidParams.
type SpecSetParams struct {
	// Revision is the revision the caller last saw. A different current
	// revision fails with CodeStale.
	Revision int64 `json:"revision"`
	// Changes are applied in order.
	Changes []FieldChange `json:"changes"`
}

// SpecFormat names a file format the draft can be read from or written to.
type SpecFormat string

const (
	// FormatEnv is the installer's settings file, cluster-config.env and the
	// spec `bootstrap init --config` reads: KEY=VALUE lines with Unix line
	// endings.
	FormatEnv SpecFormat = "env"
)

// SpecImportParams replaces the draft with the content of a settings file, read
// as `bootstrap init --config` reads it. The content travels in the message
// because the engine may run on another host.
//
// Settings files hold no secrets. A file with a value for a credential key
// (a password, a token, a secret key) is refused whole, the message naming the
// key and never the value, and the engine removes the value from everything
// it sends on the connection from then on.
type SpecImportParams struct {
	// Revision is the revision the caller last saw. A different current
	// revision fails with CodeStale and changes nothing.
	Revision int64 `json:"revision"`
	// Format names the content's format.
	Format SpecFormat `json:"format"`
	// Content is the file's text, at most 1 MiB. Lines may end with LF or
	// CRLF; a carriage return anywhere else is refused.
	Content string `json:"content"`
}

// HostKeyPin is a host-key pin a settings file carries.
type HostKeyPin struct {
	// HostID names the host in the draft. Empty for a primary whose node name
	// the file does not give.
	HostID string `json:"hostId"`
	// SSHTarget is the host's SSH target in the draft, which the pin would be
	// bound to. Empty when the file gives the host none: the pin cannot be
	// trusted until it has one.
	SSHTarget string `json:"sshTarget"`
	// FingerprintSHA256 is the pin as the file writes it.
	FingerprintSHA256 string `json:"fingerprintSHA256"`
	// PinnedFingerprintSHA256 is set when the session already held another
	// pin, confirmed by a person, for the same SSH target. The
	// draft keeps that pin, so hosts.trust of the file's key fails with
	// CodeHostKeyMismatch; a front end shows the conflict, not an offer.
	PinnedFingerprintSHA256 string `json:"pinnedFingerprintSHA256,omitempty"`
}

// SpecImportResult reports what the import did.
type SpecImportResult struct {
	// State is the draft after the import.
	State SpecState `json:"state"`
	// PreservedKeys lists the file's keys the form has no field or host for,
	// in the file's order. They are kept as written and written back
	// unchanged on export.
	PreservedKeys []string `json:"preservedKeys"`
	// IgnoredKeys lists the file's keys the install does not read from it,
	// sorted: release pins and values init derives for a new cluster, which
	// a file without KUBE_DC_INIT_SPEC_VERSION (a clone source, such as a
	// sibling's cluster-config.env) does not hand on, and empty credential
	// keys. `bootstrap init --config` reports the same keys as ignored. They
	// are kept and written back unchanged on export.
	IgnoredKeys []string `json:"ignoredKeys"`
	// Notes say, in the installer's words, what the import read differently
	// from how the file writes it, such as a legacy key read as its current
	// form.
	Notes []string `json:"notes"`
	// UnconfirmedHostKeys are the file's host-key pins the import did not
	// apply. A file is not a person: a pin is applied only when the session
	// already held it, for the same SSH target. Every other pin is
	// listed here, and the draft holds no pin for that host, unless it holds
	// the one a person confirmed (see PinnedFingerprintSHA256). A person's
	// front end may show each one and apply it with hosts.trust, a person's
	// request; discovery also offers the key the host presents with
	// prompt.hostKey. Export writes only the pins the draft holds.
	UnconfirmedHostKeys []HostKeyPin `json:"unconfirmedHostKeys"`
}

// SpecExportParams asks for the draft as a settings file.
type SpecExportParams struct {
	// Format names the format wanted.
	Format SpecFormat `json:"format"`
}

// SpecExportResult is the draft as a settings file, one that spec.import,
// and the form `bootstrap init --config` opens, read back as the same draft.
// One difference is allowed: a draft without a fleet path is written
// without one, and reads back with the default path the plan uses.
//
// After spec.import, the export is the imported file with the lines of the
// settings the draft changed rewritten in place: comments, blank lines, the
// order and every other line are kept as they were read. A setting the file
// did not have is added at the end. Without an import it is the file the
// terminal installer saves for the draft (its 'S' key, `--save-config`).
type SpecExportResult struct {
	// Format names the content's format.
	Format SpecFormat `json:"format"`
	// Revision is the revision of the draft the file was written from.
	Revision int64 `json:"revision"`
	// FileName is the conventional name for the file.
	FileName string `json:"fileName"`
	// Content is the file's text, with Unix line endings on every system.
	// It is the person's install input: a front end saves it readable by
	// its owner only, as the terminal installer does (mode 0600).
	Content string `json:"content"`
	// DroppedKeys lists keys of the imported file the export leaves out
	// although the draft did not remove what they hold, in the file's order.
	// Storage slots (CEPH_NODE_<n>), which the export may renumber, are not
	// listed. It fills when a credential file path the draft dropped,
	// because it names no file on the engine host, is one the selected TLS
	// mode does not use; and when the export had to become a saved spec
	// (see SavedSpec), which leaves out every key the draft does not hold,
	// because a saved spec would read them: the keys a clone source ignores,
	// such as a sibling's release pins, and its empty values.
	DroppedKeys []string `json:"droppedKeys"`
	// SavedSpec is true when the imported file was a clone source and the
	// export is a saved spec (KUBE_DC_INIT_SPEC_VERSION), because a clone
	// source could not hold the draft. A front end tells the person: the
	// file now restores every setting it holds.
	SavedSpec bool `json:"savedSpec,omitempty"`
}
