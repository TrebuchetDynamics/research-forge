package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/transport"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// OpenAlexConnector searches OpenAlex works.
type OpenAlexConnector struct {
	http transport.HTTPClient
}

// OpenAlexEntity is a normalized OpenAlex author or institution search result.
type OpenAlexEntity struct {
	Source      string            `json:"source"`
	SourceID    string            `json:"sourceId"`
	DisplayName string            `json:"displayName"`
	WorksCount  int               `json:"worksCount"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// NewOpenAlexConnector creates an OpenAlex source connector.
func NewOpenAlexConnector(httpClient transport.HTTPClient) OpenAlexConnector {
	if key := strings.TrimSpace(os.Getenv("RFORGE_OPENALEX_API_KEY")); key != "" {
		// Bearer authentication keeps credentials out of URLs and provenance.
		// Copy headers so a client reused for another source stays unchanged.
		headers := httpClient.Headers()
		for name := range headers {
			if strings.EqualFold(name, "Authorization") {
				delete(headers, name)
			}
		}
		headers["Authorization"] = "Bearer " + key
		httpClient = httpClient.WithHeaders(headers)
	}
	return OpenAlexConnector{http: httpClient}
}

// Name returns the connector source name.
func (OpenAlexConnector) Name() string { return "openalex" }

// Search queries OpenAlex works and normalizes results into SourceRecords.
func (c OpenAlexConnector) Search(ctx context.Context, query core.SourceQuery) (core.SourceResponse, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 25
	}
	params := map[string]string{"per-page": strconv.Itoa(limit)}
	if strings.TrimSpace(query.Terms) != "" {
		params["search"] = query.Terms
	}
	if filter := strings.TrimSpace(query.Filters["filter"]); filter != "" {
		params["filter"] = filter
	}
	if strings.TrimSpace(query.PageCursor) != "" {
		params["cursor"] = strings.TrimSpace(query.PageCursor)
	}
	payload, err := c.fetchWorks(ctx, params)
	if err != nil {
		return core.SourceResponse{}, err
	}
	records := make([]core.SourceRecord, 0, len(payload.Results))
	for _, work := range payload.Results {
		records = append(records, openAlexRecord(work))
	}
	return core.SourceResponse{Records: records, RawRef: rawOpenAlexRef(params), NextPageCursor: strings.TrimSpace(payload.Meta.NextCursor)}, nil
}

func (c OpenAlexConnector) fetchWorks(ctx context.Context, params map[string]string) (openAlexWorksResponse, error) {
	var payload openAlexWorksResponse
	body, err := c.http.Get(ctx, "/works", params)
	if err != nil {
		return payload, err
	}
	err = json.Unmarshal(body, &payload)
	return payload, err
}

func openAlexRecord(work openAlexWork) core.SourceRecord {
	openAlexID := normalizeOpenAlexID(work.ID)
	return core.SourceRecord{
		Source:   "openalex",
		SourceID: openAlexID,
		Title:    strings.TrimSpace(work.Title),
		Identifiers: core.Identifiers{
			DOI:        fields.NormalizeDOI(work.DOI),
			OpenAlexID: openAlexID,
			PMID:       strings.TrimPrefix(work.IDs.PMID, "https://pubmed.ncbi.nlm.nih.gov/"),
			PMCID:      strings.TrimPrefix(work.IDs.PMCID, "https://www.ncbi.nlm.nih.gov/pmc/articles/"),
		},
		Authors:    openAlexAuthors(work.Authorships),
		Abstract:   openAlexAbstract(work.AbstractInvertedIndex),
		Year:       work.PublicationYear,
		URLs:       fields.NonEmptyStrings(work.PrimaryLocation.LandingPageURL),
		License:    strings.TrimSpace(work.PrimaryLocation.License),
		OpenAccess: work.OpenAccess.IsOA,
		Metadata:   openAlexWorkMetadata(work),
	}
}

// SearchAuthors queries OpenAlex authors.
func (c OpenAlexConnector) SearchAuthors(ctx context.Context, query core.SourceQuery) ([]OpenAlexEntity, string, error) {
	return c.searchEntities(ctx, "/authors", "openalex-author", query)
}

// SearchInstitutions queries OpenAlex institutions.
func (c OpenAlexConnector) SearchInstitutions(ctx context.Context, query core.SourceQuery) ([]OpenAlexEntity, string, error) {
	return c.searchEntities(ctx, "/institutions", "openalex-institution", query)
}

// SearchConcepts queries OpenAlex concepts.
func (c OpenAlexConnector) SearchConcepts(ctx context.Context, query core.SourceQuery) ([]OpenAlexEntity, string, error) {
	return c.searchEntities(ctx, "/concepts", "openalex-concept", query)
}

func (c OpenAlexConnector) searchEntities(ctx context.Context, path, source string, query core.SourceQuery) ([]OpenAlexEntity, string, error) {
	limit := query.Limit
	if limit <= 0 {
		limit = 25
	}
	params := map[string]string{"per-page": strconv.Itoa(limit)}
	if strings.TrimSpace(query.Terms) != "" {
		params["search"] = query.Terms
	}
	body, err := c.http.Get(ctx, path, params)
	if err != nil {
		return nil, "", err
	}
	var payload openAlexEntitiesResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, "", err
	}
	entities := make([]OpenAlexEntity, 0, len(payload.Results))
	for _, result := range payload.Results {
		id := normalizeOpenAlexID(result.ID)
		entities = append(entities, OpenAlexEntity{Source: source, SourceID: id, DisplayName: fields.CompactSpace(result.DisplayName), WorksCount: result.WorksCount, Metadata: map[string]string{"ror": strings.TrimSpace(result.ROR), "country_code": strings.TrimSpace(result.CountryCode)}})
	}
	return entities, rawOpenAlexEntityRef(path, params), nil
}

type openAlexWorksResponse struct {
	Meta    openAlexMeta   `json:"meta"`
	Results []openAlexWork `json:"results"`
}

type openAlexEntitiesResponse struct {
	Results []openAlexEntityPayload `json:"results"`
}

type openAlexEntityPayload struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	WorksCount  int    `json:"works_count"`
	ROR         string `json:"ror"`
	CountryCode string `json:"country_code"`
}

type openAlexMeta struct {
	Count      *int   `json:"count"`
	NextCursor string `json:"next_cursor"`
}

type openAlexWork struct {
	IDs struct {
		PMID  string `json:"pmid"`
		PMCID string `json:"pmcid"`
	} `json:"ids"`
	ID              string                  `json:"id"`
	DOI             string                  `json:"doi"`
	Title           string                  `json:"title"`
	PublicationYear int                     `json:"publication_year"`
	PublicationDate string                  `json:"publication_date"`
	Type            string                  `json:"type"`
	OpenAccess      openAlexOpenAccess      `json:"open_access"`
	PrimaryLocation openAlexPrimaryLocation `json:"primary_location"`
	Concepts        []openAlexConcept       `json:"concepts"`
	RelatedWorks    []string                `json:"related_works"`
	ReferencedWorks []string                `json:"referenced_works"`
	PrimaryTopic    openAlexTopic           `json:"primary_topic"`
	Authorships     []openAlexAuthorship    `json:"authorships"`
	// OpenAlex publishes abstracts only as word -> positions.
	AbstractInvertedIndex map[string][]int `json:"abstract_inverted_index"`
}

type openAlexAuthorship struct {
	Author struct {
		DisplayName string `json:"display_name"`
		ORCID       string `json:"orcid"`
	} `json:"author"`
}

func openAlexAuthors(authorships []openAlexAuthorship) []library.Author {
	var authors []library.Author
	for _, authorship := range authorships {
		given, family := fields.SplitPersonName(authorship.Author.DisplayName)
		if given == "" && family == "" {
			continue
		}
		authors = append(authors, library.Author{Given: given, Family: family, ORCID: fields.NormalizeORCID(authorship.Author.ORCID)})
	}
	return authors
}

// openAlexAbstract restores reading order from the inverted index. Positions
// are sorted rather than used as slice indexes, so a malformed position cannot
// force a large allocation.
func openAlexAbstract(index map[string][]int) string {
	type placed struct {
		position int
		word     string
	}
	words := []placed{}
	for word, positions := range index {
		for _, position := range positions {
			words = append(words, placed{position, word})
		}
	}
	sort.Slice(words, func(i, j int) bool {
		if words[i].position != words[j].position {
			return words[i].position < words[j].position
		}
		return words[i].word < words[j].word
	})
	parts := make([]string, 0, len(words))
	for _, w := range words {
		parts = append(parts, w.word)
	}
	return fields.CompactSpace(strings.Join(parts, " "))
}

type openAlexOpenAccess struct {
	IsOA     bool   `json:"is_oa"`
	OAStatus string `json:"oa_status"`
}

type openAlexPrimaryLocation struct {
	LandingPageURL string `json:"landing_page_url"`
	License        string `json:"license"`
}

type openAlexConcept struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"display_name"`
	Score       float64 `json:"score"`
}

