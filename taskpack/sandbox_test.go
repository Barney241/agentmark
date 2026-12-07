package taskpack_test

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/packtest"
	"github.com/Barney241/agentmark/taskpack"
)

const synthDefinition = "id = \"synth\"\ntitle = \"Synthetic\"\n\n[sandbox] # grading limits\ntmp = \"3g\"\nmemory = \"2g\"\n\n[[runner]]\nkind = \"go\"\ndir = \".\"\n"

const synthDefinitionWithoutSandbox = "id = \"synth\"\ntitle = \"Synthetic\"\n\n[[runner]]\nkind = \"go\"\ndir = \".\"\n"

func sha256Hex(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func TestContentHashIsTheSha256OfASha256sumListing(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"task.toml":                        synthDefinition,
		"brief.md":                         "Fix it.\n",
		"repo/main.go":                     "package main\n",
		"repo/web/node_modules/x/index.js": "skipped\n",
		"node_modules/y.js":                "skipped\n",
		"repo/.git/HEAD":                   "skipped\n",
		"trials/calibration.json":          "{}\n",
		"repo/trials/kept.txt":             "kept\n",
	}
	for rel, content := range files {
		packtest.Write(t, dir, rel, content)
	}
	listing := sha256Hex("Fix it.\n") + "  brief.md\n" +
		sha256Hex("package main\n") + "  repo/main.go\n" +
		sha256Hex("kept\n") + "  repo/trials/kept.txt\n" +
		sha256Hex(synthDefinitionWithoutSandbox) + "  task.toml\n"
	got, err := taskpack.ContentHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := sha256Hex(listing); got != want {
		t.Fatalf("content hash = %s, want %s", got, want)
	}
}

func TestEditingTheSandboxTableKeepsTheContentHash(t *testing.T) {
	dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
	before := load(t, dir, taskpack.Options{}).ContentHash
	packtest.Replace(t, dir, "task.toml", "[[runner]]", "[sandbox]\ntmp = \"3g\"\nmemory = \"3g\"\ncpus = 2\ntimeout_s = 600\n\n[[runner]]")
	withSandbox := load(t, dir, taskpack.Options{})
	packtest.Replace(t, dir, "task.toml", "cpus = 2", "cpus = 1.5")
	edited := load(t, dir, taskpack.Options{})
	packtest.Replace(t, dir, "task.toml", "minutes = 8", "minutes = 9")
	outside := load(t, dir, taskpack.Options{})
	if !withSandbox.Valid() || !edited.Valid() {
		t.Fatalf("problems = %v %v", withSandbox.Problems, edited.Problems)
	}
	if withSandbox.ContentHash != before || edited.ContentHash != before {
		t.Fatal("editing [sandbox] changed the content hash")
	}
	if outside.ContentHash == before {
		t.Fatal("editing a key outside [sandbox] kept the content hash")
	}
	if edited.Limits.CPUs != 1.5 {
		t.Fatalf("limits = %+v", edited.Limits)
	}
}

