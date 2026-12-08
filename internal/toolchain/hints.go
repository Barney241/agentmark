package toolchain

import (
	"strconv"
	"strings"
)

type Platform string

const (
	MacOS Platform = "macos"
	Linux Platform = "linux"
)

const (
	DistroCaveat     = "Distribution packages (apt, dnf) are often older than the version needed, so prefer the official download."
	recommendedNode  = 24
	majorPlaceholder = "{major}"
)

type Step struct {
	Text    string `json:"text"`
	Command string `json:"command,omitempty"`
}

type Hint struct {
	Tool       string `json:"tool"`
	MinVersion string `json:"min_version,omitempty"`
	Name       string `json:"name"`
	Wanted     string `json:"wanted"`
	MacOS      []Step `json:"macos"`
	Linux      []Step `json:"linux"`
}

func (h Hint) For(platform Platform) []Step {
	if platform == MacOS {
		return h.MacOS
	}
	return h.Linux
}

type tool struct {
	name        string
	versionArgs []string
	macOS       []Step
	linux       []Step
}

var tools = map[string]tool{
	"git": {
		name:  "Git",
		macOS: []Step{{Text: "Install with Homebrew.", Command: "brew install git"}},
		linux: []Step{
			{Text: "Your distribution's package is fine. Debian or Ubuntu:", Command: "sudo apt install git"},
			{Text: "Fedora:", Command: "sudo dnf install git"},
		},
	},
	"go": {
		name:        "Go",
		versionArgs: []string{"version"},
		macOS:       []Step{{Text: "Install with Homebrew.", Command: "brew install go"}},
		linux: []Step{
			{Text: "Download the Linux archive from https://go.dev/dl/ and follow https://go.dev/doc/install."},
			{Text: DistroCaveat},
		},
	},
	"node": {
		name: "Node.js",
		macOS: []Step{
			{Text: "Install with Homebrew, then add it to your PATH as brew explains.", Command: "brew install node@" + majorPlaceholder},
		},
		linux: []Step{
			{Text: "Install fnm, a Node.js version manager:", Command: "curl -fsSL https://fnm.vercel.app/install | bash"},
			{Text: "Open a new terminal, then:", Command: "fnm install " + majorPlaceholder},
			{Text: "Or download it from https://nodejs.org/en/download. " + DistroCaveat},
		},
	},
	"corepack": {
		name:  "Corepack",
		macOS: corepackSteps,
		linux: corepackSteps,
	},
	"pnpm": {
		name:  "pnpm",
		macOS: []Step{{Text: "Comes through Corepack:", Command: "corepack enable pnpm"}},
		linux: []Step{{Text: "Comes through Corepack:", Command: "corepack enable pnpm"}},
	},
	"npm": {
		name:  "npm",
		macOS: []Step{{Text: "Comes with Node.js."}},
		linux: []Step{{Text: "Comes with Node.js."}},
	},
}

var corepackSteps = []Step{
	{Text: "Comes with Node.js 22 and 24. Turn it on so pnpm and yarn work:", Command: "corepack enable"},
	{Text: "Node.js 25 and newer no longer include it. Install it first:", Command: "npm install -g corepack"},
}

func HintFor(requirement Requirement) Hint {
	known, ok := tools[requirement.Tool]
	if !ok {
		known = unknownTool(requirement.Tool)
	}
	major := strconv.Itoa(nodeMajor(requirement))
	return Hint{
		Tool:       requirement.Tool,
		MinVersion: requirement.MinVersion,
		Name:       known.name,
		Wanted:     requirement.Wanted(),
		MacOS:      withMajor(known.macOS, major),
		Linux:      withMajor(known.linux, major),
	}
}

func Hints(requirements []Requirement) []Hint {
	hints := make([]Hint, 0, len(requirements))
	for _, requirement := range requirements {
		hints = append(hints, HintFor(requirement))
	}
	return hints
}

func unknownTool(name string) tool {
	steps := []Step{{Text: "Install " + name + " and make sure it is on your PATH."}}
	return tool{name: name, macOS: steps, linux: steps}
}

func nodeMajor(requirement Requirement) int {
	if minimum, ok := ParseVersion(requirement.MinVersion); ok && minimum.Major() > recommendedNode {
		return minimum.Major()
	}
	return recommendedNode
}

func withMajor(steps []Step, major string) []Step {
	out := make([]Step, 0, len(steps))
	for _, step := range steps {
		step.Command = strings.ReplaceAll(step.Command, majorPlaceholder, major)
		out = append(out, step)
	}
	return out
}

func versionArgs(name string) []string {
	if args := tools[name].versionArgs; args != nil {
		return args
	}
	return []string{"--version"}
}

type Agent struct {
	Name     string
	Commands []string
}

var Agents = []Agent{
	{Name: "Claude Code", Commands: []string{"claude"}},
	{Name: "Codex", Commands: []string{"codex"}},
	{Name: "Cursor", Commands: []string{"cursor-agent", "cursor"}},
}

func AgentNames() []string {
	names := make([]string, 0, len(Agents))
	for _, agent := range Agents {
		names = append(names, agent.Name)
	}
	return names
}
