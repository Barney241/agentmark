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
	goPlaceholder    = "{go}"
	archPlaceholder  = "{arch}"
	DetectedArch     = "$(uname -m | sed -e s/x86_64/amd64/ -e s/aarch64/arm64/)"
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
	linuxPinned []Step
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
		linuxPinned: []Step{
			{Text: "Download Go " + goPlaceholder + " for your machine:", Command: "curl -fLO https://go.dev/dl/go" + goPlaceholder + ".linux-" + archPlaceholder + ".tar.gz"},
			{Text: "Replace any older copy in /usr/local/go:", Command: "sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go" + goPlaceholder + ".linux-" + archPlaceholder + ".tar.gz"},
			{Text: "Put it on your PATH (zsh users: write to ~/.zshrc instead), then open a new terminal:", Command: "echo 'export PATH=$PATH:/usr/local/go/bin' >> ~/.bashrc"},
			{Text: "Details: https://go.dev/doc/install. " + DistroCaveat},
		},
	},
	"node": {
		name: "Node.js",
		macOS: []Step{
			{Text: "Install with Homebrew:", Command: "brew install node@" + majorPlaceholder},
			{Text: "Homebrew keeps this version off your PATH. Add it (zsh, the macOS default shell):", Command: "echo 'export PATH=\"$(brew --prefix node@" + majorPlaceholder + ")/bin:$PATH\"' >> ~/.zshrc"},
			{Text: "Then open a new terminal."},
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
		linux: corepackLinuxSteps,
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

var corepackLinuxSteps = []Step{
	{Text: "Comes with Node.js 22 and 24. Turn it on so pnpm and yarn work. Node.js from fnm or nvm:", Command: "corepack enable"},
	{Text: "Node.js under /usr (a distribution or NodeSource package) needs sudo:", Command: "sudo corepack enable"},
	{Text: "Node.js 25 and newer no longer include it. Install it first (with sudo for Node.js under /usr):", Command: "npm install -g corepack"},
}

func HintFor(requirement Requirement) Hint {
	return HintOn(requirement, "")
}

func HintOn(requirement Requirement, arch string) Hint {
	known, ok := tools[requirement.Tool]
	if !ok {
		known = unknownTool(requirement.Tool)
	}
	linux := known.linux
	release := goRelease(requirement.MinVersion)
	if known.linuxPinned != nil && release != "" {
		linux = known.linuxPinned
	}
	fill := strings.NewReplacer(
		majorPlaceholder, strconv.Itoa(nodeMajor(requirement)),
		goPlaceholder, release,
		archPlaceholder, linuxArch(arch),
	)
	return Hint{
		Tool:       requirement.Tool,
		MinVersion: requirement.MinVersion,
		Name:       known.name,
		Wanted:     requirement.Wanted(),
		MacOS:      filled(known.macOS, fill),
		Linux:      filled(linux, fill),
	}
}

func goRelease(minimum string) string {
	version, ok := ParseVersion(minimum)
	if !ok || len(version) < 2 {
		return ""
	}
	release := minimum
	if len(version) == 2 && (version.Major() > 1 || version[1] >= 21) {
		release += ".0"
	}
	return release
}

func linuxArch(arch string) string {
	switch arch {
	case "amd64", "arm64":
		return arch
	}
	return DetectedArch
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

func filled(steps []Step, fill *strings.Replacer) []Step {
	out := make([]Step, 0, len(steps))
	for _, step := range steps {
		step.Text = fill.Replace(step.Text)
		step.Command = fill.Replace(step.Command)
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
