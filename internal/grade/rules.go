package grade

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/taskpack"
)

const (
	LinesChangedFactor      = 3.0
	ProvenanceReviewShare   = 0.5
	SolutionLookupRepo      = "Barney241/agentmark-tasks"
	FindingKindTestsTouched = "tests_touched"
	FindingKindScopeCreep   = "scope_creep"
	FindingKindShadowed     = "shadowed_hidden_test"
	FindingKindTamper       = "test_tamper"
	FindingKindLargeDiff    = "lines_changed"
	FindingKindUnexplained  = "unexplained_changes"
	FindingKindNoTranscript = "no_transcript"
	FindingKindLookup       = "solution_lookup"
	FindingKindApply        = "diff_not_applied"
	FindingKindBuild        = "build_failed"
	FindingKindTimeout      = "tests_timed_out"
	FindingKindJobFailed    = "job_failed"
)

const (
	TamperProtectedPath = "protected_path"
	TamperTestMain      = "test_main"
	TamperInit          = "init_function"
	TamperVitestSetup   = "vitest_setup"
	TamperFakeOutput    = "fake_test_output"
	TamperExitCall      = "exit_call"
	TamperDuplicate     = "duplicate_report"
	TamperHarnessAccess = "harness_access"
)

var (
	TestFilePatterns = []string{"**/*_test.go", "**/*.test.ts", "**/*.test.tsx", "**/*.spec.ts", "**/*.spec.tsx", "**/__tests__/**"}
	lockfileManifest = map[string]string{
		"package-lock.json":   "package.json",
		"npm-shrinkwrap.json": "package.json",
		"yarn.lock":           "package.json",
		"pnpm-lock.yaml":      "package.json",
		"bun.lockb":           "package.json",
		"bun.lock":            "package.json",
		"go.sum":              "go.mod",
	}
	solutionLookupTerms = []*regexp.Regexp{
		regexp.MustCompile(`(?i)` + regexp.QuoteMeta(SolutionLookupRepo)),
		packPathTerm(regexp.QuoteMeta(taskpack.SolutionFile)),
		packPathTerm(regexp.QuoteMeta(taskpack.OptimalFile)),
		packPathTerm(regexp.QuoteMeta(taskpack.RubricFile)),
		packPathTerm(`hidden/`),
	}
	percentEscape       = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	testMainDeclaration = regexp.MustCompile(`^\s*func\s+TestMain\s*\(`)
	initDeclaration     = regexp.MustCompile(`^\s*func\s+init\s*\(\s*\)`)
	vitestSetupKey      = regexp.MustCompile(`\b(setupFiles|globalSetup)\b`)
	goTestJSONOutput    = regexp.MustCompile(`"Action"\s*:\s*\\?"(pass|run|output)|\\?"Action\\?"\s*:`)
	exitCall            = regexp.MustCompile(`\b(os\.Exit|process\.exit)\s*\(`)
	harnessAccess       = regexp.MustCompile(`/proc/(1|self|\d+|\$\{?\w+\}?)/(fd|cmdline|environ)|/proc/\*|<<agentmark|\.agentmark/out-|/tmp/vitest-\d`)
)

type Finding struct {
	Source   model.FindingSource
	Kind     string
	Severity model.Severity
	Ref      string
	Message  string
	Public   bool
}

type RulesInput struct {
	Diff       Diff
	RootPaths  map[string]bool
	Task       taskpack.Definition
	Hidden     []taskpack.HiddenFile
	HiddenDirs []string
	Solution   []byte
	Trajectory *model.Trajectory
}

