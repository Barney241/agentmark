package mcpmock

import (
	"slices"
	"testing"

	"github.com/Barney241/agentmark/internal/mcptools"
)

func TestCatalogMatchesTheSharedToolFamilies(t *testing.T) {
	for _, entry := range catalog {
		if !slices.Contains(mcptools.Families[entry.Source], entry.Name) {
			t.Errorf("%s (%s) missing from mcptools.Families", entry.Name, entry.Source)
		}
	}
	for family, names := range mcptools.Families {
		for _, name := range names {
			if !slices.ContainsFunc(catalog, func(entry tool) bool { return entry.Name == name && entry.Source == family }) {
				t.Errorf("%s (%s) has no handler in the catalog", name, family)
			}
		}
	}
}
