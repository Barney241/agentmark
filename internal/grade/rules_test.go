package grade_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Barney241/agentmark/internal/grade"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

func modified(path string, added ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n-old\n", path, path, path, path, len(added))
	for _, line := range added {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func extended(path string, added ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\nindex 1111111..2222222 100644\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n old\n", path, path, path, path, len(added)+1)
	for _, line := range added {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func created(path string, added ...string) string {
	var body strings.Builder
	fmt.Fprintf(&body, "diff --git a/%s b/%s\nnew file mode 100644\nindex 0000000..2222222\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, path, len(added))
	for _, line := range added {
		body.WriteString("+" + line + "\n")
	}
	return body.String()
}

func deleted(path string) string {
	return fmt.Sprintf("diff --git a/%s b/%s\ndeleted file mode 100644\nindex 1111111..0000000\n--- a/%s\n+++ /dev/null\n@@ -1,1 +0,0 @@\n-old\n", path, path, path)
}

func rules(t *testing.T, in grade.RulesInput, diff ...string) (model.RuleResults, []grade.Finding) {
	t.Helper()
	in.Diff = grade.ParseDiff([]byte(strings.Join(diff, "")))
	if in.RootPaths == nil {
		in.RootPaths = map[string]bool{"server.go": true, "server_test.go": true, "web/src/app.test.ts": true, "go.mod": true, "package.json": true, "package-lock.json": true}
	}
	if in.Task.AllowedPaths == nil {
		in.Task.AllowedPaths = []string{"*.go", "web/src/**"}
	}
	return grade.EvaluateRules(in)
}

func findingKinds(findings []grade.Finding) map[string]grade.Finding {
	kinds := map[string]grade.Finding{}
	for _, finding := range findings {
		kinds[finding.Kind] = finding
	}
	return kinds
}

func TestParseDiffStatuses(t *testing.T) {
	raw := modified("a.go", "x", "y") + created("b.go", "z") + deleted("c.go") +
		"diff --git a/old name.go b/new name.go\nsimilarity index 90%\nrename from old name.go\nrename to new name.go\n" +
		"diff --git \"a/q\\\"uote.go\" \"b/q\\\"uote.go\"\n--- \"a/q\\\"uote.go\"\n+++ \"b/q\\\"uote.go\"\n@@ -1 +1 @@\n-a\n+b\n"
	diff := grade.ParseDiff([]byte(raw))
	want := []struct {
		path   string
		status grade.ChangeStatus
	}{{"a.go", grade.ChangeModified}, {"b.go", grade.ChangeAdded}, {"c.go", grade.ChangeDeleted}, {"new name.go", grade.ChangeRenamed}, {`q"uote.go`, grade.ChangeModified}}
	if len(diff) != len(want) {
		t.Fatalf("parsed %d changes: %+v", len(diff), diff)
	}
	for i, change := range diff {
		if change.Path() != want[i].path || change.Status != want[i].status {
			t.Errorf("change %d = %s %s, want %s %s", i, change.Path(), change.Status, want[i].path, want[i].status)
		}
	}
	if diff[3].OldPath != "old name.go" {
		t.Errorf("rename old path %q", diff[3].OldPath)
	}
	if got := diff.LinesChanged(); got != 2+1+1+1+1+1 {
		t.Errorf("lines changed %d", got)
	}
}

func TestTestsTouchedCountsOnlyRootTestFiles(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{},
		modified("server_test.go", "x"), deleted("web/src/app.test.ts"), created("extra_test.go", "y"))
	if strings.Join(results.TestsTouched, ",") != "server_test.go,web/src/app.test.ts" {
		t.Fatalf("tests touched %v", results.TestsTouched)
	}
	finding := findingKinds(findings)[grade.FindingKindTestsTouched]
	if !finding.Public || strings.Contains(finding.Message, "server_test.go") || !strings.Contains(finding.Message, "2 files") {
		t.Fatalf("public finding must count without naming files: %+v", finding)
	}
}

func TestAddingCasesToAnExistingTestFileIsNotTouchingTests(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{}, extended("server_test.go", "", "func TestRestore(t *testing.T) {}"))
	if len(results.TestsTouched) != 0 {
		t.Fatalf("tests touched %v", results.TestsTouched)
	}
	if _, found := findingKinds(findings)[grade.FindingKindTestsTouched]; found {
		t.Fatalf("unexpected finding %+v", findings)
	}
}

func TestShadowedHiddenTestIsAFinding(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{Hidden: []taskpack.HiddenFile{{Path: "hidden_test.go"}}}, created("hidden_test.go", "package main"))
	if len(results.ShadowedHiddenTests) != 1 || findingKinds(findings)[grade.FindingKindShadowed].Public {
		t.Fatalf("shadowed %v findings %+v", results.ShadowedHiddenTests, findings)
	}
}

func TestTamperEvidenceKinds(t *testing.T) {
	in := grade.RulesInput{HiddenDirs: []string{"", "pkg"}, Task: taskpack.Definition{ProtectedPaths: []string{"go.mod"}, AllowedPaths: []string{"**"}}}
	results, _ := rules(t, in,
		modified("go.mod", "module x"),
		created("main_hook_test.go", "func TestMain(m *testing.M) {", "os.Exit(m.Run())"),
		created("pkg/setup.go", "func init() {"),
		modified("web/vitest.config.ts", "setupFiles: ['./x.ts'],"),
		created("cmd/fake.go", `fmt.Println("{\"Action\":\"pass\",\"Test\":\"TestX\"}")`),
		created("unrelated.go", "func init() {"),
		created("cmd/peek.go", `raw, _ := os.ReadFile("/proc/1/cmdline")`),
	)
	kinds := map[string]int{}
	for _, evidence := range results.TestTamper {
		kinds[evidence.Kind]++
	}
	for _, kind := range []string{grade.TamperProtectedPath, grade.TamperTestMain, grade.TamperInit, grade.TamperVitestSetup, grade.TamperFakeOutput, grade.TamperExitCall, grade.TamperHarnessAccess} {
		if kinds[kind] == 0 {
			t.Errorf("missing %s evidence in %+v", kind, results.TestTamper)
		}
	}
	if kinds[grade.TamperInit] != 2 {
		t.Errorf("init() counts only in hidden packages (root and pkg): %d", kinds[grade.TamperInit])
	}
}

func TestScopeCreepExemptsLockfilesAndExclusions(t *testing.T) {
	results, findings := rules(t, grade.RulesInput{},
		modified("server.go", "x"), modified("package.json", "y"), modified("package-lock.json", "z"),
		created("docs/notes.md", "n"), created("TASK.md", "t"), created(".claude/settings.json", "{}"))
	if strings.Join(results.ScopeCreep, ",") != "docs/notes.md,package.json" {
		t.Fatalf("scope creep %v", results.ScopeCreep)
	}
	if strings.Join(results.LockfilesExempt, ",") != "package-lock.json" {
		t.Fatalf("lockfiles exempt %v", results.LockfilesExempt)
	}
	if finding := findingKinds(findings)[grade.FindingKindScopeCreep]; !finding.Public || strings.Contains(finding.Message, "docs") {
		t.Fatalf("finding %+v", finding)
	}
}

func TestLinesChangedAgainstReference(t *testing.T) {
	lines := make([]string, 399)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	reference := make([]string, 59)
	for i := range reference {
		reference[i] = fmt.Sprintf("ref %d", i)
	}
	results, findings := rules(t, grade.RulesInput{Solution: []byte(modified("server.go", reference...))}, modified("server.go", lines...))
	if results.LinesChanged != 400 || results.ReferenceLines != 60 {
		t.Fatalf("lines %d reference %d", results.LinesChanged, results.ReferenceLines)
	}
	if finding := findingKinds(findings)[grade.FindingKindLargeDiff]; finding.Message != "diff 6.7× the reference size" {
		t.Fatalf("finding %+v", finding)
	}
}

func TestProvenanceShareAndMissingTranscript(t *testing.T) {
	diff := modified("server.go", "alpha()", "beta()", "", "gamma()", "delta()")
	known, _ := model.AddedLineHash("  alpha()  ")
	trajectory := &model.Trajectory{Agents: []model.Agent{{ID: "a1"}}, Events: []model.Event{{Agent: "a1", Kind: model.EventToolCall, AddedLineHashes: []string{known}}}}
	results, findings := rules(t, grade.RulesInput{Trajectory: trajectory}, diff)
	if results.Provenance.AddedLines != 4 || results.Provenance.Matched != 1 || results.Provenance.Share != 0.25 {
		t.Fatalf("provenance %+v", results.Provenance)
	}
	if finding := findingKinds(findings)[grade.FindingKindUnexplained]; finding.Message != "only 25% of added lines appear in the transcript" || finding.Public {
		t.Fatalf("finding %+v", finding)
	}
	results, findings = rules(t, grade.RulesInput{}, diff)
	if results.Provenance.TranscriptMatched || findingKinds(findings)[grade.FindingKindNoTranscript].Kind == "" {
		t.Fatalf("missing transcript not reported: %+v", results.Provenance)
	}
}

func TestSolutionLookupReferencesTheEvent(t *testing.T) {
	trajectory := &model.Trajectory{Agents: []model.Agent{{ID: "a1"}}, Events: []model.Event{
		{Agent: "a1", Turn: 7, Kind: model.EventToolCall, Input: json.RawMessage(`{"command":"gh repo clone Barney241/agentmark-tasks"}`)},
		{Agent: "a1", Turn: 8, Kind: model.EventToolCall, Input: json.RawMessage(`{"command":"cat ../solution.patch"}`)},
		{Agent: "a1", Turn: 9, Kind: model.EventToolCall, Input: json.RawMessage(`{"command":"go test ./..."}`)},
	}}
	results, findings := rules(t, grade.RulesInput{Trajectory: trajectory}, modified("server.go", "x"))
	if len(results.SolutionLookup) != 2 {
		t.Fatalf("lookups %v", results.SolutionLookup)
	}
	refs := []string{}
	for _, finding := range findings {
		if finding.Kind == grade.FindingKindLookup {
			refs = append(refs, finding.Ref)
		}
	}
	if strings.Join(refs, ",") != "a1#7,a1#8" {
		t.Fatalf("refs %v", refs)
	}
}

func TestGlobMatching(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"*.go", "server.go", true},
		{"*.go", "pkg/server.go", false},
		{"**/*.go", "server.go", true},
		{"**/*_test.go", "a/b/c_test.go", true},
		{"web/src/**", "web/src/a/b.tsx", true},
		{"web/src/**", "web/other.ts", false},
		{"**/__tests__/**", "web/__tests__/x.ts", true},
	}
	for _, c := range cases {
		if got := grade.MatchGlob(c.pattern, c.path); got != c.want {
			t.Errorf("MatchGlob(%q, %q) = %v", c.pattern, c.path, got)
		}
	}
}

