package kubeconfig

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shalb/kube-dc/cli/internal/atomicfile"
	"gopkg.in/yaml.v3"
)

// Config represents a kubeconfig file structure
type Config struct {
	APIVersion     string         `yaml:"apiVersion"`
	Kind           string         `yaml:"kind"`
	CurrentContext string         `yaml:"current-context"`
	Clusters       []NamedCluster `yaml:"clusters"`
	Contexts       []NamedContext `yaml:"contexts"`
	Users          []NamedUser    `yaml:"users"`
	Preferences    map[string]any `yaml:"preferences,omitempty"`
	Extra          map[string]any `yaml:",inline"`
}

// NamedCluster represents a cluster entry in kubeconfig
type NamedCluster struct {
	Name    string         `yaml:"name"`
	Cluster Cluster        `yaml:"cluster"`
	Extra   map[string]any `yaml:",inline"`
}

// Cluster contains cluster connection information
type Cluster struct {
	Server                   string         `yaml:"server"`
	CertificateAuthority     string         `yaml:"certificate-authority,omitempty"`
	CertificateAuthorityData string         `yaml:"certificate-authority-data,omitempty"`
	InsecureSkipTLSVerify    bool           `yaml:"insecure-skip-tls-verify,omitempty"`
	TLSServerName            string         `yaml:"tls-server-name,omitempty"`
	ProxyURL                 string         `yaml:"proxy-url,omitempty"`
	Extra                    map[string]any `yaml:",inline"`
}

// NamedContext represents a context entry in kubeconfig
type NamedContext struct {
	Name    string         `yaml:"name"`
	Context Context        `yaml:"context"`
	Extra   map[string]any `yaml:",inline"`
}

// Context contains context settings
type Context struct {
	Cluster   string         `yaml:"cluster"`
	User      string         `yaml:"user"`
	Namespace string         `yaml:"namespace,omitempty"`
	Extra     map[string]any `yaml:",inline"`
}

// NamedUser represents a user entry in kubeconfig
type NamedUser struct {
	Name  string         `yaml:"name"`
	User  User           `yaml:"user"`
	Extra map[string]any `yaml:",inline"`
}

// User contains user authentication information
type User struct {
	Exec  *ExecConfig    `yaml:"exec,omitempty"`
	Extra map[string]any `yaml:",inline"`
}

// ExecConfig contains exec credential plugin configuration
type ExecConfig struct {
	APIVersion      string         `yaml:"apiVersion"`
	Command         string         `yaml:"command"`
	Args            []string       `yaml:"args,omitempty"`
	InteractiveMode string         `yaml:"interactiveMode,omitempty"`
	Extra           map[string]any `yaml:",inline"`
}

// Manager handles kubeconfig file operations
type Manager struct {
	path string
}

// NewManager creates a new kubeconfig manager
func NewManager() (*Manager, error) {
	// Match kubectl's write destination: the first non-empty path in the list.
	var path string
	for _, candidate := range filepath.SplitList(os.Getenv("KUBECONFIG")) {
		if candidate != "" {
			path = candidate
			break
		}
	}
	if path == "" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("failed to get home directory: %w", err)
		}
		path = filepath.Join(homeDir, ".kube", "config")
	}

	// Ensure directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create kubeconfig directory: %w", err)
	}

	return &Manager{path: path}, nil
}

// Path returns the kubeconfig file path the manager will read from /
// write to. Useful for surfacing in the TUI ("Kube-DC Contexts —
// ~/.kube/config").
func (m *Manager) Path() string { return m.path }

// ClusterConnection returns settings only for the exact named API endpoint.
func (m *Manager) ClusterConnection(clusterName, server string) (Cluster, error) {
	config, err := m.Load()
	if err != nil {
		return Cluster{}, err
	}
	for _, named := range config.Clusters {
		if named.Name != clusterName || named.Cluster.Server != server {
			continue
		}
		return named.Cluster, nil
	}
	return Cluster{}, nil
}