type openAlexTopic struct {
	DisplayName string              `json:"display_name"`
	Domain      openAlexTopicBucket `json:"domain"`
	Field       openAlexTopicBucket `json:"field"`
	Subfield    openAlexTopicBucket `json:"subfield"`
}

type openAlexTopicBucket struct {
	DisplayName string `json:"display_name"`
}

func openAlexWorkMetadata(work openAlexWork) map[string]string {
	metadata := map[string]string{
		"publication_date":     strings.TrimSpace(work.PublicationDate),
		"type":                 strings.TrimSpace(work.Type),
		"oa_status":            strings.TrimSpace(work.OpenAccess.OAStatus),
		"concepts":             strings.Join(openAlexConcepts(work.Concepts), "; "),
		"concept_ids":          strings.Join(openAlexConceptIDs(work.Concepts), "; "),
		"related_openalex_ids": strings.Join(normalizeOpenAlexIDs(work.RelatedWorks), "; "),
	}
	if len(work.Concepts) > 0 {
		metadata["top_concept"] = fields.CompactSpace(work.Concepts[0].DisplayName)
	}
	if topic := fields.CompactSpace(work.PrimaryTopic.DisplayName); topic != "" {
		metadata["topic"] = topic
	}
	if domain := fields.CompactSpace(work.PrimaryTopic.Domain.DisplayName); domain != "" {
		metadata["domain"] = domain
	}
	if field := fields.CompactSpace(work.PrimaryTopic.Field.DisplayName); field != "" {
		metadata["field"] = field
	}
	if subfield := fields.CompactSpace(work.PrimaryTopic.Subfield.DisplayName); subfield != "" {
		metadata["subfield"] = subfield
	}
	return metadata
}

