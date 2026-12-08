package guide

import "strings"

const CodePlaceholder = "<CODE>"

const (
	Doctor      = "Run `agentmark doctor` to check every tool on this machine."
	AgentAdvice = "Bring the coding agent you normally work with. agentmark reads session logs from Claude Code, Codex and Cursor; other agents work too, but their tasks get no process score."
	JoinWhat    = "The command installs the agentmark CLI and joins you to the session. You do not need an account."
	StartWhat   = "When the organizer says go, run `agentmark start`. It downloads your tasks into a new folder, agentmark-" + CodePlaceholder + ", with one folder per task, and runs their setup. Your clock starts when setup finishes."
	StartDir    = "Add `--dir <folder>` to create it somewhere other than the current folder."
	TaskFolder  = "Each task folder (agentmark-" + CodePlaceholder + "/<n>-<task>) is its own local git repo with a TASK.md brief."
	OpenAgent   = "Open your agent in one task folder at a time and work there like in any repo."
	NoRemote    = "The repo has no remote: there is nothing to push, no pull request and no merge. Committing is optional."
	Branch      = "Stay on the branch you were given. Switching branches, resetting or stashing before you submit takes the work out of the folder."
	MCP         = "If a task mentions tickets, incidents, a database or internal docs, run `agentmark mcp` in that task folder for the config that connects Claude Code, Codex or Cursor to those tools."
	Submit      = "When a task is done, run `agentmark submit` in its folder. It hands in what is in the folder at that moment, compared with the commit the task started from. Committed and uncommitted changes count the same."
	Excluded    = "Gitignored files, TASK.md and .agentmark/ are not uploaded. Agent config files (CLAUDE.md, .claude/, .mcp.json and similar) are recorded as your setup, not as your change."
	Questions   = "Submit asks two short questions: what you changed and why, and one edge case and where it is handled. Each task is submitted once."
	Transcripts = "Session logs from Claude Code and Codex (any ~/.claude* or ~/.codex* profile) and Cursor are found automatically; `agentmark submit --transcripts <dir>` or AGENTMARK_TRANSCRIPT_DIRS covers other locations."
	Status      = "`agentmark status` shows what is left and how much time you have."
	Report      = "Your report fills in as each task is graded; `agentmark start` and `agentmark submit` print its link. The leaderboard links everyone's report once the session closes."
	Delete      = "`agentmark delete` removes your data from the session."
)

type Part struct {
	Text string `json:"text"`
	Code bool   `json:"code,omitempty"`
}

type Line struct {
	Text  string `json:"text"`
	Parts []Part `json:"-"`
}

type Step struct {
	Number   int      `json:"number"`
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Lines    []Line   `json:"lines"`
	Commands []string `json:"commands,omitempty"`
}

func Steps(code string) []Step {
	steps := []Step{
		{Key: "tools", Title: "Get your tools ready", Lines: lines(code, AgentAdvice, Doctor), Commands: []string{"agentmark doctor"}},
		{Key: "join", Title: "Install and join", Lines: lines(code, JoinWhat)},
		{Key: "start", Title: "Start when the organizer says go", Lines: lines(code, StartWhat, StartDir), Commands: []string{"agentmark start"}},
		{Key: "work", Title: "Work on each task with your agent", Lines: lines(code, Work()...)},
		{Key: "submit", Title: "Submit each task", Lines: lines(code, Handin()...), Commands: []string{"agentmark submit", "agentmark status"}},
		{Key: "result", Title: "See your result", Lines: lines(code, Report, Delete)},
	}
	for i := range steps {
		steps[i].Number = i + 1
	}
	return steps
}

func Work() []string { return []string{TaskFolder, OpenAgent, NoRemote, Branch, MCP} }

func Handin() []string { return []string{Submit, Excluded, Transcripts, Questions, Status} }

func InProgress(code string) []Line {
	return lines(code, append(Work(), Handin()...)...)
}

func lines(code string, texts ...string) []Line {
	out := make([]Line, 0, len(texts))
	for _, text := range texts {
		out = append(out, NewLine(WithCode(text, code)))
	}
	return out
}

func WithCode(text, code string) string {
	if code == "" {
		return text
	}
	return strings.ReplaceAll(text, CodePlaceholder, code)
}

func NewLine(text string) Line {
	return Line{Text: text, Parts: split(text)}
}

func split(text string) []Part {
	var parts []Part
	for i, piece := range strings.Split(text, "`") {
		if piece != "" {
			parts = append(parts, Part{Text: piece, Code: i%2 == 1})
		}
	}
	return parts
}

func Plain(text string) string { return strings.ReplaceAll(text, "`", "") }
