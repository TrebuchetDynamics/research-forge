package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/transport"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// CrossrefConnector searches Crossref works.
type CrossrefConnector struct {
	http transport.HTTPClient
}

// NewCrossrefConnector creates a Crossref source connector.
func NewCrossrefConnector(httpClient transport.HTTPClient) CrossrefConnector {
	return CrossrefConnector{http: httpClient}
}

// Name returns the connector source name.
func (CrossrefConnector) Name() string { return "crossref" }

// LookupDOI fetches one Crossref work by DOI and normalizes its metadata.
func (c CrossrefConnector) LookupDOI(ctx context.Context, doi string) (core.SourceRecord, string, error) {
	doi = fields.NormalizeDOI(doi)
	if doi == "" {
		return core.SourceRecord{}, "", fmt.Errorf("crossref DOI is required")
	}
	path := "/works/" + doi
	body, err := c.http.Get(ctx, path, map[string]string{})
	if err != nil {
		return core.SourceRecord{}, "", err
	}
	var payload crossrefWorkResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return core.SourceRecord{}, "", err
	}
	return sourceRecordFromCrossrefWork(payload.Message), "crossref:" + path, nil
}

// References fetches one Crossref work and normalizes its reference-list DOI/title entries.
func (c CrossrefConnector) References(ctx context.Context, doi string) (core.SourceResponse, error) {
	doi = fields.NormalizeDOI(doi)
	if doi == "" {
		return core.SourceResponse{}, fmt.Errorf("crossref DOI is required")
	}
	path := "/works/" + doi
	body, err := c.http.Get(ctx, path, map[string]string{})
	if err != nil {
		return core.SourceResponse{}, err
	}
	var payload crossrefWorkResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return core.SourceResponse{}, err
	}
	records := []core.SourceRecord{}
	for _, ref := range payload.Message.Reference {
		refDOI := fields.NormalizeDOI(ref.DOI)
		title := fields.CompactSpace(ref.ArticleTitle)
		if refDOI == "" && title == "" {
			continue
		}
		records = append(records, core.SourceRecord{Source: "crossref", SourceID: refDOI, Title: title, Identifiers: core.Identifiers{DOI: refDOI, CrossrefID: refDOI}, Metadata: map[string]string{"reference_key": strings.TrimSpace(ref.Key), "referenced_by_doi": doi}})
	}
	return core.SourceResponse{Records: records, RawRef: "crossref:" + path + "/references"}, nil
}

// Search queries Crossref works and normalizes results into SourceRecords.
func (c CrossrefConnector) Search(ctx context.Context, query core.SourceQuery) (core.SourceResponse, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 25
	}
	params := map[string]string{"query": query.Terms, "rows": strconv.Itoa(limit)}
	if filter := translateCrossrefFilter(query.Filters["filter"]); filter != "" {
		params["filter"] = filter
	}
	if query.PageCursor != "" {
		params["cursor"] = query.PageCursor
	}
	body, err := c.http.Get(ctx, "/works", params)
	if err != nil {
		return core.SourceResponse{}, err
	}
	var payload crossrefWorksResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return core.SourceResponse{}, err
	}
	records := make([]core.SourceRecord, 0, len(payload.Message.Items))
	for _, work := range payload.Message.Items {
		// Skip works without a DOI — they carry no usable identifier and
		// would fail PaperRecord normalization downstream.
		if fields.NormalizeDOI(work.DOI) == "" {
			continue
		}
		records = append(records, sourceRecordFromCrossrefWork(work))
	}
	return core.SourceResponse{Records: records, RawRef: rawCrossrefRef(params)}, nil
}

type crossrefWorksResponse struct {
	Message crossrefMessage `json:"message"`
}

type crossrefWorkResponse struct {
	Message crossrefWork `json:"message"`
}

type crossrefMessage struct {
	Items []crossrefWork `json:"items"`
}