// ClusterCA returns only trust already configured for this exact API endpoint.
// Relative certificate file paths resolve beside the kubeconfig that owns them.
func (m *Manager) ClusterCA(clusterName, server string) (string, error) {
	cluster, err := m.ClusterConnection(clusterName, server)
	if err != nil {
		return "", err
	}
	if cluster.CertificateAuthorityData != "" {
		data, err := base64.StdEncoding.DecodeString(cluster.CertificateAuthorityData)
		if err != nil {
			return "", fmt.Errorf("decode CA for cluster %q: %w", clusterName, err)
		}
		return string(data), nil
	}
	if cluster.CertificateAuthority != "" {
		path := cluster.CertificateAuthority
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(m.path), path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read CA for cluster %q: %w", clusterName, err)
		}
		return string(data), nil
	}
	return "", nil
}

// Load loads the kubeconfig file
func (m *Manager) Load() (*Config, error) {
	data, err := atomicfile.ReadFile(m.path)
	if err != nil {
		if os.IsNotExist(err) {
			// Return empty config
			return &Config{
				APIVersion: "v1",
				Kind:       "Config",
				Clusters:   []NamedCluster{},
				Contexts:   []NamedContext{},
				Users:      []NamedUser{},
			}, nil
		}
		return nil, fmt.Errorf("failed to read kubeconfig: %w", err)
	}

	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse kubeconfig: %w", err)
	}

	return &config, nil
}

// Save replaces the kubeconfig file with config in one step.
//
// The file is never written in place: the new contents go to a temporary file
// in the same folder, which is flushed and then renamed over the kubeconfig
// (internal/atomicfile). A reader, or a process stopped at any point, finds the
// previous kubeconfig or the complete new one, never an empty or half-written
// file. Everything a write in place would have kept is kept:
//
//   - A symbolic link is followed and the file it names is replaced, so the
//     link stays a link.
//   - The file keeps its permission bits, and on Unix its owner and group
//     where the system allows it. A new file is created 0600.
//   - A file the user may not write is refused, as a write in place would
//     refuse it, although the rename alone could replace it.
//
// A hard link to the kubeconfig is not kept: the rename gives the path a new
// file, and the other name keeps the previous contents. The same holds for a
// container that mounts the kubeconfig file itself: it keeps the previous file
// until it is mounted again. A path that is not a regular file (a device such
// as /dev/null, or a pipe) is written to in place, as before.
//
// On Windows a program that keeps the kubeconfig open for the 2 seconds the
// replace retries makes Save fail with an error that matches
// atomicfile.ErrInUse and says the file was left as it was.
func (m *Manager) Save(config *Config) error {
	data, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal kubeconfig: %w", err)
	}

	target, err := resolveLinks(m.path)
	if err != nil {
		return fmt.Errorf("failed to write kubeconfig: %w", err)
	}
	old, err := os.Stat(target)
	switch {
	case os.IsNotExist(err):
		err = atomicfile.Write(target, data, 0600)
	case err != nil:
	case !old.Mode().IsRegular():
		// A device or pipe, such as KUBECONFIG=/dev/null to keep no
		// kubeconfig: written to as before. Renaming over it would replace
		// the device itself.
		err = os.WriteFile(target, data, 0600)
	default:
		err = checkWritable(target, old)
		if err == nil {
			err = atomicfile.Replace(target, data, old)
		}
	}
	if err != nil {
		return fmt.Errorf("failed to write kubeconfig: %w", err)
	}
	return nil
}

// maxLinks bounds resolveLinks, as the kernel bounds a lookup (ELOOP).
const maxLinks = 40

// resolveLinks follows path through symbolic links to the file a write would
// change. A path that is not a link is used as it is. A link to a file that
// does not exist yet resolves to that file, which the write then creates, as
// opening the link for writing would.
func resolveLinks(path string) (string, error) {
	for i := 0; i < maxLinks; i++ {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return path, nil
		}
		// The system's own resolution, which also gets "../" right when a
		// folder on the way is itself a link.
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			return real, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		// A link to a file that does not exist: one step at a time, relative
		// to the folder the link really is in.
		dest, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(dest) {
			dir, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return "", err
			}
			dest = filepath.Join(dir, dest)
		}
		path = dest
	}
	return "", fmt.Errorf("%s: too many levels of symbolic links", path)
}