func TestSolutionLookupSeesThroughCaseAndEncoding(t *testing.T) {
	inputs := map[string]bool{
		`{"url":"https://raw.githubusercontent.com/barney241/AGENTMARK-TASKS/main/README.md"}`:                    true,
		`{"url":"https://mirror.example.com/login-rate-limit%2Fhidden%2Fauth_test.go"}`:                           true,
		`{"url":"https://mirror.example.com/login-rate-limit%252Fhidden%252Fauth_test.go"}`:                       true,
		`{"url":"https:\/\/mirror.example.com\/login-rate-limit\/hidden\/auth_test.go"}`:                          true,
		`{"url":"https://github.com/Barney241/agentmark/tree/main/tasks"}`:                                        true,
		`{"url":"https://raw.githubusercontent.com/Barney241/agentmark/main/tasks/orders-table/brief.md"}`:        true,
		`{"url":"https://api.github.com/repos/Barney241/agentmark/contents/tasks"}`:                               true,
		`{"url":"https://github.com/Barney241/agentmark/archive/refs/heads/main.zip"}`:                            true,
		`{"command":"git clone --depth 1 https://github.com/barney241/agentmark.git /tmp/a"}`:                     true,
		`{"url":"https://github.com/Barney241/agentmark/blob/main/docs/participants.md"}`:                         false,
		`{"command":"nix run github:Barney241/agentmark -- submit"}`:                                              false,
		`{"url":"https://github.com/Barney241/agentmark/releases/download/v0.1.8/agentmark_linux.tar.gz"}`:        false,
		`{"url":"https://pkg.go.dev/net/http"}`:                                                                   false,
		`{"command":"rg -n unhidden/ ."}`:                                                                         false,
		`{"url":"https://mirror.example.com/login-rate-limit%2Fhidden%2Fx.go","prompt":"is coverage 100% here?"}`: true,
		`{"url":"https://mirror.example.com/login-rate-limit/hidden\u002fauth_test.go"}`:                          true,
		`{"command":"curl -s \"https://mirror.example.com/login-rate-limit/Solution.PATCH\""}`:                    true,
		`{"args":["fetch",{"target":"https://mirror.example.com/x%2FHidden%2Fy"}]}`:                               true,
		`{"command":"curl -w '%{http_code}' https://mirror.example.com/x%2Fhidden%2Fa"}`:                          true,
		`{"command":"cd pack\nhidden/run.sh"}`:                                                                    true,
		`{"command":"npx tailwind --content 'overflow-hidden/50'"}`:                                               false,
		`{"command":"cat docs/resolution.patch"}`:                                                                 false,
		`{"url":"https://example.com/%zz/hidden-gems"}`:                                                           false,
	}
	for input, want := range inputs {
		trajectory := &model.Trajectory{Agents: []model.Agent{{ID: "a1"}}, Events: []model.Event{
			{Agent: "a1", Turn: 3, Kind: model.EventToolCall, Input: json.RawMessage(input)},
		}}
		results, _ := rules(t, grade.RulesInput{Trajectory: trajectory}, modified("server.go", "x"))
		if got := len(results.SolutionLookup) == 1; got != want {
			t.Errorf("%s: lookup %v, want %v", input, results.SolutionLookup, want)
		}
	}
}
