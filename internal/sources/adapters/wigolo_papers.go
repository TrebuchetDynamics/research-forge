package adapters

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
)

// WigoloPaperConnector projects web hits without retrieving their targets.
type WigoloPaperConnector struct{ client *Wigolo }

func NewWigoloPaperConnector(client *Wigolo) *WigoloPaperConnector {
	return &WigoloPaperConnector{client: client}
}

func (*WigoloPaperConnector) Name() string { return "wigolo" }

func (c *WigoloPaperConnector) Search(ctx context.Context, q core.SourceQuery) (core.SourceResponse, error) {
	var zero core.SourceResponse
	if len(q.Filters) != 0 || q.PageCursor != "" {
		return zero, errors.New("Wigolo does not support filters or cursors")
	}
	if c.client == nil {
		return zero, errors.New("set RFORGE_WIGOLO_URL to an HTTP loopback IP and port")
	}
	query, err := (core.WebQuery{Query: q.Terms, Category: "papers", Limit: min(q.Limit, 20)}).Normalize()
	if err != nil {
		return zero, err
	}
	reply, err := c.client.Search(ctx, query)
	if err != nil {
		return zero, err
	}
	switch reply.Status {
	case "failed":
		return zero, errors.New("Wigolo search failed")
	case "empty":
		if reply.Reason != "no_results" || reply.Results == nil || len(reply.Results) != 0 {
			return zero, core.ErrMalformedWebResponse
		}
	case "ok", "partial":
		if len(reply.Results) == 0 || len(reply.Results) > query.Limit ||
			(reply.Status == "ok" && reply.Reason != "") ||
			(reply.Status == "partial" && reply.Reason != "some_engines_failed") {
			return zero, core.ErrMalformedWebResponse
		}
	default:
		return zero, core.ErrMalformedWebResponse
	}
	diag := &core.WigoloDiagnostics{Status: reply.Status, Reason: reply.Reason, EffectiveLimit: query.Limit}
	response := core.SourceResponse{Wigolo: diag}
	for _, hit := range reply.Results {
		title := strings.TrimSpace(hit.Title)
		ids := wigoloIdentifiers(hit.URL)
		if title == "" || ids == (core.Identifiers{}) {
			diag.Discarded++
			continue
		}
		response.Records = append(response.Records, core.SourceRecord{
			Source: c.Name(), SourceID: cmp.Or(ids.DOI, ids.ArXivID), Title: title, Identifiers: ids,
			URLs: []string{hit.URL}, Metadata: map[string]string{"url": hit.URL, "status": reply.Status},
		})
	}
	return response, nil
}

var (
	wigoloDOIPath   = regexp.MustCompile(`^/10\.[0-9]{4,9}/[^\s\v\p{Z}\x{85}]+$`)
	wigoloArXivPath = regexp.MustCompile(`^/abs/[0-9]{2}(0[1-9]|1[0-2])\.[0-9]{4,5}(v[0-9]+)?$`)
)

func wigoloIdentifiers(raw string) core.Identifiers {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return core.Identifiers{}
	}
	switch strings.ToLower(u.Host) {
	case "doi.org":
		if wigoloDOIPath.MatchString(u.Path) {
			return core.Identifiers{DOI: fields.NormalizeDOI(strings.TrimPrefix(u.Path, "/"))}
		}
	case "arxiv.org":
		if wigoloArXivPath.MatchString(u.Path) {
			return core.Identifiers{ArXivID: fields.NormalizeArXivID(strings.TrimPrefix(u.Path, "/abs/"))}
		}
	}
	return core.Identifiers{}
}
