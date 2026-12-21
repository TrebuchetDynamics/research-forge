package oss

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ErrNotCloned reports a scan of a repository that has no local clone.
var ErrNotCloned = errors.New("repository is not cloned")

const (
	scanMaxFileBytes  = 1 << 20
	scanMaxMatches    = 50
	scanMaxLinesShown = 20
)

// TopicMatch locates a topic in one file of the clone. It holds no file text.
type TopicMatch struct {
	Path  string
	Count int
	// Lines lists the first matching line numbers; Count is the full total.
	Lines []int
}

// TopicScan records where a topic occurs in the local clone of a repository.
type TopicScan struct {
	SchemaVersion string
	Repository    string
	Topic         string
	Path          string
	Terms         []string
	CloneCommit   string `json:",omitempty"`
	FilesScanned  int
	FilesMatched  int
	// Matches holds the files with the most matching lines, at most scanMaxMatches.
	Matches []TopicMatch
}

// WriteTopicScan counts the lines of the local clone that contain every term
// of the topic, as a case-insensitive substring ("screen" finds "screening").
// It records paths, line numbers and counts, never source text. CloneCommit is
// the commit that oss clone recorded, not a fresh reading of the clone.
func WriteTopicScan(projectPath, name, topic string) (TopicScan, error) {
	study, err := NewRepositoryStudy(RepositoryStudyInput{Name: name})
	if err != nil {
		return TopicScan{}, err
	}
	topic = strings.TrimSpace(topic)
	terms := strings.FieldsFunc(strings.ToLower(topic), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(terms) == 0 {
		return TopicScan{}, fmt.Errorf("scan topic is required")
	}
	clonePath, err := study.resolveClonePath(projectPath)
	if err != nil {
		return TopicScan{}, err
	}
	if info, err := os.Lstat(clonePath); os.IsNotExist(err) || err == nil && !info.IsDir() {
		return TopicScan{}, ErrNotCloned
	} else if err != nil {
		return TopicScan{}, err
	}
	// The file name keeps ASCII letters and digits only. When that loses part
	// of the topic, a hash keeps two topics from sharing one file.
	fileName := safeNoteName(topic)
	if fileName != strings.Join(terms, "-") {
		sum := sha256.Sum256([]byte(strings.Join(terms, " ")))
		fileName = fmt.Sprintf("%s-%x", fileName, sum[:4])
	}
	dir := filepath.Join(projectPath, "opensource", "scans", study.Name)
	scan := TopicScan{SchemaVersion: "1", Repository: study.Name, Topic: topic, Path: filepath.Join(dir, fileName+".json"), Terms: terms, Matches: []TopicMatch{}}
	// The registry is optional: a clone made by hand still scans.
	registryPath := filepath.Join(projectPath, "data", "oss.json")
	if info, err := os.Lstat(registryPath); err == nil && info.Mode().IsRegular() {
		if items, err := (Registry{path: registryPath}).List(); err == nil {
			for _, item := range items {
				if item.Name == study.Name {
					scan.CloneCommit = item.CloneCommit
				}
			}
		}
	}
	err = filepath.WalkDir(clonePath, func(path string, entry fs.DirEntry, err error) error {
		// One unreadable directory or file must not hide the rest of the clone.
		if err != nil {
			if path == clonePath {
				return err
			}
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		// Symlinks can leave the clone or repeat a file; regular files only.
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > scanMaxFileBytes {
			return nil
		}
		lines, text, err := matchingLines(path, terms)
		if err != nil || !text {
			return nil
		}
		scan.FilesScanned++
		if len(lines) == 0 {
			return nil
		}
		rel, err := filepath.Rel(clonePath, path)
		if err != nil {
			return err
		}
		scan.FilesMatched++
		scan.Matches = append(scan.Matches, TopicMatch{Path: filepath.ToSlash(rel), Count: len(lines), Lines: lines[:min(len(lines), scanMaxLinesShown)]})
		return nil
	})
	if err != nil {
		return TopicScan{}, err
	}
	sort.Slice(scan.Matches, func(i, j int) bool {
		if scan.Matches[i].Count != scan.Matches[j].Count {
			return scan.Matches[i].Count > scan.Matches[j].Count
		}
		return scan.Matches[i].Path < scan.Matches[j].Path
	})
	scan.Matches = scan.Matches[:min(len(scan.Matches), scanMaxMatches)]
	// The saved file names itself relative to the project, so it can be committed.
	saved := scan
	saved.Path = filepath.ToSlash(filepath.Join("opensource", "scans", study.Name, fileName+".json"))
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return TopicScan{}, err
	}
	data = append(data, '\n')
	return scan, writeOutput(scan.Path, data)
}

// matchingLines returns the 1-based numbers of the lines that contain every
// term, ignoring case. text is false for a file with a NUL byte.
func matchingLines(path string, terms []string) (lines []int, text bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, false, nil
	}
	for i, line := range strings.Split(strings.ToLower(string(data)), "\n") {
		all := true
		for _, term := range terms {
			if !strings.Contains(line, term) {
				all = false
				break
			}
		}
		if all {
			lines = append(lines, i+1)
		}
	}
	return lines, true, nil
}