// checkWritable refuses what a write in place would refuse: a kubeconfig made
// read-only (chmod a-w, or the read-only attribute on Windows) is not replaced.
// On Unix it opens the file for writing without changing it, which also
// answers for root and access lists. On Windows the read-only attribute is in
// old's mode, and opening the file could fail for a moment only because
// another program is reading it.
func checkWritable(path string, old os.FileInfo) error {
	if runtime.GOOS == "windows" {
		if old.Mode().Perm()&0200 == 0 {
			return &os.PathError{Op: "open", Path: path, Err: os.ErrPermission}
		}
		return nil
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return f.Close()
}

// AddKubeDCContext adds or updates a Kube-DC context in the kubeconfig
// It preserves all non-Kube-DC entries
func (m *Manager) AddKubeDCContext(params AddContextParams) error {
	return m.AddKubeDCContexts([]AddContextParams{params})
}

// AddKubeDCContexts adds or updates several Kube-DC contexts with one read and
// one Save, so a login writes all of its contexts or none of them. Entries it
// does not name are kept. A parameter that is not valid fails the whole call
// before anything is written. With no parameters it writes nothing.
func (m *Manager) AddKubeDCContexts(params []AddContextParams) error {
	if len(params) == 0 {
		return nil
	}
	for _, p := range params {
		if p.UseSystemCA && p.CACert != "" {
			return fmt.Errorf("cannot set both a CA bundle and system CA trust")
		}
	}
	config, err := m.Load()
	if err != nil {
		return err
	}
	for _, p := range params {
		applyContext(config, p)
	}
	return m.Save(config)
}

// applyContext adds or updates one Kube-DC cluster, user and context in config.
func applyContext(config *Config, params AddContextParams) {
	clusterName := params.ClusterName
	userName := params.UserName
	contextName := params.ContextName

	// Encode CA cert to base64 if provided.
	//
	// NOT when verification is explicitly waived: client-go rejects a cluster
	// that carries both certificate-authority-data and
	// insecure-skip-tls-verify, so writing both produces a kubeconfig that
	// fails to load at all. --insecure is the stronger, explicit instruction,
	// so it wins and the CA is omitted.
	var caCertBase64 string
	if params.CACert != "" && !params.Insecure {
		caCertBase64 = base64.StdEncoding.EncodeToString([]byte(params.CACert))
	}

	// TLS verification is skipped ONLY when the caller explicitly asked for it.
	//
	// This used to read `params.Insecure || (params.CACert == "" && !params.Insecure)`,
	// which is true whenever no CA is supplied — and an empty CA is the NORMAL,
	// intended case for a cluster with a publicly-trusted certificate ("rely on
	// the system trust store"). The effect was that essentially every kubeconfig
	// this writes, for operators and tenants alike, carried
	// insecure-skip-tls-verify: true. Nobody asked for that, nothing surfaced
	// it, and it silently removed authentication of the API server from every
	// kubectl call the product hands out.
	//
	// With an empty CA and this false, client-go verifies against the system
	// roots, which is correct for a public certificate and correctly FAILS for
	// a private CA whose bundle was not supplied — the operator then passes the
	// CA (see --trusted-ca-bundle / the private-CA install path) or opts in
	// explicitly with --insecure.
	skipTLS := params.Insecure

	// Add or update cluster
	clusterFound := false
	for i, c := range config.Clusters {
		if c.Name == clusterName {
			cluster := Cluster{
				Server:                   params.Server,
				CertificateAuthorityData: caCertBase64,
				InsecureSkipTLSVerify:    skipTLS,
			}
			if c.Cluster.Server == params.Server {
				cluster.Extra = c.Cluster.Extra
				cluster.TLSServerName = c.Cluster.TLSServerName
				cluster.ProxyURL = c.Cluster.ProxyURL
			}
			// Re-authentication does not change trust for an existing API
			// endpoint. Omitting --ca-cert must not erase a private CA already
			// configured for it. Explicit CA replacement or --insecure wins;
			// never carry a CA over when the server address changes.
			if params.CACert == "" && !params.UseSystemCA && !params.Insecure && c.Cluster.Server == params.Server {
				cluster.CertificateAuthority = c.Cluster.CertificateAuthority
				cluster.CertificateAuthorityData = c.Cluster.CertificateAuthorityData
			}
			config.Clusters[i].Cluster = cluster
			clusterFound = true
			break
		}
	}
	if !clusterFound {
		config.Clusters = append(config.Clusters, NamedCluster{
			Name: clusterName,
			Cluster: Cluster{
				Server:                   params.Server,
				CertificateAuthorityData: caCertBase64,
				InsecureSkipTLSVerify:    skipTLS,
			},
		})
	}

	// Add or update user with exec credential plugin
	userFound := false
	for i, u := range config.Users {
		if u.Name == userName {
			config.Users[i].User = User{
				Exec: &ExecConfig{
					APIVersion:      "client.authentication.k8s.io/v1",
					Command:         execCommand(params),
					Args:            execArgs(params),
					InteractiveMode: "IfAvailable",
				},
			}
			userFound = true
			break
		}
	}
	if !userFound {
		config.Users = append(config.Users, NamedUser{
			Name: userName,
			User: User{
				Exec: &ExecConfig{
					APIVersion:      "client.authentication.k8s.io/v1",
					Command:         execCommand(params),
					Args:            execArgs(params),
					InteractiveMode: "IfAvailable",
				},
			},
		})
	}

	// Add or update context
	contextFound := false
	for i, c := range config.Contexts {
		if c.Name == contextName {
			config.Contexts[i].Context = Context{
				Cluster:   clusterName,
				User:      userName,
				Namespace: params.Namespace,
				Extra:     c.Context.Extra,
			}
			contextFound = true
			break
		}
	}
	if !contextFound {
		config.Contexts = append(config.Contexts, NamedContext{
			Name: contextName,
			Context: Context{
				Cluster:   clusterName,
				User:      userName,
				Namespace: params.Namespace,
			},
		})
	}

	// Set as current context if requested
	if params.SetCurrent {
		config.CurrentContext = contextName
	}
}

// AddContextParams contains parameters for adding a context
type AddContextParams struct {
	Server      string
	ClusterName string
	UserName    string
	ContextName string
	Namespace   string
	CACert      string // PEM-encoded CA certificate
	UseSystemCA bool   // Explicitly clear old CA data/files instead of preserving them
	Insecure    bool   // Skip TLS verification
	SetCurrent  bool

	// Realm, when non-empty, is passed to the exec plugin so it can
	// pick the right cached credentials when more than one identity is logged
	// in to the same cluster (Organization + platform admin). Older Organization
	// logins omitted this; a fresh login updates their shared user entry, while
	// kubeconfigs backed by the legacy single-file cache keep working.
	Realm string

	// ExecCommand, when non-empty, is written as the exec plugin's command in
	// place of DefaultExecCommand: an absolute path chosen by the caller
	// (`kube-dc login --exec-command`), for a tool that keeps its own copy of
	// this binary off PATH, such as Kube-DC Desktop. The caller validates it.
	// Empty keeps the default.
	ExecCommand string
}

// DefaultExecCommand is the exec plugin command written when the caller names
// none: kubectl finds `kube-dc` through PATH.
const DefaultExecCommand = "kube-dc"

// IsKubeDCExecCommand reports whether an exec plugin command runs a kube-dc
// binary: `kube-dc` found through PATH, or a path whose file name is kube-dc
// (kube-dc.exe on Windows), as `kube-dc login --exec-command` writes it.
func IsKubeDCExecCommand(command string) bool {
	base := command
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	return base == DefaultExecCommand || strings.EqualFold(base, DefaultExecCommand+".exe")
}

func execCommand(p AddContextParams) string {
	if p.ExecCommand != "" {
		return p.ExecCommand
	}
	return DefaultExecCommand
}

// execArgs builds the args slice for the kubeconfig user's exec plugin.
// Layout: ["credential", "--server", <url>, "--realm", <realm>?].
// Older Organization logins omitted --realm; kubeconfigs backed by the legacy
// single-file cache keep working via credentials.Manager's fallback.
func execArgs(p AddContextParams) []string {
	args := []string{"credential", "--server", p.Server}
	if p.Realm != "" {
		args = append(args, "--realm", p.Realm)
	}
	return args
}

// RemoveContext deletes a single named context from the kubeconfig and
// also drops the cluster and user entries it referenced **only if** no
// other surviving context still uses them. This is the surgical
// counterpart to RemoveKubeDCContexts, matching what an operator
// expects from `kx -d`: hit one row, lose one row.
//
// If the deleted context was current-context, current-context is
// cleared (operator can switch with `kube-dc bootstrap context` or
// `kx`).
//
// Returns nil if the context didn't exist (idempotent).
func (m *Manager) RemoveContext(name string) error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	// Find the doomed context and remember which cluster + user it
	// pointed at so we can decide whether they're now orphaned.
	var (
		victim      Context
		victimFound bool
		newContexts = make([]NamedContext, 0, len(config.Contexts))
	)
	for _, c := range config.Contexts {
		if c.Name == name {
			victim = c.Context
			victimFound = true
			continue
		}
		newContexts = append(newContexts, c)
	}
	if !victimFound {
		return nil // already gone
	}
	config.Contexts = newContexts

	// Cluster GC: keep it iff some surviving context still points at it.
	if victim.Cluster != "" && !clusterStillReferenced(victim.Cluster, config.Contexts) {
		filtered := make([]NamedCluster, 0, len(config.Clusters))
		for _, cl := range config.Clusters {
			if cl.Name != victim.Cluster {
				filtered = append(filtered, cl)
			}
		}
		config.Clusters = filtered
	}

	// User GC: same rule.
	if victim.User != "" && !userStillReferenced(victim.User, config.Contexts) {
		filtered := make([]NamedUser, 0, len(config.Users))
		for _, u := range config.Users {
			if u.Name != victim.User {
				filtered = append(filtered, u)
			}
		}
		config.Users = filtered
	}

	// If we just deleted the current context, clear it. Picking a
	// "next" context automatically would surprise the operator;
	// silence is a safer default and `kube-dc bootstrap context`
	// makes switching trivial.
	if config.CurrentContext == name {
		config.CurrentContext = ""
	}

	return m.Save(config)
}

