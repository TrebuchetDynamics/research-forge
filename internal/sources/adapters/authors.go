package adapters

import (
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
)

// authorsFromDisplayNames converts one-string-per-author source data into
// library authors, skipping blank names.
func authorsFromDisplayNames(names []string) []library.Author {
	var authors []library.Author
	for _, name := range names {
		given, family := fields.SplitPersonName(name)
		if given == "" && family == "" {
			continue
		}
		authors = append(authors, library.Author{Given: given, Family: family})
	}
	return authors
}
