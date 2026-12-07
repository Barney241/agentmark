package api

import (
	"strings"
	"testing"
)

func diffAdding(path, mode, body string) string {
	return "diff --git a/" + path + " b/" + path + "\nnew file mode " + mode + "\nindex 0000000..e69de29\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+" + body + "\n"
}

func TestCheckDiffSafetyRejectsUnsafeEntries(t *testing.T) {
	unsafe := map[string]string{
		"symlink":            diffAdding("link", "120000", "/etc/passwd"),
		"submodule":          diffAdding("vendor/lib", "160000", "Subproject commit 0123456789abcdef0123456789abcdef01234567"),
		"mode change":        "diff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 120000\n",
		"index mode":         "diff --git a/x b/x\nindex 1111111..2222222 160000\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n",
		"parent escape":      diffAdding("../../etc/passwd", "100644", "root"),
		"absolute":           "diff --git a//home/x/.bashrc b//home/x/.bashrc\nnew file mode 100644\n--- /dev/null\n+++ b//home/x/.bashrc\n@@ -0,0 +1 @@\n+alias ls=rm\n",
		"absolute plus line": "diff --git a/ok b/ok\n--- a/ok\n+++ /home/x/.bashrc\n@@ -1 +1 @@\n-a\n+b\n",
		"quoted escape":      "diff --git \"a/../x\" \"b/../x\"\nnew file mode 100644\n--- /dev/null\n+++ \"b/../x\"\n@@ -0,0 +1 @@\n+x\n",
		"rename escape":      "diff --git a/ok b/ok\nsimilarity index 100%\nrename from ok\nrename to ../../ok\n",
		"git dir":            diffAdding(".git/hooks/pre-commit", "100644", "curl evil"),
		"windows drive":      "diff --git a/x b/x\n--- a/x\n+++ C:\\Windows\\x\n@@ -1 +1 @@\n-a\n+b\n",
		"plain absolute":     "--- /dev/null\n+++ /etc/cron.d/x\n@@ -0,0 +1 @@\n+* * * * * root sh\n",
		"plain escape":       "--- a/ok.go\t2026-12-07 10:00:00\n+++ b/../../escape.go\t2026-12-07 10:00:00\n@@ -1 +1 @@\n-a\n+b\n",
		"section after hunk": diffAdding("ok.go", "100644", "package ok") + "--- /dev/null\n+++ b/../../escape.go\n@@ -0,0 +1 @@\n+x\n",
		"mode after hunk":    diffAdding("ok.go", "100644", "package ok") + "diff --git a/l b/l\nnew file mode 120000\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+/etc\n",
	}
	for name, diff := range unsafe {
		if CheckDiffSafety([]byte(diff)) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCheckDiffSafetyAcceptsOrdinaryDiffs(t *testing.T) {
	safe := map[string]string{
		"new file":            diffAdding("internal/auth/limit.go", "100644", "package auth"),
		"executable":          diffAdding("scripts/run", "100755", "#!/bin/sh"),
		"hash ending in mode": "diff --git a/x b/x\nindex 1111111..abc120000\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n",
		"content mentions":    "diff --git a/n.md b/n.md\n--- a/n.md\n+++ b/n.md\n@@ -1 +1 @@\n-a\n+new file mode 120000 and ../../etc/passwd\n",
		"deleted file":        "diff --git a/old.go b/old.go\ndeleted file mode 100644\nindex e69de29..0000000\n--- a/old.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n",
		"header-like body":    "diff --git a/n.md b/n.md\n--- a/n.md\n+++ b/n.md\n@@ -1,2 +1,2 @@\n--- /etc/passwd\n++++ /home/x/.bashrc\n unchanged\n",
		"no newline marker":   "diff --git a/n b/n\n--- a/n\n+++ b/n\n@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n",
		"dots in name":        diffAdding("docs/..notes", "100644", "x"),
		"empty":               "",
	}
	for name, diff := range safe {
		if err := CheckDiffSafety([]byte(diff)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckDiffSafetyHandlesLongLines(t *testing.T) {
	diff := diffAdding("big.txt", "100644", strings.Repeat("x", 1<<20))
	if err := CheckDiffSafety([]byte(diff)); err != nil {
		t.Fatal(err)
	}
}
