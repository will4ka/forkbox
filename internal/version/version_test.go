package version

import "testing"

func TestVersion(t *testing.T) {
	if Version != "0.1.0" {
		t.Fatalf("Version = %q", Version)
	}
	if got := UserAgent(); got != "forkbox/0.1.0 sing-box" {
		t.Fatalf("UserAgent = %q", got)
	}
}
