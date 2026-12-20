package server

import "testing"

func TestValidContainerName(t *testing.T) {
	for name, want := range map[string]bool{
		"gitlab":        true,
		"gitlab-test":   true,
		"my_gitlab.1":   true,
		"a":             true,
		"":              false,
		"-x":            false,
		"a b":           false,
		"a;rm -rf /":    false,
		"$(id)":         false,
		"a'b":           false,
		"a\nb":          false,
		"gitlab/../etc": false,
	} {
		if got := validContainerName(name); got != want {
			t.Errorf("validContainerName(%q) = %v, want %v", name, got, want)
		}
	}
}