// AreaReport presents the same ordered study values as Markdown and JSON.
type AreaReport struct {
	Area     string
	Markdown string
	Rows     []AreaReportRow
}

type AreaReportRow struct {
	Area         string `json:"area"`
	Name         string `json:"name"`
	Host         string `json:"host"`
	License      string `json:"license"`
	Stars        string `json:"stars"`
	LastActivity string `json:"lastActivity"`
	Archived     string `json:"archived"`
	Stale        string `json:"stale"`
	CloneCommit  string `json:"cloneCommit"`
	Disposition  string `json:"disposition"`
}

func reportValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

func studyRow(s OSSRepositoryStudy) AreaReportRow {
	license := s.LicenseSPDX
	if license == "" {
		license = s.CloneLicense
	}
	row := AreaReportRow{
		Area: reportValue(s.Area), Name: s.Name, Host: s.Host,
		License: reportValue(license), Stars: "unknown", LastActivity: reportValue(s.LastActivityAt),
		Archived: "unknown", Stale: "unknown", CloneCommit: reportValue(s.CloneCommit),
		Disposition: s.Disposition,
	}
	if s.Stars != nil {
		row.Stars = strconv.Itoa(*s.Stars)
	}
	if s.Archived || (s.MetadataRefreshedAt != "" && !s.ArchivedUnknown) {
		row.Archived = strconv.FormatBool(s.Archived)
	}
	if s.Stale || s.LastActivityAt != "" {
		row.Stale = strconv.FormatBool(s.Stale)
	}
	return row
}

// BuildAreaReport compares one area or groups all studies by area, then name.
func BuildAreaReport(projectPath string, registry Registry, area string) (AreaReport, error) {
	items, err := registry.List()
	if err != nil {
		return AreaReport{}, err
	}
	report := AreaReport{Area: area, Rows: []AreaReportRow{}}
	var b strings.Builder
	const header = "| Name | Host | License | Stars | Last activity | Archived | Stale | Cloned commit | Disposition |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n"
	if area == "" {
		b.WriteString("# OSS report\n")
		// List already orders studies by name.
		sort.SliceStable(items, func(i, j int) bool { return items[i].Area < items[j].Area })
	} else {
		fmt.Fprintf(&b, "# OSS report: %s\n\n%s", area, header)
	}
	for i, item := range items {
		if area != "" && item.Area != area {
			continue
		}
		row := studyRow(item)
		report.Rows = append(report.Rows, row)
		if area == "" && (i == 0 || items[i-1].Area != item.Area) {
			fmt.Fprintf(&b, "\n## %s\n\n%s", row.Area, header)
		}
		for _, value := range []string{row.Name, row.Host, row.License, row.Stars, row.LastActivity, row.Archived, row.Stale, row.CloneCommit, row.Disposition} {
			fmt.Fprintf(&b, "| %s ", escapeMarkdownCell(value))
		}
		b.WriteString("|\n")
	}
	report.Markdown = b.String()
	return report, nil
}
