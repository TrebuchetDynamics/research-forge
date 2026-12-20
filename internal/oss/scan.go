package oss

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// TopicScan records metadata for a topic-oriented scan of an OSS repository.
type TopicScan struct {
	SchemaVersion string
	Repository    string
	Topic         string
	Path          string
}

// WriteTopicScan writes deterministic scan metadata without copying external source code.
func WriteTopicScan(projectPath, name, topic string) (TopicScan, error) {
	study, err := NewRepositoryStudy(RepositoryStudyInput{Name: name})
	if err != nil {
		return TopicScan{}, err
	}
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return TopicScan{}, fmt.Errorf("scan topic is required")
	}
	dir := filepath.Join(projectPath, "opensource", "scans", study.Name)
	scan := TopicScan{SchemaVersion: "1", Repository: study.Name, Topic: topic, Path: filepath.Join(dir, safeNoteName(topic)+".json")}
	data, err := json.MarshalIndent(scan, "", "  ")
	if err != nil {
		return TopicScan{}, err
	}
	data = append(data, '\n')
	return scan, writeOutput(scan.Path, data)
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