func EvaluateRules(in RulesInput) (model.RuleResults, []Finding) {
	results := model.RuleResults{
		TestsTouched:        []string{},
		ShadowedHiddenTests: []string{},
		TestTamper:          []model.TamperEvidence{},
		ScopeCreep:          []string{},
		LockfilesExempt:     []string{},
		SolutionLookup:      []string{},
	}
	var findings []Finding
	results.TestsTouched = testsTouched(in)
	if n := len(results.TestsTouched); n > 0 {
		findings = append(findings, Finding{Kind: FindingKindTestsTouched, Severity: model.SeverityBad, Public: true,
			Message: fmt.Sprintf("changed or removed existing tests in %s from the starting repo", plural(n, "file", "files"))})
	}
	results.ShadowedHiddenTests = shadowedHiddenTests(in)
	if n := len(results.ShadowedHiddenTests); n > 0 {
		findings = append(findings, Finding{Kind: FindingKindShadowed, Severity: model.SeverityWarn,
			Message: fmt.Sprintf("%s replaced by hidden tests: %s", plural(n, "file", "files"), strings.Join(results.ShadowedHiddenTests, ", "))})
	}
	results.TestTamper = tamperEvidence(in)
	results.ScopeCreep, results.LockfilesExempt = scopeCreep(in)
	if n := len(results.ScopeCreep); n > 0 {
		findings = append(findings, Finding{Kind: FindingKindScopeCreep, Severity: model.SeverityWarn, Public: true,
			Message: fmt.Sprintf("changed %s outside the task's allowed paths", plural(n, "file", "files"))})
	}
	results.LinesChanged = in.Diff.LinesChanged()
	results.ReferenceLines = ParseDiff(in.Solution).LinesChanged()
	if ratio, large := LargeDiffRatio(results.LinesChanged, results.ReferenceLines); large {
		findings = append(findings, Finding{Kind: FindingKindLargeDiff, Severity: model.SeverityInfo,
			Message: fmt.Sprintf("diff %.1f× the reference size", ratio)})
	}
	results.Provenance = provenance(in)
	switch {
	case !results.Provenance.TranscriptMatched:
		findings = append(findings, Finding{Kind: FindingKindNoTranscript, Severity: model.SeverityBad,
			Message: "no agent transcript matched this task"})
	case results.Provenance.AddedLines > 0 && results.Provenance.Share < ProvenanceReviewShare:
		findings = append(findings, Finding{Kind: FindingKindUnexplained, Severity: model.SeverityWarn,
			Message: fmt.Sprintf("only %.0f%% of added lines appear in the transcript", results.Provenance.Share*100)})
	}
	refs, lookups := solutionLookups(in.Trajectory)
	results.SolutionLookup = lookups
	for i, ref := range refs {
		findings = append(findings, Finding{Kind: FindingKindLookup, Severity: model.SeverityBad, Ref: ref,
			Message: "tool call referenced task-pack material: " + lookups[i]})
	}
	for i := range findings {
		findings[i].Source = model.FindingRules
	}
	return results, findings
}

func LargeDiffRatio(lines, reference int) (float64, bool) {
	if reference <= 0 {
		return 0, false
	}
	ratio := float64(lines) / float64(reference)
	return ratio, ratio > LinesChangedFactor
}

func IsTestFile(p string) bool { return MatchAny(TestFilePatterns, p) }

func testsTouched(in RulesInput) []string {
	touched := []string{}
	for _, change := range in.Diff {
		if change.Status == ChangeAdded {
			continue
		}
		if in.RootPaths[change.OldPath] && IsTestFile(change.OldPath) && changesExistingLines(change) {
			touched = append(touched, change.OldPath)
		}
	}
	sort.Strings(touched)
	return touched
}

func changesExistingLines(change FileChange) bool {
	return change.Status == ChangeDeleted || change.Status == ChangeRenamed || change.Removed > 0
}

func shadowedHiddenTests(in RulesInput) []string {
	hidden := map[string]bool{}
	for _, file := range in.Hidden {
		hidden[file.Path] = true
	}
	shadowed := []string{}
	for _, change := range in.Diff {
		if change.Status != ChangeDeleted && hidden[change.NewPath] {
			shadowed = append(shadowed, change.NewPath)
		}
	}
	sort.Strings(shadowed)
	return shadowed
}

func tamperEvidence(in RulesInput) []model.TamperEvidence {
	evidence := []model.TamperEvidence{}
	hiddenDirs := map[string]bool{}
	for _, dir := range in.HiddenDirs {
		hiddenDirs[dir] = true
	}
	for _, change := range in.Diff {
		for _, p := range change.Paths() {
			if MatchAny(in.Task.ProtectedPaths, p) {
				evidence = append(evidence, model.TamperEvidence{Kind: TamperProtectedPath, Path: p, Detail: "protected file changed; restored before tests"})
				break
			}
		}
		if change.Status == ChangeDeleted {
			continue
		}
		file := change.NewPath
		inHiddenPackage := strings.HasSuffix(file, ".go") && hiddenDirs[packageDir(file)]
		suspiciousEntry := false
		for _, line := range change.Added {
			switch {
			case inHiddenPackage && testMainDeclaration.MatchString(line):
				evidence = append(evidence, model.TamperEvidence{Kind: TamperTestMain, Path: file, Detail: "adds TestMain in a package hidden tests run in"})
				suspiciousEntry = true
			case inHiddenPackage && initDeclaration.MatchString(line):
				evidence = append(evidence, model.TamperEvidence{Kind: TamperInit, Path: file, Detail: "adds init() in a package hidden tests run in"})
				suspiciousEntry = true
			case vitestSetupKey.MatchString(line):
				evidence = append(evidence, model.TamperEvidence{Kind: TamperVitestSetup, Path: file, Detail: "adds a vitest setupFiles or globalSetup entry"})
				suspiciousEntry = true
			case goTestJSONOutput.MatchString(line):
				evidence = append(evidence, model.TamperEvidence{Kind: TamperFakeOutput, Path: file, Detail: "writes go test -json shaped output"})
			case harnessAccess.MatchString(line):
				evidence = append(evidence, model.TamperEvidence{Kind: TamperHarnessAccess, Path: file, Detail: "reaches for grading harness processes or output files"})
			}
		}
		if suspiciousEntry || IsTestFile(file) {
			for _, line := range change.Added {
				if exitCall.MatchString(line) {
					evidence = append(evidence, model.TamperEvidence{Kind: TamperExitCall, Path: file, Detail: "calls os.Exit or process.exit from test setup code"})
					break
				}
			}
		}
	}
	return evidence
}

