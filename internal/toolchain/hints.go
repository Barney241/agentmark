package toolchain

import (
	"strconv"
	"strings"
)

type Platform string

const (
	MacOS Platform = "macos"
	Linux Platform = "linux"
	NixOS Platform = "nixos"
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
	Tool       string   `json:"tool"`
	MinVersion string   `json:"min_version,omitempty"`
	Name       string   `json:"name"`
	Wanted     string   `json:"wanted"`
	MacOS      []Step   `json:"macos"`
	Linux      []Step   `json:"linux"`
	NixOS      []Step   `json:"nixos"`
	Nix        []string `json:"nix,omitempty"`
}

func (h Hint) For(platform Platform) []Step {
	switch platform {
	case MacOS:
		return h.MacOS
	case NixOS:
		return h.NixOS
	}
	return h.Linux
}

type tool struct {
	name        string
	versionArgs []string
	macOS       []Step
	linux       []Step
	linuxPinned []Step
	nix         []string
	nixNote     string
}

var tools = map[string]tool{
	"git": {
		name:  "Git",
		nix:   []string{"git"},
		macOS: []Step{{Text: "Install with Homebrew.", Command: "brew install git"}},
		linux: []Step{
			{Text: "Your distribution's package is fine. Debian or Ubuntu:", Command: "sudo apt install git"},
			{Text: "Fedora:", Command: "sudo dnf install git"},
		},
	},
	"go": {
		name:        "Go",
		versionArgs: []string{"version"},
		nix:         []string{"go"},
		nixNote:     "If your channel's Go is older than needed, take it from nixos-unstable: nix shell github:NixOS/nixpkgs/nixos-unstable#go",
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
		nix:  []string{"nodejs_" + majorPlaceholder},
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
		name:    "Corepack",
		nix:     []string{"nodejs_" + majorPlaceholder, "corepack_" + majorPlaceholder},
		nixNote: "Node.js from nixpkgs includes the corepack command. corepack enable cannot write into the Nix store, so corepack_" + majorPlaceholder + " provides the pnpm and yarn commands instead.",
		macOS:   corepackSteps,
		linux:   corepackLinuxSteps,
	},
	"pnpm": {
		name:  "pnpm",
		nix:   []string{"pnpm"},
		macOS: []Step{{Text: "Comes through Corepack:", Command: "corepack enable pnpm"}},
		linux: []Step{{Text: "Comes through Corepack:", Command: "corepack enable pnpm"}},
	},
	"npm": {
		name:  "npm",
		nix:   []string{"nodejs_" + majorPlaceholder},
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
	nix := filledNames(known.nix, fill)
	return Hint{
		Tool:       requirement.Tool,
		MinVersion: requirement.MinVersion,
		Name:       known.name,
		Wanted:     requirement.Wanted(),
		MacOS:      filled(known.macOS, fill),
		Linux:      filled(linux, fill),
		NixOS:      nixSteps(known, nix, fill),
		Nix:        nix,
	}
}

func nixSteps(known tool, packages []string, fill *strings.Replacer) []Step {
	if len(packages) == 0 {
		return known.linux
	}
	steps := []Step{{Text: "In nixpkgs as " + strings.Join(packages, " and ") + ". The command above the list gets every tool at once."}}
	if known.nixNote != "" {
		steps = append(steps, Step{Text: fill.Replace(known.nixNote)})
	}
	return steps
}

func filledNames(names []string, fill *strings.Replacer) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, fill.Replace(name))
	}
	return out
}

func NixPackages(hints []Hint) []string {
	var packages []string
	seen := map[string]bool{}
	for _, hint := range hints {
		for _, name := range hint.Nix {
			if !seen[name] {
				seen[name] = true
				packages = append(packages, name)
			}
		}
	}
	return packages
}

func NixShellCommand(packages []string) string {
	if len(packages) == 0 {
		return ""
	}
	refs := make([]string, 0, len(packages))
	for _, name := range packages {
		refs = append(refs, "nixpkgs#"+name)
	}
	return "nix shell " + strings.Join(refs, " ")
}

func NixPackageList(packages []string) string {
	if len(packages) == 0 {
		return ""
	}
	return "with pkgs; [ " + strings.Join(packages, " ") + " ]"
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
