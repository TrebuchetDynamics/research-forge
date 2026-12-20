package oss

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
)

var repoHostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]+)?$`)
var repoPartPattern = regexp.MustCompile(`^[A-Za-z0-9_.~-]+$`)

// RepositoryStudyInput is caller-provided OSS repository study metadata.
type RepositoryStudyInput struct {
	Disposition     string
	Name            string
	Area            string
	RefreshInterval string
	Archived        bool
	Stale           bool
}

// OSSRepositoryStudy tracks one external open-source repository under study.
type OSSRepositoryStudy struct {
	SchemaVersion   string
	Name            string
	Host            string
	URL             string
	Owner           string
	Repo            string
	ClonePath       string
	CloneURL        string
	CloneCommit     string
	ClonedAt        string
	CloneLicense    string
	Area            string
	RefreshInterval string
	Archived        bool
	Stale           bool

	Disposition         string
	DispositionReason   string   `json:",omitempty"`
	ArchivedUnknown     bool     `json:",omitempty"`
	Description         string   `json:",omitempty"`
	LicenseSPDX         string   `json:",omitempty"`
	Stars               *int     `json:",omitempty"`
	Forks               *int     `json:",omitempty"`
	LastActivityAt      string   `json:",omitempty"`
	DefaultBranch       string   `json:",omitempty"`
	Language            string   `json:",omitempty"`
	Topics              []string `json:",omitempty"`
	MetadataRefreshedAt string   `json:",omitempty"`
}

// ErrInvalidReference identifies invalid repository input before any clone or output.
var ErrInvalidReference = fmt.Errorf("repository must be owner/repo, host/path or https://host/path")

const defaultDisposition = "pattern-reference"

func validateDisposition(value string) error {
	if !validInventoryDisposition(value) || strings.TrimSpace(value) != value {
		return fmt.Errorf("invalid disposition %q: expected pattern-reference, adapter-only, integrate, needs-license-review or avoid", value)
	}
	return nil
}

// NewRepositoryStudy normalizes a GitHub shorthand or HTTPS forge reference.
func NewRepositoryStudy(input RepositoryStudyInput) (OSSRepositoryStudy, error) {
	if input.Disposition == "" {
		input.Disposition = defaultDisposition
	} else if err := validateDisposition(input.Disposition); err != nil {
		return OSSRepositoryStudy{}, err
	}
	ref := strings.TrimSpace(input.Name)
	if strings.Contains(ref, "..") {
		return OSSRepositoryStudy{}, ErrInvalidReference
	}
	host, path := "github.com", ref
	if strings.Count(ref, "/") > 1 {
		raw := strings.TrimPrefix(ref, "https://")
		host, path, _ = strings.Cut(raw, "/")
		host = strings.ToLower(host)
		if !repoHostPattern.MatchString(host) {
			return OSSRepositoryStudy{}, ErrInvalidReference
		}
		path = strings.TrimSuffix(path, ".git")
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 || (host == "github.com" && len(parts) != 2) || strings.HasSuffix(path, ".git") {
		return OSSRepositoryStudy{}, ErrInvalidReference
	}
	for _, part := range parts {
		if part == "." || !repoPartPattern.MatchString(part) {
			return OSSRepositoryStudy{}, ErrInvalidReference
		}
	}
	name := path
	if host != "github.com" {
		name = host + "/" + path
	}
	last := len(parts) - 1
	return OSSRepositoryStudy{
		SchemaVersion:   "1",
		Disposition:     input.Disposition,
		Name:            name,
		Host:            host,
		URL:             "https://" + host + "/" + path,
		Owner:           strings.Join(parts[:last], "/"),
		Repo:            parts[last],
		ClonePath:       filepath.Join("opensource", "clones", name),
		Area:            strings.TrimSpace(input.Area),
		RefreshInterval: strings.TrimSpace(input.RefreshInterval),
		Archived:        input.Archived,
		Stale:           input.Stale,
	}, nil
}

// Registry stores OSSRepositoryStudy records in a local JSON file.
type Registry struct {
	path string
}

// OpenRegistry opens a JSON-backed OSS registry.
func OpenRegistry(path string) (Registry, error) {
	if strings.TrimSpace(path) == "" {
		return Registry{}, fmt.Errorf("oss registry path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Registry{}, err
	}
	if info, err := os.Lstat(path); os.IsNotExist(err) {
		if err := writeRegistryFile(path, []byte("[]\n"), 0o644); err != nil {
			return Registry{}, err
		}
	} else if err != nil {
		return Registry{}, err
	} else if !info.Mode().IsRegular() {
		return Registry{}, fmt.Errorf("oss registry is not a regular file: %s", path)
	}
	return Registry{path: path}, nil
}

// Add inserts a repository study if not already present.
func (r Registry) Add(study OSSRepositoryStudy) error {
	items, err := r.List()
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Name == study.Name {
			return fmt.Errorf("oss repository already exists")
		}
	}
	items = append(items, study)
	return r.write(items)
}

// SetDisposition records a reviewer decision without changing forge or clone metadata.
func (r Registry) SetDisposition(name, disposition, reason string) error {
	if err := validateDisposition(disposition); err != nil {
		return err
	}
	items, err := r.List()
	if err != nil {
		return err
	}
	for i := range items {
		if items[i].Name == name {
			items[i].Disposition = disposition
			items[i].DispositionReason = reason
			return r.write(items)
		}
	}
	return fmt.Errorf("oss repository not found")
}

// RecordClone preserves existing study metadata or registers a new study.
func (r Registry) RecordClone(result CloneResult, clonedAt string) error {
	items, err := r.List()
	if err != nil {
		return err
	}
	i := 0
	for i < len(items) && items[i].Name != result.Name {
		i++
	}
	if i == len(items) {
		study, err := NewRepositoryStudy(RepositoryStudyInput{Name: result.Name})
		if err != nil {
			return err
		}
		items = append(items, study)
	}
	items[i].CloneURL = result.URL
	items[i].CloneCommit = result.Commit
	items[i].ClonedAt = clonedAt
	items[i].CloneLicense = result.License
	return r.write(items)
}

// RefreshMetadata stores scheduled refresh, stale, and archived metadata for a repository.
type RefreshMetadata struct {
	Fetch            bool
	StaleAfterMonths int
	RefreshInterval  string
	Stale            bool
	Archived         bool
}

// RefreshMetadata updates registry metadata for one repository.
func (r Registry) RefreshMetadata(name string, metadata RefreshMetadata) error {
	items, err := r.List()
	if err != nil {
		return err
	}
	for i := range items {
		study := &items[i]
		if study.Name != name {
			continue
		}
		if metadata.Fetch {
			if err := study.fetchMetadata(metadata.StaleAfterMonths); err != nil {
				return err
			}
		} else {
			study.RefreshInterval = strings.TrimSpace(metadata.RefreshInterval)
			study.Stale = metadata.Stale
			study.Archived = metadata.Archived
		}
		return r.write(items)
	}
	return fmt.Errorf("oss repository not found")
}

func (s *OSSRepositoryStudy) fetchMetadata(months int) error {
	var source string
	switch s.Host {
	case "github.com":
		source = "github"
	case "gitlab.com":
		source = "gitlab"
	default:
		return fmt.Errorf("unsupported forge host %q (expected github.com or gitlab.com)", s.Host)
	}
	repo, err := NewForge(source).Fetch(context.Background(), strings.TrimPrefix(s.Name, s.Host+"/"))
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if repo.LastActivity != "" {
		activity, err := time.Parse(time.RFC3339, repo.LastActivity)
		if err != nil {
			return fmt.Errorf("invalid last activity: %w", err)
		}
		s.Stale = activity.Before(now.AddDate(0, -months, 0))
	}
	// A partial response must not turn an unobserved archive status into false.
	if repo.Archived != nil {
		s.ArchivedUnknown = false
		s.Archived = *repo.Archived
	} else if s.MetadataRefreshedAt == "" && !s.Archived {
		s.ArchivedUnknown = true
	}
	s.Description = repo.Description
	s.LicenseSPDX = repo.License
	s.Stars = repo.Stars
	s.Forks = repo.Forks
	s.LastActivityAt = repo.LastActivity
	s.DefaultBranch = repo.DefaultBranch
	s.Language = repo.Language
	s.Topics = repo.Topics
	s.MetadataRefreshedAt = now.Format(time.RFC3339)
	return nil
}

// List returns repository studies sorted by name.
func (r Registry) List() ([]OSSRepositoryStudy, error) {
	info, err := os.Lstat(r.path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("oss registry is not a regular file: %s", r.path)
	}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return nil, err
	}
	var items []OSSRepositoryStudy
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Disposition == "" {
			items[i].Disposition = defaultDisposition
		}
		if items[i].Host == "" {
			items[i].Host = "github.com"
			items[i].URL = "https://github.com/" + items[i].Name
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func (r Registry) write(items []OSSRepositoryStudy) error {
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeRegistryFile(r.path, data, 0o644)
}

func writeRegistryFile(path string, data []byte, mode os.FileMode) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("oss registry is not a regular file: %s", path)
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	return filetxn.Replace(path, data, mode)
}

// ResolveClonePath returns the safe local clone location for a repository reference.
func ResolveClonePath(projectPath, name string) (string, error) {
	study, err := NewRepositoryStudy(RepositoryStudyInput{Name: name})
	if err != nil {
		return "", err
	}
	return study.resolveClonePath(projectPath)
}

func (study OSSRepositoryStudy) resolveClonePath(projectPath string) (string, error) {
	root := filepath.Clean(filepath.Join(projectPath, "opensource", "clones"))
	resolved := filepath.Clean(filepath.Join(projectPath, study.ClonePath))
	if resolved != root && !strings.HasPrefix(resolved, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("clone path escapes opensource/clones")
	}
	// A longer subgroup path can cross a symlink in an earlier checkout.
	current := root
	for _, part := range strings.Split(study.Name, "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("clone path contains a symlink: %s", current)
		}
	}
	return resolved, nil
}

// LicenseDetection describes a detected repository license file.
type LicenseDetection struct {
	Found bool
	Path  string
	Kind  string
}

// DetectLicenseFile detects common license files and a small set of license kinds.
func DetectLicenseFile(repoPath string) (LicenseDetection, error) {
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING"} {
		path := filepath.Join(repoPath, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return LicenseDetection{}, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return LicenseDetection{}, err
		}
		return LicenseDetection{Found: true, Path: path, Kind: detectLicenseKind(string(data))}, nil
	}
	return LicenseDetection{Found: false}, nil
}

func detectLicenseKind(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "mit license"):
		return "MIT"
	case strings.Contains(lower, "apache license"):
		return "Apache"
	case strings.Contains(lower, "gnu general public license"):
		return "GPL"
	default:
		return "unknown"
	}
}