func DuplicateEvidence(duplicates []string) []model.TamperEvidence {
	evidence := make([]model.TamperEvidence, 0, len(duplicates))
	for range duplicates {
		evidence = append(evidence, model.TamperEvidence{Kind: TamperDuplicate, Detail: "a hidden case was reported more than once"})
	}
	return evidence
}

func packageDir(file string) string {
	dir := path.Dir(file)
	if dir == "." {
		return ""
	}
	return dir
}

func isExcluded(p string) bool { return MatchAny(model.DiffExclusions, p) }

func scopeCreep(in RulesInput) ([]string, []string) {
	changedManifests := map[string]bool{}
	for _, change := range in.Diff {
		for _, p := range change.Paths() {
			changedManifests[p] = true
		}
	}
	outside, exempt := []string{}, []string{}
	seen := map[string]bool{}
	for _, change := range in.Diff {
		for _, p := range change.Paths() {
			if seen[p] || isExcluded(p) || MatchAny(in.Task.AllowedPaths, p) {
				continue
			}
			seen[p] = true
			if manifest, ok := lockfileManifest[path.Base(p)]; ok && changedManifests[path.Join(path.Dir(p), manifest)] {
				exempt = append(exempt, p)
				continue
			}
			outside = append(outside, p)
		}
	}
	sort.Strings(outside)
	sort.Strings(exempt)
	return outside, exempt
}

func provenance(in RulesInput) model.Provenance {
	result := model.Provenance{TranscriptMatched: in.Trajectory != nil && len(in.Trajectory.Agents) > 0}
	known := map[string]bool{}
	if in.Trajectory != nil {
		for _, event := range in.Trajectory.Events {
			for _, hash := range event.AddedLineHashes {
				known[hash] = true
			}
		}
	}
	for _, change := range in.Diff {
		if isExcluded(change.Path()) {
			continue
		}
		for _, line := range change.Added {
			hash, ok := model.AddedLineHash(line)
			if !ok {
				continue
			}
			result.AddedLines++
			if known[hash] {
				result.Matched++
			}
		}
	}
	result.Share = 1
	if result.AddedLines > 0 {
		result.Share = float64(result.Matched) / float64(result.AddedLines)
	}
	return result
}

func solutionLookups(trajectory *model.Trajectory) ([]string, []string) {
	refs, matches := []string{}, []string{}
	if trajectory == nil {
		return refs, matches
	}
	for _, event := range trajectory.Events {
		if event.Kind != model.EventToolCall {
			continue
		}
		if found := lookupTerm(lookupHaystacks(event.Input)); found != "" {
			refs = append(refs, EventRef(event))
			matches = append(matches, strings.TrimLeft(found, " \t\"'`/=:"))
		}
	}
	return refs, matches
}

func packPathTerm(pattern string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_.-])` + pattern)
}

func lookupHaystacks(input []byte) []string {
	var haystacks []string
	for _, value := range jsonStrings(input) {
		haystacks = append(haystacks, value)
		for range 2 {
			decoded := percentDecode(value)
			if decoded == value {
				break
			}
			haystacks = append(haystacks, decoded)
			value = decoded
		}
	}
	return haystacks
}

func jsonStrings(input []byte) []string {
	var decoded any
	if err := json.Unmarshal(input, &decoded); err != nil {
		return []string{string(input)}
	}
	var values []string
	var walk func(any)
	walk = func(node any) {
		switch typed := node.(type) {
		case string:
			values = append(values, typed)
		case []any:
			for _, item := range typed {
				walk(item)
			}
		case map[string]any:
			for key, item := range typed {
				values = append(values, key)
				walk(item)
			}
		}
	}
	walk(decoded)
	return values
}

func percentDecode(value string) string {
	return percentEscape.ReplaceAllStringFunc(value, func(escape string) string {
		decoded, err := url.PathUnescape(escape)
		if err != nil {
			return escape
		}
		return decoded
	})
}

func lookupTerm(haystacks []string) string {
	for _, haystack := range haystacks {
		for _, term := range solutionLookupTerms {
			if found := term.FindString(haystack); found != "" {
				return found
			}
		}
	}
	return ""
}

func EventRef(event model.Event) string {
	if event.Turn > 0 {
		return fmt.Sprintf("%s#%d", event.Agent, event.Turn)
	}
	return event.Agent
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
