package version

import "testing"

func TestVersion(t *testing.T) {
	if Version != "0.1.0" {
		t.Fatalf("Version = %q", Version)
	}
	if got := UserAgent(); got != "forklient/0.1.0 sing-box" {
		t.Fatalf("UserAgent = %q", got)
	}
}
