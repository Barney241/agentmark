package taskpack

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	DockerfileName      = "Dockerfile"
	TaskImageRepository = "agentmark-task/"
	GoModCacheDep       = "gomodcache"
	vendorDir           = "vendor"
	ReasonBriefHint     = "brief contains an implementation hint"
	ReasonGoModules     = "go modules unresolvable offline"
)

var BriefHintDenylist = []string{
	"middleware", "mutex", "sync.", "map[", "token bucket", "sliding window", "fixed window", "leaky bucket",
	"n+1", "quadratic", "o(n", "hash map", "hashmap", "index by", "preload",
	"useeffect", "usememo", "usestate", "usecallback", "aria-", "role=", "tabindex", "localecompare",
	"parsefloat", "number(", "hint:", "you should use", "implement it by", "the fix is", "root cause",
}

var goRequire = regexp.MustCompile(`(?m)^\s*require\b`)

func BriefHints(brief string) []string {
	lower := strings.ToLower(brief)
	var found []string
	for _, term := range BriefHintDenylist {
		if regexp.MustCompile(`(^|[^a-z])` + regexp.QuoteMeta(term)).MatchString(lower) {
			found = append(found, term)
		}
	}
	return found
}

func (t *Task) HasDockerfile() bool {
	info, err := os.Stat(filepath.Join(t.Dir, DockerfileName))
	return err == nil && info.Mode().IsRegular()
}

func (t *Task) BuiltImageTag() string {
	return TaskImageRepository + t.ID() + ":" + ShortHash(t.ContentHash)
}

func (t *Task) GradingImage() string {
	if t.HasDockerfile() {
		return t.BuiltImageTag()
	}
	return t.Definition.Image
}

type GoModuleMode struct {
	Env     []string
	Problem string
}

func (t *Task) GoModuleMode() GoModuleMode {
	mode := GoModuleMode{Env: []string{"GOPROXY=off", "GOTOOLCHAIN=local"}}
	if !t.usesGo() {
		return mode
	}
	if t.repoHas(vendorDir) {
		mode.Env = append(mode.Env, "GOFLAGS=-mod=vendor")
		return mode
	}
	if slices.Contains(t.Definition.Deps, GoModCacheDep) {
		mode.Env = append(mode.Env, "GOMODCACHE=/deps/"+GoModCacheDep, "GOFLAGS=-mod=mod")
		return mode
	}
	if t.HasDockerfile() {
		return mode
	}
	for _, runner := range t.Definition.Runners {
		if runner.Kind != RunnerGo {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(t.Dir, RepoDir, filepath.FromSlash(cleanDir(runner.Dir)), "go.mod"))
		if err == nil && goRequire.Match(raw) {
			mode.Problem = "go.mod in " + path.Join(RepoDir, cleanDir(runner.Dir)) + " requires modules but neither vendor/ nor gomodcache is present"
		}
	}
	return mode
}

func (t *Task) usesGo() bool {
	for _, runner := range t.Definition.Runners {
		if runner.Kind == RunnerGo {
			return true
		}
	}
	return false
}

func (t *Task) repoHas(rel string) bool {
	info, err := os.Stat(filepath.Join(t.Dir, RepoDir, rel))
	return err == nil && info.IsDir()
}

func (t *Task) StaticProblems() []Problem {
	problems := append([]Problem(nil), t.Problems...)
	for _, hint := range BriefHints(t.Brief) {
		problems = append(problems, Problem{Reason: ReasonBriefHint, Detail: hint})
	}
	if mode := t.GoModuleMode(); mode.Problem != "" {
		problems = append(problems, Problem{Reason: ReasonGoModules, Detail: mode.Problem})
	}
	return problems
}
