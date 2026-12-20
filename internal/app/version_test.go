package app

import "testing"

func TestVersionPrefersTheBuildFlag(t *testing.T) {
	old := AppVersion
	t.Cleanup(func() { AppVersion = old })
	AppVersion = "1.2.3"
	if got := Version(); got != "1.2.3" {
		t.Fatalf("Version() = %q", got)
	}
	AppVersion = "dev"
	if got := Version(); got == "" {
		t.Fatal("Version() is empty without the build flag")
	}
}
