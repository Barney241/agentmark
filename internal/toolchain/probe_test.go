package toolchain

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVersionProbesNeverPickUpAGoToolchainFromTheWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script probe")
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "go.mod"), []byte("module x\n\ngo 1.99\ntoolchain go1.99.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("GOTOOLCHAIN", "auto")
	probe := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(probe, []byte("#!/bin/sh\necho \"$GOTOOLCHAIN $(pwd)\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	output, err := commandOutput(context.Background(), probe)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(output))
	if len(fields) != 2 || fields[0] != "local" {
		t.Fatalf("probe saw %q", output)
	}
	if dir, _ := filepath.EvalSymlinks(fields[1]); dir == project {
		t.Fatalf("probe ran in the working directory %s", dir)
	}
}
