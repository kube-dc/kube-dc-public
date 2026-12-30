package config

import "testing"

func TestACLGrants(t *testing.T) {
	for _, tc := range []struct {
		out       string
		store     bool // checked as the store (any allow) or as a folder on the way
		wantGrant bool
	}{
		{"drwx------  4 me  staff  128 Nov 28 10:00 /Users/me/.kube-dc/credentials\n-rw-------  1 me  staff  900 Nov 28 10:00 a.json\n", true, false},
		{"-rw-------@ 1 me  staff  900 Nov 28 10:00 a.json\n", true, false},
		{"drwxr-xr-x+ 40 me  staff  1280 Nov 28 10:00 /Users/me\n 0: group:everyone deny delete\n", false, false},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users/me\n 0: user:other allow list,search\n", false, false},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users/me\n 0: user:other allow list,search,delete_child\n", false, true},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users/me\n 0: group:everyone deny delete\n 1: user:other allow add_file\n", false, true},
		{"drwx------+ 4 me  staff  128 Nov 28 10:00 credentials\n 0: user:other allow list,search\n", true, true},
		{"-rw-------  1 me  staff  900 Nov 28 10:00 a.json\n 0: group:everyone allow read\n", true, true},
		{"-rw-------+ 1 me  staff  900 Nov 28 10:00 a.json\n", true, true},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users/me\ndrwx------  4 me  staff  128 Nov 28 10:00 /Users/me/.kube-dc\n", false, true},
		// Inherited entries and principals with spaces.
		{"-rw-------+ 1 me  staff  900 Nov 28 10:00 a.json\n 0: group:everyone inherited allow read\n", true, true},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users\n 0: user:John Smith inherited allow list,add_file\n", false, true},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users\n 0: group:Domain Users inherited allow list,search\n", false, false},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users\n 0: group:everyone inherited deny delete\n", false, false},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users\n 0: something unexpected\n", false, true},
		{"drwxr-xr-x+ 3 me  staff  96 Nov 28 10:00 /Users\n unexpected line\n", false, true},
	} {
		if got := aclGrants(tc.out, tc.store); got != tc.wantGrant {
			t.Errorf("aclGrants(%q, %v) = %v", tc.out, tc.store, got)
		}
	}
}
