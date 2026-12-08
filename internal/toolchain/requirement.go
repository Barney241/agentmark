package toolchain

import (
	"fmt"
	"regexp"
	"strings"
)

const minimumMarker = ">="

var (
	toolName    = regexp.MustCompile(`^[a-z][a-z0-9._+-]*$`)
	versionText = regexp.MustCompile(`^\d+(\.\d+){0,2}$`)
)

type Requirement struct {
	Tool       string `json:"tool"`
	MinVersion string `json:"min_version,omitempty"`
}

func (r Requirement) String() string {
	if r.MinVersion == "" {
		return r.Tool
	}
	return r.Tool + minimumMarker + r.MinVersion
}

func (r Requirement) Wanted() string {
	if r.MinVersion == "" {
		return "any version"
	}
	return r.MinVersion + " or newer"
}

func Parse(spec string) (Requirement, error) {
	tool, minimum, hasMinimum := strings.Cut(strings.TrimSpace(spec), minimumMarker)
	tool = strings.TrimSpace(tool)
	minimum = strings.TrimSpace(minimum)
	if !toolName.MatchString(tool) || (hasMinimum && !versionText.MatchString(minimum)) {
		return Requirement{}, fmt.Errorf("%q: write a lowercase tool name with an optional minimum version, like \"go>=1.27\" or \"corepack\"", spec)
	}
	return Requirement{Tool: tool, MinVersion: minimum}, nil
}

func ParseList(specs []string) ([]Requirement, error) {
	parsed := make([]Requirement, 0, len(specs))
	seen := map[string]bool{}
	for _, spec := range specs {
		requirement, err := Parse(spec)
		if err != nil {
			return nil, err
		}
		if seen[requirement.Tool] {
			return nil, fmt.Errorf("%q is listed twice", requirement.Tool)
		}
		seen[requirement.Tool] = true
		parsed = append(parsed, requirement)
	}
	return parsed, nil
}

func Strings(requirements []Requirement) []string {
	specs := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		specs = append(specs, requirement.String())
	}
	return specs
}
