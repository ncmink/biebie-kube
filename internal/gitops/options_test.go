package gitops

import "testing"

func TestOnlyAFullMatchingCommitIsAPinnedRevision(t *testing.T) {
	sha := "abcdef0123456789abcdef0123456789abcdef01"
	cases := []struct {
		requested string
		want      bool
	}{
		{sha, true},
		{"ABCDEF0123456789ABCDEF0123456789ABCDEF01", true},
		{"abcdef0", false},
		{"main", false},
		{"v1.2.3", false},
		{"HEAD", false},
		{"0000000000000000000000000000000000000000", false},
	}
	for _, tc := range cases {
		if got := revisionPinned(tc.requested, sha); got != tc.want {
			t.Fatalf("revisionPinned(%q) = %v, want %v", tc.requested, got, tc.want)
		}
	}
}
