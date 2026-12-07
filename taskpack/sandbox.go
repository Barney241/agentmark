package taskpack

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Barney241/agentmark/internal/model"
)

const (
	SandboxKey             = "sandbox"
	SandboxHeader          = "[sandbox]"
	ReasonInvalidSandbox   = "invalid [sandbox]"
	ReasonSandboxAboveMax  = "[sandbox] above the server maximum"
	ReasonSandboxNotATable = "sandbox must be a [sandbox] table"
)

type SandboxTable struct {
	Tmp      string  `toml:"tmp"`
	Memory   string  `toml:"memory"`
	CPUs     float64 `toml:"cpus"`
	TimeoutS int     `toml:"timeout_s"`
}

type SandboxLimits = model.SandboxLimits

var (
	DefaultSandboxLimits   = SandboxLimits{TmpBytes: 320 << 20, MemoryBytes: 1 << 30, CPUs: 1, TimeoutS: 300}
	DefaultSandboxMaximums = SandboxLimits{TmpBytes: 3 << 30, MemoryBytes: 4 << 30, CPUs: 4, TimeoutS: 600}
	sizePattern            = regexp.MustCompile(`^([0-9]+)([kKmMgG])$`)
	sizeUnits              = map[string]int64{"k": 1 << 10, "m": 1 << 20, "g": 1 << 30}
)

func ParseSize(text string) (int64, error) {
	match := sizePattern.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return 0, fmt.Errorf("size %q is not a whole number followed by k, m or g", text)
	}
	count, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil || count <= 0 {
		return 0, fmt.Errorf("size %q must be positive", text)
	}
	return count * sizeUnits[strings.ToLower(match[2])], nil
}

func FormatSize(bytes int64) string {
	for _, unit := range []string{"g", "m", "k"} {
		if size := sizeUnits[unit]; bytes >= size && bytes%size == 0 {
			return strconv.FormatInt(bytes/size, 10) + unit
		}
	}
	return strconv.FormatInt(bytes, 10)
}

func (t *Task) resolveSandbox(maximums SandboxLimits) {
	t.Limits = DefaultSandboxLimits
	table := t.Definition.Sandbox
	if table == nil {
		return
	}
	limits := sandboxLimitsChecker{task: t, maximums: maximums.OrDefaults(DefaultSandboxMaximums)}
	if table.Tmp != "" {
		t.Limits.TmpBytes = limits.size("tmp", table.Tmp, limits.maximums.TmpBytes)
	}
	if table.Memory != "" {
		t.Limits.MemoryBytes = limits.size("memory", table.Memory, limits.maximums.MemoryBytes)
	}
	if table.CPUs != 0 {
		t.Limits.CPUs = limits.cpus(table.CPUs)
	}
	if table.TimeoutS != 0 {
		t.Limits.TimeoutS = limits.timeout(table.TimeoutS)
	}
}

type sandboxLimitsChecker struct {
	task     *Task
	maximums SandboxLimits
}

func (c sandboxLimitsChecker) size(key, text string, maximum int64) int64 {
	bytes, err := ParseSize(text)
	if err != nil {
		c.task.addProblem(ReasonInvalidSandbox, key+": "+err.Error())
		return 0
	}
	if bytes > maximum {
		c.task.addProblem(ReasonSandboxAboveMax, fmt.Sprintf("%s %s is above the server maximum %s", key, text, FormatSize(maximum)))
	}
	return bytes
}

func (c sandboxLimitsChecker) cpus(cpus float64) float64 {
	if cpus <= 0 {
		c.task.addProblem(ReasonInvalidSandbox, fmt.Sprintf("cpus %v must be positive", cpus))
		return 0
	}
	if cpus > c.maximums.CPUs {
		c.task.addProblem(ReasonSandboxAboveMax, fmt.Sprintf("cpus %v is above the server maximum %v", cpus, c.maximums.CPUs))
	}
	return cpus
}

func (c sandboxLimitsChecker) timeout(seconds int) int {
	if seconds <= 0 {
		c.task.addProblem(ReasonInvalidSandbox, fmt.Sprintf("timeout_s %d must be positive", seconds))
		return 0
	}
	if seconds > c.maximums.TimeoutS {
		c.task.addProblem(ReasonSandboxAboveMax, fmt.Sprintf("timeout_s %d is above the server maximum %d", seconds, c.maximums.TimeoutS))
	}
	return seconds
}

func WithoutSandboxTable(definition []byte) []byte {
	lines := strings.Split(string(definition), "\n")
	kept := make([]string, 0, len(lines))
	inSandbox := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case tableHeaderText(trimmed) == SandboxHeader:
			inSandbox = true
			continue
		case strings.HasPrefix(trimmed, "["):
			inSandbox = false
		}
		if !inSandbox {
			kept = append(kept, line)
		}
	}
	return []byte(strings.Join(kept, "\n"))
}

func tableHeaderText(trimmed string) string {
	if comment := strings.Index(trimmed, "#"); comment >= 0 {
		trimmed = trimmed[:comment]
	}
	return strings.TrimSpace(trimmed)
}

func (t *Task) checkSandboxIsATable() {
	raw, err := os.ReadFile(t.path(DefinitionFile))
	if err != nil {
		return
	}
	var whole, stripped map[string]any
	if _, err := toml.Decode(string(raw), &whole); err != nil {
		return
	}
	if _, err := toml.Decode(string(WithoutSandboxTable(raw)), &stripped); err != nil {
		t.addProblem(ReasonSandboxNotATable, err.Error())
		return
	}
	delete(whole, SandboxKey)
	if !reflect.DeepEqual(whole, stripped) {
		t.addProblem(ReasonSandboxNotATable, "remove the [sandbox] lines and the rest of task.toml must be unchanged")
	}
}
