package toolchain

import (
	"regexp"
	"strconv"
	"strings"
)

var versionInOutput = regexp.MustCompile(`\d+(\.\d+)+`)

type Version []int

func ParseVersion(text string) (Version, bool) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "v")
	if text == "" {
		return nil, false
	}
	parts := strings.Split(text, ".")
	version := make(Version, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return nil, false
		}
		version = append(version, number)
	}
	return version, true
}

func VersionIn(output string) string {
	return versionInOutput.FindString(output)
}

func (v Version) AtLeast(minimum Version) bool {
	return v.compare(minimum) >= 0
}

func (v Version) compare(other Version) int {
	for i := range max(len(v), len(other)) {
		a, b := v.part(i), other.part(i)
		if a != b {
			if a < b {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (v Version) part(i int) int {
	if i < len(v) {
		return v[i]
	}
	return 0
}

func higherMinimum(a, b string) string {
	va, okA := ParseVersion(a)
	vb, okB := ParseVersion(b)
	switch {
	case !okA:
		return b
	case !okB:
		return a
	case vb.compare(va) > 0:
		return b
	}
	return a
}

func (v Version) Major() int { return v.part(0) }
