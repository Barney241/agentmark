package taskpack

import (
	"fmt"
	"regexp"
	"strings"
)

var locatorSegment = regexp.MustCompile(`^([A-Za-z0-9_-]+)(?:\[([A-Za-z0-9_-]+)=([^\]]+)\])?$`)

func Locate(doc any, locator string) (any, error) {
	if strings.TrimSpace(locator) == "" {
		return nil, fmt.Errorf("empty locator")
	}
	current := doc
	for _, segment := range strings.Split(locator, ".") {
		match := locatorSegment.FindStringSubmatch(segment)
		if match == nil {
			return nil, fmt.Errorf("bad locator segment %q", segment)
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%q: not an object", segment)
		}
		next, ok := object[match[1]]
		if !ok {
			return nil, fmt.Errorf("%q: no field %q", segment, match[1])
		}
		if match[2] != "" {
			selected, err := selectByID(next, match[2], match[3])
			if err != nil {
				return nil, fmt.Errorf("%q: %w", segment, err)
			}
			next = selected
		}
		current = next
	}
	return current, nil
}

func selectByID(value any, key, want string) (any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("not a list")
	}
	for _, item := range items {
		object, ok := item.(map[string]any)
		if ok && fmt.Sprint(object[key]) == want {
			return object, nil
		}
	}
	return nil, fmt.Errorf("no item with %s=%s", key, want)
}
