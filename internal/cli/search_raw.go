package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/search"
)

type searchRawPlan struct {
	byPair map[string]string
	paths  []string
}

// Plan once, in dispatch order, so rollback covers exactly the files we write.
// For Wigolo, even fresh sweeps may only replace the same pair’s known output.
func planSearchRaw(out string, state searchBatchState, resume bool, pending []searchBatchFailure) (searchRawPlan, error) {
	plan := searchRawPlan{byPair: map[string]string{}}
	dir := filepath.Join(out, "raw")
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return plan, fmt.Errorf("not a raw directory: %s", dir)
	} else if err != nil && !os.IsNotExist(err) {
		return plan, err
	}
	reserved := map[string]bool{}
	existing := map[string]os.DirEntry{}
	if resume || slices.Contains(state.Sources, "wigolo") {
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return plan, err
		}
		for _, entry := range entries {
			if resume || strings.HasPrefix(entry.Name(), "search-wigolo-") {
				existing[entry.Name()] = entry
			}
		}
	}
	owners := map[string]string{}
	for _, pair := range state.Completed {
		if !resume {
			if pair.Source == "wigolo" {
				owners[pair.RawFile] = search.PairKey(pair.Source, pair.Query)
			}
			continue
		}
		path := pair.RawFile
		if path == "" {
			continue
		}
		name := filepath.Base(path)
		if path != filepath.Join("raw", name) || name == ".." || name == "." || (existing[name] != nil && !existing[name].Type().IsRegular()) {
			return plan, fmt.Errorf("invalid checkpoint raw path: %q", path)
		}
		reserved[name] = true
		plan.byPair[search.PairKey(pair.Source, pair.Query)] = path
	}
	add := func(source, query string, index int) error {
		key := search.PairKey(source, query)
		if _, ok := plan.byPair[key]; ok {
			return nil
		}
		if strings.ContainsAny(source, `/\`) {
			return fmt.Errorf("invalid raw source: %q", source)
		}
		slug := slugifySearchBatch(query)
		stem := fmt.Sprintf("search-%s-%03d-%s", source, index, slug)
		name := stem + ".txt"
		taken := func(name string) bool {
			return reserved[name] || (existing[name] != nil && owners[filepath.Join("raw", name)] != key)
		}
		var placeholder string
		if pending != nil {
			placeholder = searchRetryPlaceholder(existing, source, slug)
		}
		if placeholder != "" && !reserved[placeholder] {
			name = placeholder
		} else if taken(name) {
			digest := sha256.Sum256([]byte(key))
			base := fmt.Sprintf("%s-%x", stem, digest[:8])
			name = base + ".txt"
			for n := 2; taken(name); n++ {
				name = fmt.Sprintf("%s-%d.txt", base, n)
			}
		}
		reserved[name] = true
		path := filepath.Join("raw", name)
		plan.paths = append(plan.paths, path)
		plan.byPair[key] = path
		return nil
	}
	if pending != nil {
		for i, f := range pending {
			if err := add(f.Source, f.Query, i+1); err != nil {
				return plan, err
			}
		}
	} else {
		for i, q := range state.Queries {
			for _, source := range state.Sources {
				if err := add(source, q, i+1); err != nil {
					return plan, err
				}
			}
		}
	}
	return plan, nil
}

// A slug is not proof of ownership. Only reuse a unique empty numbered placeholder.
func searchRetryPlaceholder(entries map[string]os.DirEntry, source, slug string) string {
	var match string
	for name, entry := range entries {
		rest, ok := strings.CutPrefix(name, "search-"+source+"-")
		index, suffix, _ := strings.Cut(rest, "-")
		if !ok || suffix != slug+".txt" || len(index) < 3 || strings.Trim(index, "0123456789") != "" {
			continue
		}
		if match != "" {
			return ""
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
			return ""
		}
		match = name
	}
	return match
}
