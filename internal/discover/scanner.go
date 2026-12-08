package discover

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
)

const (
	TranscriptDirsEnv = "AGENTMARK_TRANSCRIPT_DIRS"
	gitTimeout        = 10 * time.Second
	maxExtraWalkDepth = 8
	WindowLead        = 10 * time.Minute
)

type Scanner struct {
	Getenv    func(string) string
	Home      string
	RepoRoots func(ctx context.Context, cwd string) []string
	mu        sync.Mutex
	roots     map[string][]string
}

func NewScanner() *Scanner {
	home, _ := os.UserHomeDir()
	return &Scanner{Getenv: os.Getenv, Home: home, RepoRoots: GitRootCommits}
}

func GitRootCommits(ctx context.Context, cwd string) []string {
	if info, err := os.Stat(cwd); err != nil || !info.IsDir() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", cwd, "rev-list", "--max-parents=0", "--all").Output()
	if err != nil {
		return nil
	}
	return strings.Fields(string(out))
}

func (s *Scanner) rootsOf(ctx context.Context, cwd string) []string {
	s.mu.Lock()
	if s.roots == nil {
		s.roots = map[string][]string{}
	}
	cached, ok := s.roots[cwd]
	s.mu.Unlock()
	if ok {
		return cached
	}
	roots := s.RepoRoots(ctx, cwd)
	s.mu.Lock()
	s.roots[cwd] = roots
	s.mu.Unlock()
	return roots
}

type candidate struct {
	path     string
	provider string
}

func (s *Scanner) env(key string) string {
	if s.Getenv == nil {
		return ""
	}
	return s.Getenv(key)
}

type Root struct {
	Provider string
	Dir      string
}

func (s *Scanner) Roots(extra []string) []Root {
	var roots []Root
	for _, dir := range s.profileDirs("CLAUDE_CONFIG_DIR", ".claude", "projects") {
		roots = append(roots, Root{Provider: transcript.ProviderClaude, Dir: dir})
	}
	for _, dir := range s.profileDirs("CODEX_HOME", ".codex", "sessions") {
		roots = append(roots, Root{Provider: transcript.ProviderCodex, Dir: dir})
	}
	roots = append(roots, Root{Provider: transcript.ProviderCursor, Dir: filepath.Join(s.Home, ".cursor")})
	extra = slices.Clone(extra)
	extra = append(extra, filepath.SplitList(s.env(TranscriptDirsEnv))...)
	for _, dir := range extra {
		if dir != "" {
			roots = append(roots, Root{Dir: dir})
		}
	}
	return uniqueRoots(roots)
}