func clusterStillReferenced(cluster string, contexts []NamedContext) bool {
	for _, c := range contexts {
		if c.Context.Cluster == cluster {
			return true
		}
	}
	return false
}

func userStillReferenced(user string, contexts []NamedContext) bool {
	for _, c := range contexts {
		if c.Context.User == user {
			return true
		}
	}
	return false
}

// RemoveKubeDCContexts removes all Kube-DC contexts for a server
func (m *Manager) RemoveKubeDCContexts(server string) error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	// Find clusters matching the server
	var clusterNames []string
	var newClusters []NamedCluster
	for _, c := range config.Clusters {
		if c.Cluster.Server == server && strings.HasPrefix(c.Name, "kube-dc-") {
			clusterNames = append(clusterNames, c.Name)
		} else {
			newClusters = append(newClusters, c)
		}
	}
	config.Clusters = newClusters

	// Remove users and contexts for those clusters
	var newUsers []NamedUser
	for _, u := range config.Users {
		if !strings.HasPrefix(u.Name, "kube-dc@") {
			newUsers = append(newUsers, u)
		}
	}
	config.Users = newUsers

	var newContexts []NamedContext
	for _, c := range config.Contexts {
		if !strings.HasPrefix(c.Name, "kube-dc/") {
			newContexts = append(newContexts, c)
		}
	}
	config.Contexts = newContexts

	// Reset current context if it was a Kube-DC context
	if strings.HasPrefix(config.CurrentContext, "kube-dc/") {
		if len(newContexts) > 0 {
			config.CurrentContext = newContexts[0].Name
		} else {
			config.CurrentContext = ""
		}
	}

	return m.Save(config)
}

// SetCurrentContext sets the current context
func (m *Manager) SetCurrentContext(contextName string) error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	// Verify context exists
	found := false
	for _, c := range config.Contexts {
		if c.Name == contextName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("context %s not found", contextName)
	}

	config.CurrentContext = contextName
	return m.Save(config)
}

// SetNamespace sets the namespace for the current context
func (m *Manager) SetNamespace(namespace string) error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	for i, c := range config.Contexts {
		if c.Name == config.CurrentContext {
			config.Contexts[i].Context.Namespace = namespace
			return m.Save(config)
		}
	}

	return fmt.Errorf("current context not found")
}

// ListKubeDCContexts lists all Kube-DC contexts
func (m *Manager) ListKubeDCContexts() ([]NamedContext, error) {
	config, err := m.Load()
	if err != nil {
		return nil, err
	}

	var contexts []NamedContext
	for _, c := range config.Contexts {
		if strings.HasPrefix(c.Name, "kube-dc/") {
			contexts = append(contexts, c)
		}
	}

	return contexts, nil
}
