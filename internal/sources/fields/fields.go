// Package fields holds the small normalization helpers that source connectors
// share. Each helper has at least two connector call sites.
package fields

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// htmlTagRe matches HTML tags for stripping.
var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

// NonEmptyStrings returns the trimmed values that are not empty.
func NonEmptyStrings(values ...string) []string {
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

// NormalizeDOI lowercases a DOI and removes a URL or "doi:" prefix.
func NormalizeDOI(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "https://doi.org/")
	value = strings.TrimPrefix(value, "http://doi.org/")
	value = strings.TrimPrefix(value, "doi:")
	return strings.TrimSpace(value)
}

// CompactSpace collapses runs of whitespace into one space.
func CompactSpace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// StripHTMLTags removes HTML tags from s and collapses whitespace.
func StripHTMLTags(s string) string {
	result := htmlTagRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(result), " ")
}

// FirstNonEmpty returns the first value that is not blank.
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// JSONScalarString decodes a JSON string or number into a trimmed string.
func JSONScalarString(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return strings.TrimSpace(text)
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String()
	}
	return ""
}

// DOIURL returns the doi.org URL for a DOI.
func DOIURL(doi string) string {
	if doi == "" {
		return ""
	}
	return "https://doi.org/" + doi
}

// NormalizeArXivID trims whitespace, an abs URL prefix and a version suffix.
func NormalizeArXivID(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "http://arxiv.org/abs/")
	value = strings.TrimPrefix(value, "https://arxiv.org/abs/")
	if idx := strings.Index(value, "v"); idx > 0 {
		value = value[:idx]
	}
	return value
}

// HTMLTagRe matches HTML tags. Connectors that need custom replacement text
// use it directly; otherwise use StripHTMLTags.
var HTMLTagRe = htmlTagRe

// NormalizeORCID trims whitespace and an orcid.org URL prefix.
func NormalizeORCID(value string) string {
	value = strings.TrimSpace(value)
	for _, prefix := range []string{"https://orcid.org/", "http://orcid.org/"} {
		value = strings.TrimPrefix(value, prefix)
	}
	return value
}

// Words that mark a display name as a group, which has no given name. The
// second set also occurs as a family name ("Tim Group"), so it marks a group
// only in a name of three or more words with no comma, initial or suffix.
var (
	groupNameWords = map[string]bool{
		"collaboration": true, "collaborations": true, "collaborators": true, "consortium": true,
		"committee": true, "investigators": true, "initiative": true, "society": true,
		"association": true, "organization": true, "organisation": true, "institute": true,
		"university": true,
	}
	longGroupNameWords = map[string]bool{"group": true, "team": true, "council": true, "network": true, "alliance": true}
)

func isNameSuffix(word string) bool {
	switch strings.ToLower(strings.TrimSuffix(word, ".")) {
	case "jr", "sr", "ii", "iii", "iv":
		return true
	}
	return false
}

// SplitPersonName splits a display name into given and family parts. Sources
// that return one string per author give no structure, so the last word is
// taken as the family name unless the name is written "Family, Given". A
// generational suffix stays with the family name ("King Jr."), and a group
// such as "ATLAS Collaboration" is one family name. Names with particles or
// family-first order are therefore approximate.
func SplitPersonName(name string) (given, family string) {
	name = strings.TrimSpace(strings.Trim(CompactSpace(name), ","))
	words := strings.Fields(name)
	// An initial or a suffix marks a person ("Elizabeth A. Council").
	longGroup := len(words) >= 3 && !strings.Contains(name, ",")
	for _, word := range words {
		if isNameSuffix(word) || utf8.RuneCountInString(strings.TrimSuffix(word, ".")) == 1 {
			longGroup = false
		}
	}
	for _, word := range words {
		word = strings.ToLower(strings.Trim(word, ".,;:()"))
		if groupNameWords[word] || longGroupNameWords[word] && longGroup {
			return "", name
		}
	}
	var parts []string
	for _, part := range strings.Split(name, ",") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	suffix := ""
	// After a lone family name the letters are initials ("Smith, JR").
	if n := len(parts); n >= 2 && isNameSuffix(parts[n-1]) && (n >= 3 || len(strings.Fields(parts[0])) >= 2) {
		suffix, parts = " "+parts[n-1], parts[:n-1]
	}
	if len(parts) >= 2 {
		return strings.Join(parts[1:], ", "), parts[0] + suffix
	}
	if len(parts) == 0 {
		return "", ""
	}
	words = strings.Fields(parts[0])
	// Without a comma, read a suffix only after a given and a family name.
	if n := len(words); suffix == "" && n >= 3 && isNameSuffix(words[n-1]) {
		suffix, words = " "+words[n-1], words[:n-1]
	}
	last := len(words) - 1
	return strings.Join(words[:last], " "), words[last] + suffix
}