func (s *Scanner) profileDirs(envKey, name, marker string) []string {
	var dirs []string
	if configured := s.env(envKey); configured != "" {
		dirs = append(dirs, configured)
	}
	entries, _ := os.ReadDir(s.Home)
	for _, entry := range entries {
		if entry.Name() != name && !strings.HasPrefix(entry.Name(), name+"-") {
			continue
		}
		dir := filepath.Join(s.Home, entry.Name())
		if isDir(filepath.Join(dir, marker)) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func uniqueRoots(roots []Root) []Root {
	seen := map[string]bool{}
	var unique []Root
	for _, root := range roots {
		abs := absolute(root.Dir)
		key := root.Provider + "\x00" + resolved(abs)
		if !seen[key] {
			seen[key] = true
			unique = append(unique, Root{Provider: root.Provider, Dir: abs})
		}
	}
	return unique
}

func absolute(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func resolved(abs string) string {
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func (s *Scanner) Present(extra []string) []string {
	var dirs []string
	for _, root := range s.Roots(extra) {
		if isDir(root.Dir) && !slices.Contains(dirs, root.Dir) {
			dirs = append(dirs, root.Dir)
		}
	}
	return dirs
}

func (s *Scanner) Describe(dirs []string) string {
	shown := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if rel, err := filepath.Rel(s.Home, dir); s.Home != "" && err == nil && !strings.HasPrefix(rel, "..") {
			dir = filepath.Join("~", rel)
		}
		shown = append(shown, dir)
	}
	return strings.Join(shown, ", ")
}

func (s *Scanner) candidates(q Query) []candidate {
	start, end := q.window()
	var found []candidate
	for _, root := range s.Roots(q.ExtraRoots) {
		switch root.Provider {
		case transcript.ProviderClaude:
			found = append(found, claudeFiles(root.Dir)...)
		case transcript.ProviderCodex:
			found = append(found, codexFiles(root.Dir, start, end)...)
		case transcript.ProviderCursor:
			found = append(found, cursorFiles(root.Dir)...)
		default:
			found = append(found, extraFiles(root.Dir, start, end)...)
		}
	}
	seen := map[string]bool{}
	unique := found[:0]
	for _, c := range found {
		abs := absolute(c.path)
		if key := resolved(abs); !seen[key] {
			seen[key] = true
			unique = append(unique, candidate{path: abs, provider: c.provider})
		}
	}
	return unique
}

func claudeFiles(root string) []candidate {
	var found []candidate
	for _, pattern := range []string{"projects/*/*.jsonl", "projects/*/*/subagents/agent-*.jsonl"} {
		matches, _ := filepath.Glob(filepath.Join(root, pattern))
		for _, path := range matches {
			found = append(found, candidate{path: path, provider: transcript.ProviderClaude})
		}
	}
	return found
}

func codexFiles(root string, start, end time.Time) []candidate {
	var found []candidate
	days := map[string]bool{}
	for _, location := range []*time.Location{time.UTC, time.Local} {
		first := start.In(location)
		day := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, location)
		for ; !day.After(end.In(location)); day = day.AddDate(0, 0, 1) {
			days[day.Format("2006/01/02")] = true
		}
	}
	for day := range days {
		matches, _ := filepath.Glob(filepath.Join(root, "sessions", filepath.FromSlash(day), "rollout-*.jsonl"))
		for _, path := range matches {
			found = append(found, candidate{path: path, provider: transcript.ProviderCodex})
		}
	}
	return found
}

func cursorFiles(root string) []candidate {
	matches, _ := filepath.Glob(filepath.Join(root, "projects", "*", "agent-transcripts", "*"))
	var found []candidate
	for _, path := range matches {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			found = append(found, candidate{path: path, provider: transcript.ProviderCursor})
		}
	}
	return found
}

func extraFiles(dir string, start, end time.Time) []candidate {
	if isDir(filepath.Join(dir, "projects")) || isDir(filepath.Join(dir, "sessions")) {
		found := claudeFiles(dir)
		found = append(found, codexFiles(dir, start, end)...)
		return append(found, cursorFiles(dir)...)
	}
	var found []candidate
	base := strings.Count(filepath.Clean(dir), string(filepath.Separator))
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if strings.Count(path, string(filepath.Separator))-base > maxExtraWalkDepth {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".jsonl", ".json", ".txt", ".md":
			if !strings.HasSuffix(path, ".meta.json") {
				found = append(found, candidate{path: path})
			}
		}
		return nil
	})
	return found
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func WindowFor(startedAt, now time.Time) (time.Time, time.Time) {
	return startedAt.Add(-WindowLead), now
}

func (q Query) window() (time.Time, time.Time) {
	end := q.WindowEnd
	if end.IsZero() {
		end = time.Now()
	}
	return q.WindowStart, end
}

type scanned struct {
	candidate candidate
	session   *transcript.Session
	methods   map[string]model.MatchMethod
}

func (s *Scanner) Find(ctx context.Context, q Query) ([]Match, error) {
	all, err := s.scan(ctx, q)
	if err != nil {
		return nil, err
	}
	target := q.target().ID
	var matches []Match
	for _, item := range oneCopyPerSession(matchingTask(all, target)) {
		method := item.methods[target]
		tasks := make([]string, 0, len(item.methods))
		for id := range item.methods {
			tasks = append(tasks, id)
		}
		sort.Strings(tasks)
		matches = append(matches, Match{
			Path:      item.candidate.path,
			Provider:  item.session.Provider,
			SessionID: item.session.SessionID,
			Parent:    item.session.ParentSession,
			Method:    method,
			Subagent:  item.session.Subagent,
			Tasks:     tasks,
			Session:   item.session,
		})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].Path < matches[j].Path })
	return matches, nil
}

func (s *Scanner) scan(ctx context.Context, q Query) ([]*scanned, error) {
	start, end := q.window()
	var items []*scanned
	for _, c := range s.candidates(q) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := os.Stat(c.path)
		if err != nil || (!start.IsZero() && info.ModTime().Before(start)) {
			continue
		}
		session, err := transcript.ParseFile(c.path)
		if err != nil || !session.Overlaps(start, end) {
			continue
		}
		items = append(items, &scanned{candidate: c, session: session, methods: map[string]model.MatchMethod{}})
	}
	tasks := q.tasks()
	for _, item := range items {
		for _, task := range tasks {
			if method, ok := s.directMatch(ctx, item.session, task); ok {
				item.methods[task.ID] = method
			}
		}
	}
	linkParents(items, tasks)
	return items, nil
}

func matchingTask(items []*scanned, taskID string) []*scanned {
	var matching []*scanned
	for _, item := range items {
		if _, ok := item.methods[taskID]; ok {
			matching = append(matching, item)
		}
	}
	return matching
}

