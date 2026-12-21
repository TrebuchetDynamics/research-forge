package oss

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/sources/transport"
)

// Pointers distinguish missing forge metadata from zero counts and false.
type Repository struct {
	Source        string   `json:"source"`
	Rank          int      `json:"rank"`
	Host          string   `json:"host"`
	FullName      string   `json:"full_name"`
	URL           string   `json:"url"`
	Description   string   `json:"description"`
	License       string   `json:"license"`
	Stars         *int     `json:"stars"`
	Forks         *int     `json:"forks"`
	LastActivity  string   `json:"last_activity"`
	Archived      *bool    `json:"archived"`
	DefaultBranch string   `json:"-"`
	Language      string   `json:"language"`
	Topics        []string `json:"topics"`
}

type Forge interface {
	Fetch(context.Context, string) (Repository, error)
	Search(context.Context, string, int) ([]Repository, error)
}

type forgeClient struct {
	client transport.HTTPClient
	token  string
}
type githubForge struct{ forgeClient }
type gitlabForge struct{ forgeClient }

// forgejoForge speaks the Forgejo and Gitea API that Codeberg serves.
type forgejoForge struct{ forgeClient }

// forgeHosts maps a public forge host to its source name.
var forgeHosts = map[string]string{"github.com": "github", "gitlab.com": "gitlab", "codeberg.org": "codeberg"}

// Keep credentials out of records and diagnostics even if an endpoint echoes a header.
func (c forgeClient) get(ctx context.Context, path string, params map[string]string) ([]byte, error) {
	data, err := c.client.Get(ctx, path, params)
	if err != nil && c.token != "" {
		return nil, fmt.Errorf("%s", strings.ReplaceAll(err.Error(), c.token, "[redacted]"))
	}
	return data, err
}

// Redact after decoding: JSON escapes can hide a reflected token on the wire.
func (c forgeClient) redact(r Repository) Repository {
	if c.token == "" {
		return r
	}
	clean := func(s string) string { return strings.ReplaceAll(s, c.token, "[redacted]") }
	r.FullName = clean(r.FullName)
	r.URL = clean(r.URL)
	r.Description = clean(r.Description)
	r.License = clean(r.License)
	r.LastActivity = clean(r.LastActivity)
	r.DefaultBranch = clean(r.DefaultBranch)
	r.Language = clean(r.Language)
	for i := range r.Topics {
		r.Topics[i] = clean(r.Topics[i])
	}
	return r
}

