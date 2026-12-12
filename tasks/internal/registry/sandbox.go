package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Barney241/agentmark/tasks/internal/scoring"
)

const (
	maxSandboxTmpMB    = 3 * 1024
	maxSandboxMemoryMB = 4 * 1024
	maxSandboxCPUs     = 4
	maxSandboxTimeout  = 600 * time.Second
)

var sizePattern = regexp.MustCompile(`^([1-9][0-9]*)([mg])$`)

func sandboxLimits(table Table) scoring.Limits {
	limits := scoring.DefaultLimits
	if _, ok := table["tmp"]; ok {
		limits.Tmp = table.String("tmp")
	}
	if _, ok := table["memory"]; ok {
		limits.Memory = table.String("memory")
	}
	if _, ok := table["cpus"]; ok {
		limits.CPUs = table.Int("cpus")
	}
	if _, ok := table["timeout_s"]; ok {
		limits.Timeout = time.Duration(table.Int("timeout_s")) * time.Second
	}
	return limits
}

func sizeMB(size string) (int, bool) {
	match := sizePattern.FindStringSubmatch(size)
	if match == nil {
		return 0, false
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, false
	}
	if match[2] == "g" {
		value *= 1024
	}
	return value, true
}

func validSize(size string, maxMB int) bool {
	value, ok := sizeMB(size)
	return ok && value <= maxMB
}

var sandboxKeys = []string{"tmp", "memory", "cpus", "timeout_s"}

func sandboxManifestError(manifest []byte) error {
	document, err := ParseTOML(string(manifest))
	if err != nil {
		return err
	}
	if table, ok := document.Table("sandbox"); ok {
		for key, value := range table {
			if !slices.Contains(sandboxKeys, key) {
				return fmt.Errorf("sandbox key %q is unknown, use %s", key, strings.Join(sandboxKeys, ", "))
			}
			_, isString := value.(string)
			_, isInt := value.(int)
			if (key == "tmp" || key == "memory") != isString || (key == "cpus" || key == "timeout_s") != isInt {
				return fmt.Errorf("sandbox key %q has the wrong type", key)
			}
		}
	}
	stripped, err := ParseTOML(string(withoutSandboxTable(manifest)))
	if err != nil {
		return err
	}
	for name := range stripped.Tables {
		if strings.TrimSpace(name) == "sandbox" {
			return fmt.Errorf("write the sandbox header exactly as [sandbox] on its own line")
		}
	}
	for key := range stripped.Root() {
		if key == "sandbox" || strings.HasPrefix(key, "sandbox.") {
			return fmt.Errorf("set sandbox limits in a [sandbox] table, not as %q", key)
		}
	}
	return nil
}

func (t Task) sandboxError() error {
	manifest, err := os.ReadFile(filepath.Join(t.Dir, "task.toml"))
	if err != nil {
		return err
	}
	return sandboxManifestError(manifest)
}
