package registry

import (
	"testing"
	"time"

	"github.com/Barney241/agentmark/tasks/internal/scoring"
)

func TestSandboxDefaultsWhenTableOmitted(t *testing.T) {
	document, err := ParseTOML(manifestWithoutSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := document.Table("sandbox"); ok {
		t.Fatal("manifest without [sandbox] reported a sandbox table")
	}
	if scoring.DefaultLimits != (scoring.Limits{Tmp: "320m", Memory: "1g", CPUs: 1, Pids: 256, Timeout: 300 * time.Second}) {
		t.Errorf("defaults drifted from §13: %+v", scoring.DefaultLimits)
	}
}

func TestSandboxOverridesOnlyGivenKeys(t *testing.T) {
	document, err := ParseTOML("[sandbox]\ntmp = \"2g\"\ncpus = 2\n")
	if err != nil {
		t.Fatal(err)
	}
	table, _ := document.Table("sandbox")
	got := sandboxLimits(table)
	want := scoring.Limits{Tmp: "2g", Memory: "1g", CPUs: 2, Pids: 256, Timeout: 300 * time.Second}
	if got != want {
		t.Errorf("sandboxLimits = %+v, want %+v", got, want)
	}
}

func TestSandboxSizeLimits(t *testing.T) {
	cases := []struct {
		size  string
		maxMB int
		valid bool
	}{
		{"320m", maxSandboxTmpMB, true},
		{"3g", maxSandboxTmpMB, true},
		{"3073m", maxSandboxTmpMB, false},
		{"4g", maxSandboxTmpMB, false},
		{"4g", maxSandboxMemoryMB, true},
		{"5g", maxSandboxMemoryMB, false},
		{"0m", maxSandboxMemoryMB, false},
		{"1.5g", maxSandboxMemoryMB, false},
		{"512", maxSandboxMemoryMB, false},
		{"", maxSandboxMemoryMB, false},
	}
	for _, c := range cases {
		if got := validSize(c.size, c.maxMB); got != c.valid {
			t.Errorf("validSize(%q, %d) = %v, want %v", c.size, c.maxMB, got, c.valid)
		}
	}
}

func TestSandboxManifestForms(t *testing.T) {
	cases := map[string]bool{
		manifestWithoutSandbox:                                   true,
		"id = \"demo\"\n\n[sandbox]\ntmp = \"1g\"\ncpus = 2\n":   true,
		"id = \"demo\"\n\n[sandbox] # limits\ntimeout_s = 600\n": true,
		"id = \"demo\"\n\n[ sandbox ]\ntmp = \"1g\"\n":           false,
		"id = \"demo\"\nsandbox.tmp = \"1g\"\n":                  false,
		"id = \"demo\"\n\n[sandbox]\ndisk = \"1g\"\n":            false,
		"id = \"demo\"\n\n[sandbox]\ncpus = \"2\"\n":             false,
		"id = \"demo\"\n\n[sandbox]\ntmp = 1024\n":               false,
	}
	for manifest, valid := range cases {
		err := sandboxManifestError([]byte(manifest))
		if (err == nil) != valid {
			t.Errorf("sandboxManifestError(%q) = %v, want valid=%v", manifest, err, valid)
		}
	}
}