type crossrefWork struct {
	DOI             string                        `json:"DOI"`
	Title           []string                      `json:"title"`
	Author          []crossrefAuthor              `json:"author"`
	Abstract        string                        `json:"abstract"`
	PublishedPrint  crossrefDateParts             `json:"published-print"`
	PublishedOnline crossrefDateParts             `json:"published-online"`
	Issued          crossrefDateParts             `json:"issued"`
	ContainerTitle  []string                      `json:"container-title"`
	Publisher       string                        `json:"publisher"`
	URL             string                        `json:"URL"`
	Type            string                        `json:"type"`
	ReferenceCount  int                           `json:"reference-count"`
	Reference       []crossrefReference           `json:"reference"`
	Funder          []crossrefFunder              `json:"funder"`
	License         []crossrefLicense             `json:"license"`
	Relation        map[string][]crossrefRelation `json:"relation"`
}

type crossrefAuthor struct {
	Given  string `json:"given"`
	Family string `json:"family"`
	Name   string `json:"name"`
	ORCID  string `json:"ORCID"`
}

// crossrefAuthors keeps personal and organizational contributors; an
// organization has only "name", which is kept as the family name.
func crossrefAuthors(contributors []crossrefAuthor) []library.Author {
	var authors []library.Author
	for _, c := range contributors {
		author := library.Author{Given: fields.CompactSpace(c.Given), Family: fields.CompactSpace(c.Family), ORCID: fields.NormalizeORCID(c.ORCID)}
		if author.Given == "" && author.Family == "" {
			author.Family = fields.CompactSpace(c.Name)
		}
		if author.Given == "" && author.Family == "" {
			continue
		}
		authors = append(authors, author)
	}
	return authors
}

// A tag counts as markup only when its name is a known HTML, JATS, Crossref
// face-markup or MathML element and any attributes have values. A bare "<" as
// in "p < 0.05" and most literal text such as "Vec<T>" therefore survive; a
// literal single letter that is also a tag name ("<b>", "<i>") does not.
const crossrefTagAttrs = `(?:\s+[A-Za-z_:][\w:.-]*\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'<>]+))*\s*/?>`

// Block elements separate words; inline elements sit inside them (CO<sub>2</sub>).
// Block tags are removed first, so the namespaced inline pattern sees only the
// JATS and MathML elements that are left.
var (
	crossrefBlockTagRe  = regexp.MustCompile(`(?i)</?(?:jats:)?(?:p|br|div|title|subtitle|sec|h[1-6]|li|ul|ol|list|list-item|tr|td|th)` + crossrefTagAttrs)
	crossrefInlineTagRe = regexp.MustCompile(`(?i)</?(?:(?:mml|jats):[a-z][a-z0-9-]*|(?:i|b|u|s|em|strong|sub|sup|inf|ovl|strike|sc|scp|span|font|tt|small|a|italic|bold|underline|overline|monospace|inline-formula|tex-math|named-content|styled-content|math|mi|mn|mo|mrow|msub|msup|msubsup|munder|mover|munderover|mtext|mfrac|msqrt|mroot|mstyle|mspace|mfenced|mtable|mtr|mtd|mmultiscripts|mprescripts|mphantom|mpadded|menclose|semantics|annotation|annotation-xml|ext-link|xref|uri|fn))` + crossrefTagAttrs)
)

func stripCrossrefMarkup(value string) string {
	return crossrefInlineTagRe.ReplaceAllString(crossrefBlockTagRe.ReplaceAllString(value, " "), "")
}

// crossrefTitle removes face markup from a deposited title. Some depositors
// entity-escape the markup itself ("&lt;p&gt;Title&lt;/p&gt;"), so tags are
// removed both before and after unescaping.
func crossrefTitle(value string) string {
	for range 2 {
		value = html.UnescapeString(stripCrossrefMarkup(value))
	}
	return fields.CompactSpace(stripCrossrefMarkup(value))
}

type crossrefReference struct {
	DOI          string `json:"DOI"`
	ArticleTitle string `json:"article-title"`
	Key          string `json:"key"`
}

type crossrefFunder struct {
	Name  string   `json:"name"`
	DOI   string   `json:"DOI"`
	Award []string `json:"award"`
}

type crossrefLicense struct {
	URL string `json:"URL"`
}

