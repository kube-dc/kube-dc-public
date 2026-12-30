//go:build !windows && !darwin

package config

// checkNoExtendedACL has nothing to check here: on Linux a POSIX ACL entry
// for another account is limited by the ACL mask, which the group mode bits
// show, and checkOwnerOnly refuses any group bit on the store; the folders
// above it are checked for write by group or others.
func checkNoExtendedACL(string, []string) error { return nil }