func NewForge(source string) Forge {
	prefix := "RFORGE_" + strings.ToUpper(source)
	base := os.Getenv(prefix + "_URL")
	token := strings.TrimSpace(os.Getenv(prefix + "_TOKEN"))
	headers := map[string]string{}
	switch source {
	case "github":
		if base == "" {
			base = "https://api.github.com"
		}
		if token != "" {
			headers["Authorization"] = "Bearer " + token
		}
	case "gitlab":
		if base == "" {
			base = "https://gitlab.com"
		}
		headers["PRIVATE-TOKEN"] = token
	case "codeberg":
		if base == "" {
			base = "https://codeberg.org"
		}
		if token != "" {
			headers["Authorization"] = "token " + token
		}
	default:
		return nil
	}
	client := forgeClient{token: token, client: transport.NewHTTPClient(transport.HTTPClientOptions{
		BaseURL: base, Headers: headers, UserAgent: "ResearchForge", MaxRetries: 2, MaxRetryAfter: time.Minute,
		// Never forward forge credentials to a redirect target.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})}
	switch source {
	case "github":
		return githubForge{client}
	case "codeberg":
		return forgejoForge{client}
	}
	return gitlabForge{client}
}

func SearchForge(ctx context.Context, forge Forge, source, query string, limit int) ([]Repository, error) {
	rows, err := forge.Search(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	rows = rows[:min(limit, len(rows))]
	for i := range rows {
		rows[i].Source = source
		rows[i].Rank = i + 1
		if u, err := url.Parse(rows[i].URL); err == nil {
			rows[i].Host = u.Host
		}
	}
	return rows, nil
}

type githubRepo struct {
	FullName    string `json:"full_name"`
	URL         string `json:"html_url"`
	Description string `json:"description"`
	License     struct {
		SPDX string `json:"spdx_id"`
	} `json:"license"`
	Stars         *int     `json:"stargazers_count"`
	Forks         *int     `json:"forks_count"`
	Pushed        string   `json:"pushed_at"`
	Updated       string   `json:"updated_at"`
	Archived      *bool    `json:"archived"`
	Language      string   `json:"language"`
	Topics        []string `json:"topics"`
	DefaultBranch string   `json:"default_branch"`
}

func (r githubRepo) repository() Repository {
	activity := r.Pushed
	if activity == "" {
		activity = r.Updated
	}
	return Repository{
		FullName: r.FullName, URL: r.URL, Description: r.Description, License: r.License.SPDX,
		Stars: r.Stars, Forks: r.Forks, LastActivity: activity, Archived: r.Archived,
		Language: r.Language, Topics: r.Topics, DefaultBranch: r.DefaultBranch,
	}
}

func (g githubForge) Fetch(ctx context.Context, path string) (Repository, error) {
	data, err := g.get(ctx, "/repos/"+path, nil)
	if err != nil {
		return Repository{}, err
	}
	var r *githubRepo
	if json.Unmarshal(data, &r) != nil || r == nil {
		return Repository{}, fmt.Errorf("invalid github repository response")
	}
	return g.redact(r.repository()), nil
}

func (g githubForge) Search(ctx context.Context, query string, limit int) ([]Repository, error) {
	data, err := g.get(ctx, "/search/repositories", map[string]string{"q": query, "per_page": strconv.Itoa(limit)})
	if err != nil {
		return nil, err
	}
	var response struct {
		Items []githubRepo `json:"items"`
	}
	if json.Unmarshal(data, &response) != nil || response.Items == nil {
		return nil, fmt.Errorf("invalid repository search response")
	}
	rows := make([]Repository, 0, len(response.Items))
	for _, r := range response.Items {
		rows = append(rows, g.redact(r.repository()))
	}
	return rows, nil
}

type gitlabProject struct {
	FullName      string   `json:"path_with_namespace"`
	URL           string   `json:"web_url"`
	Description   string   `json:"description"`
	Stars         *int     `json:"star_count"`
	Forks         *int     `json:"forks_count"`
	Activity      string   `json:"last_activity_at"`
	Archived      *bool    `json:"archived"`
	Language      string   `json:"language"`
	Topics        []string `json:"topics"`
	DefaultBranch string   `json:"default_branch"`
	License       struct {
		Key string `json:"key"`
	} `json:"license"`
}

func (r gitlabProject) repository() Repository {
	return Repository{
		FullName: r.FullName, URL: r.URL, Description: r.Description, License: spdxFromLicenseKey(r.License.Key),
		Stars: r.Stars, Forks: r.Forks, LastActivity: r.Activity, Archived: r.Archived,
		Language: r.Language, Topics: r.Topics, DefaultBranch: r.DefaultBranch,
	}
}

func (g gitlabForge) Fetch(ctx context.Context, path string) (Repository, error) {
	data, err := g.get(ctx, "/api/v4/projects/"+url.PathEscape(path), map[string]string{"license": "true"})
	if err != nil {
		return Repository{}, err
	}
	var r *gitlabProject
	if json.Unmarshal(data, &r) != nil || r == nil {
		return Repository{}, fmt.Errorf("invalid gitlab repository response")
	}
	return g.redact(r.repository()), nil
}

func (g gitlabForge) Search(ctx context.Context, query string, limit int) ([]Repository, error) {
	data, err := g.get(ctx, "/api/v4/projects", map[string]string{"search": query, "order_by": "similarity", "per_page": strconv.Itoa(limit)})
	if err != nil {
		return nil, err
	}
	var projects []gitlabProject
	if json.Unmarshal(data, &projects) != nil || projects == nil {
		return nil, fmt.Errorf("invalid project search response")
	}
	rows := make([]Repository, 0, len(projects))
	for _, r := range projects {
		rows = append(rows, g.redact(r.repository()))
	}
	return rows, nil
}

// GitLab names a licence by a lowercase key. Report the SPDX identifier that
// the other forges use; keep a key this table does not know.
var spdxByLicenseKey = map[string]string{
	"mit": "MIT", "apache-2.0": "Apache-2.0", "gpl-2.0": "GPL-2.0", "gpl-3.0": "GPL-3.0",
	"lgpl-2.1": "LGPL-2.1", "lgpl-3.0": "LGPL-3.0", "agpl-3.0": "AGPL-3.0",
	"bsd-2-clause": "BSD-2-Clause", "bsd-3-clause": "BSD-3-Clause", "mpl-2.0": "MPL-2.0",
	"isc": "ISC", "unlicense": "Unlicense", "cc0-1.0": "CC0-1.0", "cc-by-4.0": "CC-BY-4.0",
	"cc-by-sa-4.0": "CC-BY-SA-4.0", "epl-2.0": "EPL-2.0", "bsl-1.0": "BSL-1.0", "0bsd": "0BSD",
	"eupl-1.2": "EUPL-1.2", "wtfpl": "WTFPL", "zlib": "Zlib",
}

func spdxFromLicenseKey(key string) string {
	if spdx, ok := spdxByLicenseKey[strings.ToLower(key)]; ok {
		return spdx
	}
	return key
}

type forgejoRepo struct {
	FullName      string   `json:"full_name"`
	URL           string   `json:"html_url"`
	Description   string   `json:"description"`
	Stars         *int     `json:"stars_count"`
	Forks         *int     `json:"forks_count"`
	Updated       string   `json:"updated_at"`
	Archived      *bool    `json:"archived"`
	Language      string   `json:"language"`
	Topics        []string `json:"topics"`
	DefaultBranch string   `json:"default_branch"`
	Licenses      []string `json:"licenses"`
}

func (r forgejoRepo) repository() Repository {
	license := ""
	if len(r.Licenses) > 0 {
		license = r.Licenses[0]
	}
	return Repository{
		FullName: r.FullName, URL: r.URL, Description: r.Description, License: license,
		Stars: r.Stars, Forks: r.Forks, LastActivity: r.Updated, Archived: r.Archived,
		Language: r.Language, Topics: r.Topics, DefaultBranch: r.DefaultBranch,
	}
}

func (g forgejoForge) Fetch(ctx context.Context, path string) (Repository, error) {
	data, err := g.get(ctx, "/api/v1/repos/"+path, nil)
	if err != nil {
		return Repository{}, err
	}
	var r *forgejoRepo
	if json.Unmarshal(data, &r) != nil || r == nil {
		return Repository{}, fmt.Errorf("invalid codeberg repository response")
	}
	return g.redact(r.repository()), nil
}

func (g forgejoForge) Search(ctx context.Context, query string, limit int) ([]Repository, error) {
	data, err := g.get(ctx, "/api/v1/repos/search", map[string]string{"q": query, "limit": strconv.Itoa(limit)})
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []forgejoRepo `json:"data"`
	}
	if json.Unmarshal(data, &response) != nil || response.Data == nil {
		return nil, fmt.Errorf("invalid repository search response")
	}
	rows := make([]Repository, 0, len(response.Data))
	for _, r := range response.Data {
		rows = append(rows, g.redact(r.repository()))
	}
	return rows, nil
}

func RepositoryTable(source string, rows []Repository) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n| Rank | Repository | URL | Stars | License | Description |\n| ---: | --- | --- | ---: | --- | --- |\n", source)
	cell := func(s string) string { return escapeMarkdownCell(strings.Join(strings.Fields(s), " ")) }
	for _, r := range rows {
		stars := ""
		if r.Stars != nil {
			stars = strconv.Itoa(*r.Stars)
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s | %s | %s |\n", r.Rank, cell(r.FullName), cell(r.URL), stars, cell(r.License), cell(r.Description))
	}
	return b.String() + "\n"
}
