package config

import "strings"

// pathRights are the ACL rights that let another account change where a
// path leads: add or remove a folder's entries, delete or rename the folder
// itself, or change its permissions or owner.
var pathRights = map[string]bool{
	"add_file": true, "add_subdirectory": true, "delete_child": true, "delete": true,
	"writesecurity": true, "chown": true, "write": true, "append": true,
}

// aclGrants reports whether the output of "ls -lde" shows an access control
// list that grants something it must not: with any, every "allow" entry;
// otherwise an "allow" entry with one of pathRights (folders on the way to the
// store may let others search them).
//
// An entry line is " <n>: <principal> [inherited] allow|deny <rights>"; a
// principal can contain spaces, so the line is read from its end: the last
// field is the comma-separated rights and the one before it "allow" or
// "deny". An entry that does not read that way counts as granting, and so
// does a mode marked "+" whose entries do not follow. "deny" entries take
// nothing from the owner and are accepted.
func aclGrants(lsOutput string, any bool) bool {
	marked, entries := false, false
	for _, line := range strings.Split(lsOutput, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			fields := strings.Fields(line)
			if len(fields) == 0 || !strings.HasSuffix(fields[0], ":") {
				return true // not an entry line ls is known to print
			}
			entries = true
			if len(fields) < 4 {
				return true
			}
			kind, rights := fields[len(fields)-2], fields[len(fields)-1]
			switch kind {
			case "deny":
				continue
			case "allow":
			default:
				return true
			}
			if any {
				return true
			}
			for _, right := range strings.Split(rights, ",") {
				if pathRights[right] {
					return true
				}
			}
			continue
		}
		if marked && !entries {
			return true
		}
		marked, entries = strings.HasSuffix(strings.Fields(line)[0], "+"), false
	}
	return marked && !entries
}