type crossrefRelation struct {
	ID         string `json:"id"`
	IDType     string `json:"id-type"`
	AssertedBy string `json:"asserted-by"`
}

type crossrefDateParts struct {
	DateParts [][]int `json:"date-parts"`
}

func sourceRecordFromCrossrefWork(work crossrefWork) core.SourceRecord {
	doi := fields.NormalizeDOI(work.DOI)
	return core.SourceRecord{
		Source:   "crossref",
		SourceID: doi,
		Title:    crossrefTitle(firstString(work.Title)),
		Identifiers: core.Identifiers{
			DOI:        doi,
			CrossrefID: doi,
		},
		Authors:    crossrefAuthors(work.Author),
		Year:       crossrefYear(work),
		Abstract:   stripSimpleJATS(work.Abstract),
		Venue:      firstString(work.ContainerTitle),
		Publisher:  strings.TrimSpace(work.Publisher),
		URLs:       fields.NonEmptyStrings(work.URL),
		License:    firstCrossrefLicenseURL(work.License),
		OpenAccess: len(work.License) > 0,
		Metadata: map[string]string{
			"publication_dates": crossrefPublicationDates(work),
			"type":              strings.TrimSpace(work.Type),
			"reference_count":   strconv.Itoa(work.ReferenceCount),
			"reference_dois":    strings.Join(crossrefReferenceDOIs(work.Reference), "; "),
			"funders":           strings.Join(crossrefFunders(work.Funder), "; "),
			"funder_awards":     strings.Join(crossrefFunderAwards(work.Funder), "; "),
			"relations":         strings.Join(crossrefRelations(work.Relation), "; "),
		},
	}
}

// Preserve the precision of each public date; the benchmark's independent
// guard uses the earliest documented date, never a gold-provided date.
func crossrefPublicationDates(work crossrefWork) string {
	dates := []string{}
	for _, d := range []crossrefDateParts{work.PublishedOnline, work.PublishedPrint, work.Issued} {
		if s := d.dateString(); s != "" {
			dates = append(dates, s)
		}
	}
	return strings.Join(dates, ";")
}

func (d crossrefDateParts) dateString() string {
	if len(d.DateParts) == 0 || len(d.DateParts[0]) == 0 {
		return ""
	}
	parts := d.DateParts[0]
	s := fmt.Sprintf("%04d", parts[0])
	if len(parts) > 1 {
		s += fmt.Sprintf("-%02d", parts[1])
	}
	if len(parts) > 2 {
		s += fmt.Sprintf("-%02d", parts[2])
	}
	return s
}

func firstCrossrefLicenseURL(licenses []crossrefLicense) string {
	for _, license := range licenses {
		if strings.TrimSpace(license.URL) != "" {
			return strings.TrimSpace(license.URL)
		}
	}
	return ""
}

func crossrefReferenceDOIs(references []crossrefReference) []string {
	out := []string{}
	for _, ref := range references {
		if doi := fields.NormalizeDOI(ref.DOI); doi != "" {
			out = append(out, doi)
		}
	}
	return out
}

func crossrefFunders(funders []crossrefFunder) []string {
	out := []string{}
	for _, funder := range funders {
		name := fields.CompactSpace(funder.Name)
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func crossrefFunderAwards(funders []crossrefFunder) []string {
	out := []string{}
	for _, funder := range funders {
		name := fields.CompactSpace(funder.Name)
		for _, award := range funder.Award {
			award = strings.TrimSpace(award)
			if award == "" {
				continue
			}
			if name != "" {
				out = append(out, name+":"+award)
			} else {
				out = append(out, award)
			}
		}
	}
	return out
}

func crossrefRelations(relations map[string][]crossrefRelation) []string {
	out := []string{}
	for relationType, items := range relations {
		relationType = strings.TrimSpace(relationType)
		for _, item := range items {
			id := strings.TrimSpace(item.ID)
			if relationType != "" && id != "" {
				out = append(out, relationType+":"+id)
			}
		}
	}
	return out
}

func rawCrossrefRef(params map[string]string) string {
	values := url.Values{}
	for key, value := range params {
		values.Set(key, value)
	}
	return "crossref:/works?" + values.Encode()
}

func firstString(values []string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return fields.CompactSpace(value)
		}
	}
	return ""
}

