package toolchain

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseAcceptsANameWithAnOptionalMinimum(t *testing.T) {
	cases := map[string]Requirement{
		"go>=1.27":        {Tool: "go", MinVersion: "1.27"},
		" node >= 22.13 ": {Tool: "node", MinVersion: "22.13"},
		"corepack":        {Tool: "corepack"},
		"python3>=3.12.1": {Tool: "python3", MinVersion: "3.12.1"},
	}
	for spec, want := range cases {
		got, err := Parse(spec)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", spec, got, err, want)
		}
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	for _, spec := range []string{"", "Go>=1.27", "go>1.27", "go>=", "go>=latest", "go>=1.2.3.4", "go 1.27", "rm -rf /", ">=1.0", "go>=v1.27"} {
		if _, err := Parse(spec); err == nil {
			t.Errorf("Parse(%q) accepted garbage", spec)
		}
	}
}

func TestParseListRejectsATwiceListedTool(t *testing.T) {
	if _, err := ParseList([]string{"go>=1.27", "go>=1.28"}); err == nil || !strings.Contains(err.Error(), "listed twice") {
		t.Fatalf("err = %v", err)
	}
	got, err := ParseList([]string{"go>=1.27", "corepack"})
	if err != nil || !reflect.DeepEqual(Strings(got), []string{"go>=1.27", "corepack"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestMergeKeepsOneEntryPerToolWithTheHighestMinimum(t *testing.T) {
	merged := Merge(
		[]Requirement{{Tool: "git"}},
		[]Requirement{{Tool: "node", MinVersion: "22.13"}, {Tool: "go", MinVersion: "1.27"}},
		[]Requirement{{Tool: "node", MinVersion: "22.9"}, {Tool: "go", MinVersion: "1.27.2"}, {Tool: "git", MinVersion: "2.40"}},
		[]Requirement{{Tool: "node"}},
	)
	want := []string{"git>=2.40", "node>=22.13", "go>=1.27.2"}
	if got := Strings(merged); !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge = %v, want %v", got, want)
	}
}

func TestForTasksFallsBackToTheDefaultsWhenNoTaskDeclaresAny(t *testing.T) {
	if got := Strings(ForTasks([][]Requirement{nil, {}})); !reflect.DeepEqual(got, []string{"git", "go>=1.27", "node>=22.13", "corepack"}) {
		t.Fatalf("defaults = %v", got)
	}
	declared := ForTasks([][]Requirement{nil, {{Tool: "node", MinVersion: "24"}, {Tool: "pnpm"}}})
	if got := Strings(declared); !reflect.DeepEqual(got, []string{"git", "node>=24", "pnpm"}) {
		t.Fatalf("declared = %v", got)
	}
}

func TestVersionComparison(t *testing.T) {
	cases := []struct {
		have, minimum string
		ok            bool
	}{
		{"1.27.4", "1.27", true},
		{"1.27", "1.27.0", true},
		{"1.26.9", "1.27", false},
		{"22.13.0", "22.13", true},
		{"22.9.0", "22.13", false},
		{"v24.1.0", "22.13", true},
		{"2.39.5", "2", true},
	}
	for _, c := range cases {
		have, _ := ParseVersion(c.have)
		minimum, _ := ParseVersion(c.minimum)
		if got := have.AtLeast(minimum); got != c.ok {
			t.Errorf("%s >= %s = %v", c.have, c.minimum, got)
		}
	}
}

func TestVersionInReadsTheUsualOutputs(t *testing.T) {
	cases := map[string]string{
		"git version 2.39.5 (Apple Git-154)\n": "2.39.5",
		"go version go1.27.1 darwin/arm64\n":   "1.27.1",
		"v22.13.0\n":                           "22.13.0",
		"0.31.0\n":                             "0.31.0",
		"no version here":                      "",
	}
	for output, want := range cases {
		if got := VersionIn(output); got != want {
			t.Errorf("VersionIn(%q) = %q, want %q", output, got, want)
		}
	}
}

func TestHintsComeFromOneTable(t *testing.T) {
	node := HintFor(Requirement{Tool: "node", MinVersion: "22.13"})
	if node.Name != "Node.js" || node.MacOS[0].Command != "brew install node@24" || node.Wanted != "22.13 or newer" {
		t.Fatalf("node hint %+v", node)
	}
	if newer := HintFor(Requirement{Tool: "node", MinVersion: "26"}); newer.Linux[1].Command != "fnm install 26" {
		t.Fatalf("node 26 hint %+v", newer.Linux)
	}
	if path := node.MacOS[1].Command; path != `echo 'export PATH="$(brew --prefix node@24)/bin:$PATH"' >> ~/.zshrc` {
		t.Fatalf("node PATH step %q", path)
	}
	goHint := HintFor(Requirement{Tool: "go", MinVersion: "1.27"})
	if goHint.MacOS[0].Command != "brew install go" || goHint.Linux[0].Command != "curl -fLO https://go.dev/dl/go1.27.0.linux-"+DetectedArch+".tar.gz" {
		t.Fatalf("go hint %+v", goHint)
	}
	onArm := HintOn(Requirement{Tool: "go", MinVersion: "1.27.3"}, "arm64").Linux
	wantArm := []string{
		"curl -fLO https://go.dev/dl/go1.27.3.linux-arm64.tar.gz",
		"sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.27.3.linux-arm64.tar.gz",
		"echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc",
	}
	for i, want := range wantArm {
		if onArm[i].Command != want {
			t.Fatalf("go on arm64 step %d = %q", i, onArm[i].Command)
		}
	}
	if !strings.HasSuffix(onArm[3].Text, DistroCaveat) {
		t.Fatalf("go caveat missing: %+v", onArm)
	}
	if anyGo := HintFor(Requirement{Tool: "go"}); !strings.Contains(anyGo.Linux[0].Text, "go.dev/dl") || anyGo.Linux[0].Command != "" {
		t.Fatalf("unversioned go hint %+v", anyGo.Linux)
	}
	corepack := HintFor(Requirement{Tool: "corepack"})
	if corepack.MacOS[0].Command != "corepack enable" || corepack.Linux[0].Command != "corepack enable" || corepack.Linux[1].Command != "sudo corepack enable" {
		t.Fatalf("corepack hint %+v", corepack)
	}
	if unknown := HintFor(Requirement{Tool: "zig"}); unknown.Name != "zig" || !strings.Contains(unknown.Linux[0].Text, "PATH") {
		t.Fatalf("unknown hint %+v", unknown)
	}
}

func TestNixOSHintsNameTheNixpkgsPackages(t *testing.T) {
	hints := Hints([]Requirement{{Tool: "git"}, {Tool: "go", MinVersion: "1.27"}, {Tool: "node", MinVersion: "22.13"}, {Tool: "corepack"}, {Tool: "zig"}})
	packages := NixPackages(hints)
	if want := []string{"git", "go", "nodejs_24", "corepack_24"}; !reflect.DeepEqual(packages, want) {
		t.Fatalf("packages %v, want %v", packages, want)
	}
	if got := NixShellCommand(packages); got != "nix shell nixpkgs#git nixpkgs#go nixpkgs#nodejs_24 nixpkgs#corepack_24" {
		t.Fatalf("shell %q", got)
	}
	if got := NixPackageList(packages); got != "with pkgs; [ git go nodejs_24 corepack_24 ]" {
		t.Fatalf("package list %q", got)
	}
	if NixShellCommand(nil) != "" || NixPackageList(nil) != "" {
		t.Fatal("no packages must give no commands")
	}
	if steps := hints[0].For(NixOS); !strings.Contains(steps[0].Text, "nixpkgs as git") {
		t.Fatalf("git on NixOS %+v", steps)
	}
	if newer := HintFor(Requirement{Tool: "node", MinVersion: "26"}); !reflect.DeepEqual(newer.Nix, []string{"nodejs_26"}) {
		t.Fatalf("node 26 nix %v", newer.Nix)
	}
	if zig := hints[4]; zig.Nix != nil || !strings.Contains(zig.For(NixOS)[0].Text, "PATH") {
		t.Fatalf("unknown tool on NixOS %+v", zig)
	}
}

type fakeTool struct {
	path   string
	output string
}

func fakeSystem(installed map[string]fakeTool) System {
	return System{
		Platform: Linux,
		LookPath: func(name string) (string, error) {
			if tool, ok := installed[name]; ok {
				return tool.path, nil
			}
			return "", errors.New("not found")
		},
		Output: func(_ context.Context, path string, args ...string) ([]byte, error) {
			for name, tool := range installed {
				if tool.path == path {
					if name == "go" && !reflect.DeepEqual(args, []string{"version"}) {
						return nil, errors.New("go wants `go version`")
					}
					return []byte(tool.output), nil
				}
			}
			return nil, errors.New("no such binary")
		},
	}
}

func TestCheckJudgesEachToolOnAFakeMachine(t *testing.T) {
	system := fakeSystem(map[string]fakeTool{
		"git":    {"/usr/bin/git", "git version 2.43.0"},
		"go":     {"/usr/local/go/bin/go", "go version go1.26.3 linux/amd64"},
		"node":   {"/opt/node/bin/node", "v24.1.0"},
		"claude": {"/home/ada/.local/bin/claude", "2.1.0"},
	})
	results := system.Check(context.Background(), NotJoined())
	got := map[string]State{}
	for _, result := range results {
		got[result.Requirement.Tool] = result.State
	}
	want := map[string]State{"git": Found, "go": TooOld, "node": Found, "corepack": Missing}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("states = %v, want %v", got, want)
	}
	if results[1].Found != "1.26.3" || !results[1].Problem() {
		t.Fatalf("go result %+v", results[1])
	}
	if agents := system.FoundAgents(); !reflect.DeepEqual(agents, []string{"Claude Code"}) {
		t.Fatalf("agents = %v", agents)
	}
}

func TestCheckReportsAnUnreadableVersionWithoutFailing(t *testing.T) {
	system := fakeSystem(map[string]fakeTool{"node": {"/bin/node", "weird"}})
	result := system.Check(context.Background(), []Requirement{{Tool: "node", MinVersion: "22.13"}})[0]
	if result.State != VersionUnread || result.Problem() {
		t.Fatalf("result %+v", result)
	}
}
