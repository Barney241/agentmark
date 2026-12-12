package scoring

import (
	"slices"
	"strings"
	"testing"
)

func TestHostEnvironmentReplacesInheritedGoFlags(t *testing.T) {
	t.Setenv("GOFLAGS", "-trimpath")
	var goflags []string
	for _, entry := range HostEnvironment() {
		if strings.HasPrefix(entry, "GOFLAGS=") {
			goflags = append(goflags, entry)
		}
	}
	if !slices.Equal(goflags, []string{"GOFLAGS=-mod=mod"}) {
		t.Fatalf("GOFLAGS entries = %q, want only GOFLAGS=-mod=mod", goflags)
	}
}
