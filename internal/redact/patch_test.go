package redact_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/redact"
)

const (
	fixtureJWT = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhZG1pbiJ9.c2lnbmF0dXJlLWZpeHR1cmU"
	leakedJWT  = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJyZWFsIn0.cmVhbC1zZWNyZXQtdG9rZW4"
)

func patchOf(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

func TestPatchLeavesContextAndRemovedLinesAlone(t *testing.T) {
	r := mustNew(t, redact.Options{})
	patch := patchOf(
		"diff --git a/apis/trash_test.go b/apis/trash_test.go",
		"--- a/apis/trash_test.go",
		"+++ b/apis/trash_test.go",
		"@@ -1,3 +1,3 @@",
		` const admin = "`+fixtureJWT+`"`,
		`-const user = "`+fixtureJWT+`x"`,
		`+const user = "`+leakedJWT+`"`,
		" func TestTrash(t *testing.T) {}",
	)
	got := r.Patch(patch, nil)
	want := patchOf(
		"diff --git a/apis/trash_test.go b/apis/trash_test.go",
		"--- a/apis/trash_test.go",
		"+++ b/apis/trash_test.go",
		"@@ -1,3 +1,3 @@",
		` const admin = "`+fixtureJWT+`"`,
		`-const user = "`+fixtureJWT+`x"`,
		`+const user = "[REDACTED:jwt]"`,
		" func TestTrash(t *testing.T) {}",
	)
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestPatchKeepsSecretsTheStartRepoAlreadyHas(t *testing.T) {
	r := mustNew(t, redact.Options{})
	known := func(value string) bool { return value == fixtureJWT }
	patch := patchOf(
		"diff --git a/apis/new_test.go b/apis/new_test.go",
		"@@ -0,0 +1,2 @@",
		`+var reused = "`+fixtureJWT+`"`,
		`+var leaked = "`+leakedJWT+`"`,
	)
	got := r.Patch(patch, known)
	if !strings.Contains(got, `+var reused = "`+fixtureJWT+`"`) || strings.Contains(got, leakedJWT) {
		t.Fatalf("got\n%s", got)
	}
	if counts := r.Counts(); counts["jwt"] != 1 {
		t.Fatalf("counts = %v, want one jwt", counts)
	}
}

func TestPatchKeepsTheLineCountWhenAKeyBlockCollapses(t *testing.T) {
	r := mustNew(t, redact.Options{})
	patch := patchOf(
		"diff --git a/key.pem b/key.pem",
		"@@ -0,0 +1,4 @@",
		"+-----BEGIN PRIVATE KEY-----",
		"+MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7",
		"+-----END PRIVATE KEY-----",
		"+after",
	)
	got := r.Patch(patch, nil)
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) != 6 || strings.Contains(got, "MIIEvQ") || !slices.Contains(lines, "+after") {
		t.Fatalf("got\n%s", got)
	}
	for _, line := range lines[2:] {
		if !strings.HasPrefix(line, "+") {
			t.Fatalf("added line lost its marker: %q in\n%s", line, got)
		}
	}
}

func TestPatchWithoutTrailingNewline(t *testing.T) {
	r := mustNew(t, redact.Options{})
	patch := "diff --git a/a b/a\n@@ -1 +1 @@\n-old\n+token " + leakedJWT
	got := r.Patch(patch, nil)
	if got != "diff --git a/a b/a\n@@ -1 +1 @@\n-old\n+token [REDACTED:jwt]" {
		t.Fatalf("got %q", got)
	}
}