func crossrefYear(work crossrefWork) int {
	for _, date := range []crossrefDateParts{work.PublishedPrint, work.PublishedOnline, work.Issued} {
		if len(date.DateParts) > 0 && len(date.DateParts[0]) > 0 {
			return date.DateParts[0][0]
		}
	}
	return 0
}

// translateCrossrefFilter converts a comma-separated filter string that may
// contain OpenAlex-format tokens into Crossref-native filter syntax. Tokens
// with no Crossref equivalent are dropped rather than forwarded, which prevents
// HTTP 400 responses when CLI flags like --from-year or --preset are used with
// --source crossref.
func translateCrossrefFilter(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var out []string
	for _, token := range strings.Split(raw, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		// OpenAlex: from_publication_date:YYYY-MM-DD → Crossref: from-pub-date:YYYY
		if after, ok := strings.CutPrefix(token, "from_publication_date:"); ok {
			if year := dateYear(after); year != "" {
				out = append(out, "from-pub-date:"+year)
			}
			continue
		}
		// OpenAlex: to_publication_date:YYYY-MM-DD → Crossref: until-pub-date:YYYY
		if after, ok := strings.CutPrefix(token, "to_publication_date:"); ok {
			if year := dateYear(after); year != "" {
				out = append(out, "until-pub-date:"+year)
			}
			continue
		}
		// OpenAlex type:article → Crossref type:journal-article
		if token == "type:article" {
			out = append(out, "type:journal-article")
			continue
		}
		// Drop OpenAlex-only filters that have no Crossref equivalent.
		if strings.HasPrefix(token, "is_oa:") ||
			strings.HasPrefix(token, "open_access.") ||
			strings.HasPrefix(token, "concepts.id:") {
			continue
		}
		// Pass native Crossref filter tokens through unchanged.
		out = append(out, token)
	}
	return strings.Join(out, ",")
}

// dateYear extracts the four-digit year from YYYY-MM-DD or plain YYYY.
func dateYear(s string) string {
	if len(s) >= 4 {
		year := s[:4]
		if _, err := strconv.Atoi(year); err == nil {
			return year
		}
	}
	return ""
}

func stripSimpleJATS(value string) string {
	return fields.CompactSpace(fields.HTMLTagRe.ReplaceAllString(value, " "))
}

type crossrefUpdate struct {
	DOI     string            `json:"DOI"`
	Type    string            `json:"type"`
	Source  string            `json:"source"`
	Updated crossrefDateParts `json:"updated"`
}

// PublicationNotices resolves only the requested work, never the related DOIs.
func (c CrossrefConnector) PublicationNotices(ctx context.Context, doi string) ([]library.PublicationNotice, error) {
	doi = library.NoticeDOI(doi)
	if doi == "" {
		return nil, fmt.Errorf("invalid Crossref DOI")
	}
	body, err := c.http.Get(ctx, "/works/"+doi, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Message struct {
			DOI       string           `json:"DOI"`
			UpdatedBy []crossrefUpdate `json:"updated-by"`
			UpdateTo  []crossrefUpdate `json:"update-to"`
		} `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	work := payload.Message
	if work.DOI != "" && library.NoticeDOI(work.DOI) != doi {
		return nil, fmt.Errorf("Crossref returned a different DOI")
	}
	digest := library.NoticeDigest(body)
	var notices []library.PublicationNotice
	add := func(u crossrefUpdate, original, notice string) {
		source := "crossref"
		if u.Source != "" {
			source += ":" + u.Source
		}
		notices = append(notices, library.PublicationNotice{
			OriginalDOI: original, NoticeID: notice, Type: u.Type,
			Date: u.Updated.dateString(), Source: source, EvidenceDigest: digest,
		})
	}
	for _, u := range work.UpdatedBy {
		add(u, work.DOI, u.DOI)
	}
	for _, u := range work.UpdateTo {
		add(u, u.DOI, work.DOI)
	}
	return notices, nil
}