func oneCopyPerSession(items []*scanned) []*scanned {
	kept := map[string]int{}
	var unique []*scanned
	for _, item := range items {
		key, ok := sessionKey(item.session)
		if !ok {
			unique = append(unique, item)
			continue
		}
		index, seen := kept[key]
		if !seen {
			kept[key] = len(unique)
			unique = append(unique, item)
			continue
		}
		if moreComplete(item.session, unique[index].session) {
			unique[index] = item
		}
	}
	return unique
}

func sessionKey(session *transcript.Session) (string, bool) {
	if session.SessionID == "" {
		return "", false
	}
	key := session.Provider + "\x00" + session.SessionID
	if session.Subagent {
		if session.AgentID == "" {
			return "", false
		}
		key += "\x00" + session.AgentID
	}
	return key, true
}

func moreComplete(candidate, current *transcript.Session) bool {
	if len(candidate.Events) != len(current.Events) {
		return len(candidate.Events) > len(current.Events)
	}
	return candidate.LastTS.After(current.LastTS)
}

func (s *Scanner) directMatch(ctx context.Context, session *transcript.Session, task TaskRef) (model.MatchMethod, bool) {
	if task.RootCommit != "" {
		for _, cwd := range session.Cwds {
			if slices.Contains(s.rootsOf(ctx, cwd), task.RootCommit) {
				return model.MatchRootCommit, true
			}
		}
	}
	if task.Token != "" && session.Contains(task.Token) {
		return model.MatchToken, true
	}
	return "", false
}

func linkParents(items []*scanned, tasks []TaskRef) {
	for changed := true; changed; {
		changed = false
		for _, child := range items {
			if !child.session.Subagent || child.session.ParentSession == "" {
				continue
			}
			for _, parent := range items {
				if parent == child || parent.session.Provider != child.session.Provider || parent.session.SessionID != child.session.ParentSession {
					continue
				}
				if parent.session.Subagent && child.session.Provider == transcript.ProviderClaude {
					continue
				}
				for _, task := range tasks {
					if _, done := child.methods[task.ID]; done {
						continue
					}
					if _, ok := parent.methods[task.ID]; ok {
						child.methods[task.ID] = model.MatchParent
						changed = true
					}
				}
			}
		}
	}
}

func (s *Scanner) Attributor(ctx context.Context, tasks []TaskRef) func(cwd string, paths []string) string {
	return func(cwd string, paths []string) string {
		if owner := s.ownerOfCwd(ctx, tasks, cwd); owner != "" {
			return owner
		}
		owner, conflict := ownerOfPaths(tasks, cwd, paths)
		if conflict {
			return ""
		}
		return owner
	}
}

func (s *Scanner) ownerOfCwd(ctx context.Context, tasks []TaskRef, cwd string) string {
	if cwd == "" {
		return ""
	}
	for _, task := range tasks {
		if task.Dir != "" && within(cwd, task.Dir) {
			return task.ID
		}
	}
	roots := s.rootsOf(ctx, cwd)
	for _, task := range tasks {
		if task.RootCommit != "" && slices.Contains(roots, task.RootCommit) {
			return task.ID
		}
	}
	return ""
}

func ownerOfPaths(tasks []TaskRef, cwd string, paths []string) (string, bool) {
	owner := ""
	for _, path := range paths {
		if !filepath.IsAbs(path) && cwd != "" {
			path = filepath.Join(cwd, path)
		}
		for _, task := range tasks {
			if task.Dir == "" || !within(path, task.Dir) {
				continue
			}
			if owner != "" && owner != task.ID {
				return "", true
			}
			owner = task.ID
		}
	}
	return owner, false
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *Scanner) Trajectory(ctx context.Context, q Query, opts transcript.Options) (*model.Trajectory, transcript.Report, []Match, error) {
	matches, err := s.Find(ctx, q)
	if err != nil {
		return nil, transcript.Report{}, nil, err
	}
	trajectory, report := s.Build(ctx, matches, q, opts)
	return trajectory, report, matches, nil
}

func (s *Scanner) Build(ctx context.Context, matches []Match, q Query, opts transcript.Options) (*model.Trajectory, transcript.Report) {
	sources := make([]transcript.Source, 0, len(matches))
	for _, match := range matches {
		session := match.Session
		if session == nil {
			parsed, err := transcript.ParseFile(match.Path)
			if err != nil {
				continue
			}
			session = parsed
		}
		sources = append(sources, transcript.Source{Session: session, Match: match.Method, Tasks: match.Tasks})
	}
	if opts.TaskID == "" {
		opts.TaskID = q.TaskID
	}
	if opts.RootCommit == "" {
		opts.RootCommit = q.RootCommit
	}
	if opts.TaskDir == "" {
		opts.TaskDir = q.TaskDir
	}
	if opts.Since.IsZero() {
		opts.Since = q.WindowStart
	}
	if opts.Attribute == nil {
		opts.Attribute = s.Attributor(ctx, q.tasks())
	}
	return transcript.Normalize(sources, opts)
}
