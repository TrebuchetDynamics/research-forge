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
	Source       string   `json:"source"`
	Rank         int      `json:"rank"`
	Host         string   `json:"host"`
	FullName     string   `json:"full_name"`
	URL          string   `json:"url"`
	Description  string   `json:"description"`
	License      string   `json:"license"`
	Stars        *int     `json:"stars"`
	Forks        *int     `json:"forks"`
	LastActivity string   `json:"last_activity"`
	Archived     *bool    `json:"archived"`
	Language     string   `json:"language"`
	Topics       []string `json:"topics"`
}

type Forge interface {
	Search(context.Context, string, int) ([]Repository, error)
}

type forgeClient struct {
	client transport.HTTPClient
	token  string
}
type githubForge struct{ forgeClient }
type gitlabForge struct{ forgeClient }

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
	default:
		return nil
	}
	client := forgeClient{token: token, client: transport.NewHTTPClient(transport.HTTPClientOptions{
		BaseURL: base, Headers: headers, UserAgent: "ResearchForge", MaxRetries: 2, MaxRetryAfter: time.Minute,
		// Never forward forge credentials to a redirect target.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})}
	if source == "github" {
		return githubForge{client}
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

func (g githubForge) Search(ctx context.Context, query string, limit int) ([]Repository, error) {
	data, err := g.get(ctx, "/search/repositories", map[string]string{"q": query, "per_page": strconv.Itoa(limit)})
	if err != nil {
		return nil, err
	}
	var response struct {
		Items []struct {
			FullName    string `json:"full_name"`
			URL         string `json:"html_url"`
			Description string `json:"description"`
			License     struct {
				SPDX string `json:"spdx_id"`
			} `json:"license"`
			Stars    *int     `json:"stargazers_count"`
			Forks    *int     `json:"forks_count"`
			Pushed   string   `json:"pushed_at"`
			Updated  string   `json:"updated_at"`
			Archived *bool    `json:"archived"`
			Language string   `json:"language"`
			Topics   []string `json:"topics"`
		} `json:"items"`
	}
	if json.Unmarshal(data, &response) != nil || response.Items == nil {
		return nil, fmt.Errorf("invalid repository search response")
	}
	rows := make([]Repository, 0, len(response.Items))
	for _, r := range response.Items {
		activity := r.Pushed
		if activity == "" {
			activity = r.Updated
		}
		rows = append(rows, g.redact(Repository{
			FullName: r.FullName, URL: r.URL, Description: r.Description, License: r.License.SPDX,
			Stars: r.Stars, Forks: r.Forks, LastActivity: activity, Archived: r.Archived,
			Language: r.Language, Topics: r.Topics,
		}))
	}
	return rows, nil
}

func (g gitlabForge) Search(ctx context.Context, query string, limit int) ([]Repository, error) {
	data, err := g.get(ctx, "/api/v4/projects", map[string]string{"search": query, "order_by": "similarity", "per_page": strconv.Itoa(limit)})
	if err != nil {
		return nil, err
	}
	var projects []struct {
		FullName    string   `json:"path_with_namespace"`
		URL         string   `json:"web_url"`
		Description string   `json:"description"`
		Stars       *int     `json:"star_count"`
		Forks       *int     `json:"forks_count"`
		Activity    string   `json:"last_activity_at"`
		Archived    *bool    `json:"archived"`
		Language    string   `json:"language"`
		Topics      []string `json:"topics"`
	}
	if json.Unmarshal(data, &projects) != nil || projects == nil {
		return nil, fmt.Errorf("invalid project search response")
	}
	rows := make([]Repository, 0, len(projects))
	for _, r := range projects {
		rows = append(rows, g.redact(Repository{
			FullName: r.FullName, URL: r.URL, Description: r.Description,
			Stars: r.Stars, Forks: r.Forks, LastActivity: r.Activity, Archived: r.Archived,
			Language: r.Language, Topics: r.Topics,
		}))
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