func TestSandboxLimits(t *testing.T) {
	cases := []struct {
		name     string
		table    string
		maximums taskpack.SandboxLimits
		want     taskpack.SandboxLimits
		reason   string
		detail   string
	}{
		{name: "omitted", want: taskpack.DefaultSandboxLimits},
		{name: "partial", table: "[sandbox]\nmemory = \"3g\"\n", want: taskpack.SandboxLimits{TmpBytes: 320 << 20, MemoryBytes: 3 << 30, CPUs: 1, TimeoutS: 300}},
		{name: "full", table: "[sandbox]\ntmp = \"3g\"\nmemory = \"4g\"\ncpus = 2.5\ntimeout_s = 600\n", want: taskpack.SandboxLimits{TmpBytes: 3 << 30, MemoryBytes: 4 << 30, CPUs: 2.5, TimeoutS: 600}},
		{name: "memory above maximum", table: "[sandbox]\nmemory = \"5g\"\n", reason: taskpack.ReasonSandboxAboveMax, detail: "memory 5g is above the server maximum 4g"},
		{name: "timeout above maximum", table: "[sandbox]\ntimeout_s = 601\n", reason: taskpack.ReasonSandboxAboveMax, detail: "timeout_s 601 is above the server maximum 600"},
		{name: "cpus above maximum", table: "[sandbox]\ncpus = 4.5\n", reason: taskpack.ReasonSandboxAboveMax, detail: "cpus 4.5 is above the server maximum 4"},
		{name: "server maximum", table: "[sandbox]\ntmp = \"2g\"\n", maximums: taskpack.SandboxLimits{TmpBytes: 1 << 30}, reason: taskpack.ReasonSandboxAboveMax, detail: "tmp 2g is above the server maximum 1g"},
		{name: "unparseable size", table: "[sandbox]\ntmp = \"lots\"\n", reason: taskpack.ReasonInvalidSandbox},
		{name: "negative cpus", table: "[sandbox]\ncpus = -1\n", reason: taskpack.ReasonInvalidSandbox},
		{name: "nan cpus", table: "[sandbox]\ncpus = nan\n", reason: taskpack.ReasonInvalidSandbox, detail: "cpus NaN must be a positive number"},
		{name: "infinite cpus", table: "[sandbox]\ncpus = inf\n", reason: taskpack.ReasonInvalidSandbox, detail: "cpus +Inf must be a positive number"},
		{name: "size that overflows", table: "[sandbox]\nmemory = \"17179869185g\"\n", reason: taskpack.ReasonInvalidSandbox, detail: "memory: size \"17179869185g\" is too large"},
		{name: "unknown key", table: "[sandbox]\nmemroy = \"2g\"\n", reason: taskpack.ReasonInvalidSandbox, detail: "unknown key sandbox.memroy"},
		{name: "dotted keys", table: "sandbox.tmp = \"1g\"\n", reason: taskpack.ReasonSandboxNotATable},
		{name: "inline table", table: "sandbox = { tmp = \"1g\" }\n", reason: taskpack.ReasonSandboxNotATable},
		{name: "subtable", table: "[sandbox]\ntmp = \"1g\"\n[sandbox.extra]\nx = 1\n", reason: taskpack.ReasonSandboxNotATable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := packtest.CopyExample(t, t.TempDir(), "hello-api")
			if strings.HasPrefix(tc.table, "[") {
				packtest.Replace(t, dir, "task.toml", "[[runner]]", tc.table+"\n[[runner]]")
			} else if tc.table != "" {
				packtest.Replace(t, dir, "task.toml", "id = \"hello-api\"\n", "id = \"hello-api\"\n"+tc.table)
			}
			task := load(t, dir, taskpack.Options{SandboxMaximums: tc.maximums})
			if tc.reason == "" {
				if !task.Valid() || task.Limits != tc.want {
					t.Fatalf("limits = %+v problems = %v", task.Limits, task.Problems)
				}
				return
			}
			if !slices.Contains(reasons(task), tc.reason) {
				t.Fatalf("reasons = %v, want %q", reasons(task), tc.reason)
			}
			if tc.detail != "" && !slices.ContainsFunc(task.Problems, func(p taskpack.Problem) bool { return p.Detail == tc.detail }) {
				t.Fatalf("problems = %v, want detail %q", task.Problems, tc.detail)
			}
		})
	}
}

func TestSizes(t *testing.T) {
	for text, want := range map[string]int64{"512m": 512 << 20, "3g": 3 << 30, "64K": 64 << 10} {
		got, err := taskpack.ParseSize(text)
		if err != nil || got != want || taskpack.FormatSize(got) != strings.ToLower(text) {
			t.Fatalf("%s: got %d %v %s", text, got, err, taskpack.FormatSize(got))
		}
	}
	for _, bad := range []string{"", "3", "1.5g", "0g", "-1g", "3gb", "17179869185g", "9007199254740992k", "99999999999999999999m"} {
		if _, err := taskpack.ParseSize(bad); err == nil {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestSandboxTableRemovalKeepsEveryOtherByte(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"table at the end":      {in: "id = \"x\"\n\n[sandbox]\nmemory = \"3g\"\n", want: "id = \"x\"\n\n"},
		"commented header":      {in: "id = \"x\"\n[sandbox]  # x\ncpus = 2\n[[runner]]\nkind = \"go\"\n", want: "id = \"x\"\n[[runner]]\nkind = \"go\"\n"},
		"indented header":       {in: "  [sandbox]\ntmp = \"3g\"\n  [source]\nrepo = \"r\"", want: "  [source]\nrepo = \"r\""},
		"crlf lines":            {in: "id = \"x\"\r\n[sandbox]\r\ntmp = \"3g\"\r\n[[runner]]\r\n", want: "id = \"x\"\r\n[[runner]]\r\n"},
		"no newline at the end": {in: "id = \"x\"\n[sandbox]\ntmp = \"3g\"", want: "id = \"x\"\n"},
		"other tables stay":     {in: "[source]\nrepo = \"r\"\n[sandbox.extra]\nx = 1\n", want: "[source]\nrepo = \"r\"\n[sandbox.extra]\nx = 1\n"},
		"two sandbox tables":    {in: "[sandbox]\na = 1\n[[runner]]\nk = 1\n[sandbox]\nb = 2\n", want: "[[runner]]\nk = 1\n"},
		"no sandbox":            {in: "id = \"x\"\n", want: "id = \"x\"\n"},
	}
	for name, tc := range cases {
		if got := string(taskpack.WithoutSandboxTable([]byte(tc.in))); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestContentHashWithTheSandboxTableLast(t *testing.T) {
	dir := t.TempDir()
	packtest.Write(t, dir, "task.toml", "id = \"synth\"\n\n[sandbox]  # x\ntmp = \"3g\"\n")
	got, err := taskpack.ContentHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	listing := sha256Hex("id = \"synth\"\n\n") + "  task.toml\n"
	if want := sha256Hex(listing); got != want {
		t.Fatalf("content hash = %s, want %s", got, want)
	}
}