func openAlexConcepts(concepts []openAlexConcept) []string {
	out := []string{}
	for _, concept := range concepts {
		name := fields.CompactSpace(concept.DisplayName)
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

func openAlexConceptIDs(concepts []openAlexConcept) []string {
	out := []string{}
	for _, concept := range concepts {
		id := normalizeOpenAlexID(concept.ID)
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

// RelatedWorks returns related OpenAlex work IDs as lightweight discovery records.
func (c OpenAlexConnector) RelatedWorks(ctx context.Context, workID string, limit int) (core.SourceResponse, error) {
	workID = normalizeOpenAlexID(workID)
	if workID == "" {
		return core.SourceResponse{}, fmt.Errorf("openalex work id is required")
	}
	if limit <= 0 {
		limit = 25
	}
	work, err := c.fetchWork(ctx, workID)
	if err != nil {
		return core.SourceResponse{}, err
	}
	records := []core.SourceRecord{}
	for _, relatedID := range normalizeOpenAlexIDs(work.RelatedWorks) {
		records = append(records, core.SourceRecord{Source: "openalex", SourceID: relatedID, Title: relatedID, Identifiers: core.Identifiers{OpenAlexID: relatedID}, Metadata: map[string]string{"discovery": "related_work", "related_to": workID}})
		if len(records) >= limit {
			break
		}
	}
	return core.SourceResponse{Records: records, RawRef: fmt.Sprintf("openalex:/works/%s/related?limit=%d", workID, limit)}, nil
}

// OpenAlexGraphQuery describes an OpenAlex citation graph expansion.
type OpenAlexGraphQuery struct {
	WorkID      string
	MaxAPICalls int
	Limit       int
	Direction   core.SemanticScholarGraphDirection
}

// ExpandCitationGraph fetches OpenAlex references, citations, or both for one work.
func (c OpenAlexConnector) ExpandCitationGraph(ctx context.Context, query OpenAlexGraphQuery) (core.CitationGraphExpansion, error) {
	inputID := normalizeOpenAlexID(query.WorkID)
	if inputID == "" {
		return core.CitationGraphExpansion{}, fmt.Errorf("openalex work id is required")
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 25
	}
	direction := query.Direction
	if direction == "" {
		direction = core.SemanticScholarDirectionBoth
	}

	references := direction == core.SemanticScholarDirectionReferences || direction == core.SemanticScholarDirectionBoth
	workID := inputID
	expansion := core.CitationGraphExpansion{StopReason: core.StopCompleted, Records: map[string]core.SourceRecord{}}
	// A DOI needs resolving even for citations alone, since cites: takes a work ID.
	var work openAlexWork
	if references || looksLikeDOI(inputID) {
		var err error
		expansion.RequestsUsed++
		work, err = c.fetchWork(ctx, inputID)
		if err != nil {
			return core.CitationGraphExpansion{}, err
		}
		seed := openAlexRecord(work)
		expansion.SeedRecord = &seed
		if looksLikeDOI(inputID) && seed.SourceID != "" {
			workID = seed.SourceID
		}
	}
	expansion.SeedID = workID
	expansion.RawRef = rawOpenAlexGraphRef(workID, direction, limit)
	if references {
		if work.ReferencedWorks != nil {
			expansion.ReferenceTotal = new(len(work.ReferencedWorks))
		}
		var refs []string
		for _, ref := range normalizeOpenAlexIDs(work.ReferencedWorks) {
			if _, exists := expansion.Records[ref]; !exists {
				refs = append(refs, ref)
			}
			expansion.Edges = append(expansion.Edges, core.CitationEdge{SourceID: workID, TargetID: ref})
			expansion.Records[ref] = core.SourceRecord{Source: "openalex", SourceID: ref, Identifiers: core.Identifiers{OpenAlexID: ref}, Metadata: map[string]string{"graph_role": "reference"}}
			if len(expansion.Records) >= limit {
				break
			}
		}
		// Leave room for the citing-work lookup when the caller set a request cap.
		reserved := 0
		if direction == core.SemanticScholarDirectionBoth {
			reserved = 1
		}
		for batch := range slices.Chunk(refs, 50) {
			if query.MaxAPICalls > 0 && expansion.RequestsUsed+reserved >= query.MaxAPICalls {
				break
			}
			expansion.RequestsUsed++
			response, err := c.Search(ctx, core.SourceQuery{Limit: len(batch), Filters: map[string]string{"filter": "openalex:" + strings.Join(batch, "|")}})
			if err != nil {
				return core.CitationGraphExpansion{}, err
			}
			for _, record := range response.Records {
				if _, kept := expansion.Records[record.SourceID]; kept {
					record.Metadata["graph_role"] = "reference"
					expansion.Records[record.SourceID] = record
				}
			}
		}
	}
	if direction == core.SemanticScholarDirectionCitations || direction == core.SemanticScholarDirectionBoth {
		expansion.RequestsUsed++
		response, err := c.fetchWorks(ctx, map[string]string{
			"filter":   "cites:" + workID,
			"per-page": strconv.Itoa(limit),
			"sort":     "cited_by_count:desc",
		})
		if err != nil {
			return core.CitationGraphExpansion{}, err
		}
		expansion.CitingTotal = response.Meta.Count
		for _, citing := range response.Results {
			record := openAlexRecord(citing)
			if record.SourceID == "" {
				continue
			}
			expansion.Edges = append(expansion.Edges, core.CitationEdge{SourceID: record.SourceID, TargetID: workID})
			expansion.Records[record.SourceID] = record
		}
	}
	return expansion, nil
}

func (c OpenAlexConnector) fetchWork(ctx context.Context, workID string) (openAlexWork, error) {
	if looksLikeDOI(workID) {
		return c.fetchWorkByDOI(ctx, workID)
	}
	body, err := c.http.Get(ctx, "/works/"+url.PathEscape(workID), map[string]string{})
	if err != nil {
		return openAlexWork{}, err
	}
	var work openAlexWork
	if err := json.Unmarshal(body, &work); err != nil {
		return openAlexWork{}, err
	}
	return work, nil
}

// fetchWorkByDOI looks up a work by DOI using a filter query, avoiding path-encoding issues.
func (c OpenAlexConnector) fetchWorkByDOI(ctx context.Context, doi string) (openAlexWork, error) {
	body, err := c.http.Get(ctx, "/works", map[string]string{"filter": "doi:" + doi, "per_page": "1"})
	if err != nil {
		return openAlexWork{}, err
	}
	var payload openAlexWorksResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return openAlexWork{}, err
	}
	if len(payload.Results) == 0 {
		return openAlexWork{}, fmt.Errorf("openalex: no work found for doi %s", doi)
	}
	return payload.Results[0], nil
}

// looksLikeDOI returns true for bare DOIs (starts with 10. and contains /).
func looksLikeDOI(value string) bool {
	return strings.HasPrefix(value, "10.") && strings.Contains(value, "/")
}

func rawOpenAlexGraphRef(workID string, direction core.SemanticScholarGraphDirection, limit int) string {
	return fmt.Sprintf("openalex:/works/%s/%s?limit=%d", workID, direction, limit)
}

func rawOpenAlexRef(params map[string]string) string {
	return rawOpenAlexEntityRef("/works", params)
}

func rawOpenAlexEntityRef(path string, params map[string]string) string {
	values := url.Values{}
	for key, value := range params {
		values.Set(key, value)
	}
	return fmt.Sprintf("openalex:%s?%s", path, values.Encode())
}

func normalizeOpenAlexIDs(values []string) []string {
	out := []string{}
	for _, value := range values {
		if id := normalizeOpenAlexID(value); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func normalizeOpenAlexID(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "https://openalex.org/")
	return value
}
