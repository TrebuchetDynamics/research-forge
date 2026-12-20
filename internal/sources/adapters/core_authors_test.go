package adapters

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/transport"
)

// The four scholarly-fast connectors feed title/abstract screening, so each
// search hit must carry who wrote the paper, not only what it is called.

func coreAuthorsClient(t *testing.T, body string) transport.HTTPClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return transport.NewHTTPClient(transport.HTTPClientOptions{BaseURL: server.URL, Timeout: time.Second})
}

func TestOpenAlexSearchKeepsAuthorsAndRebuildsAbstract(t *testing.T) {
	client := coreAuthorsClient(t, `{"results":[{
  "id":"https://openalex.org/W1","doi":"https://doi.org/10.1000/alce","title":"Text with citations","publication_year":2023,
  "authorships":[
    {"author":{"display_name":"Tianyu Gao","orcid":"https://orcid.org/0000-0002-1825-0097"}},
    {"author":{"display_name":"Jean-Luc van der Berg"}},
    {"author":{"display_name":"  "}}
  ],
  "abstract_inverted_index":{"Large":[0],"language":[1],"models":[2,5],"cite":[3],"other":[4]}
}]}`)
	response, err := NewOpenAlexConnector(client).Search(context.Background(), core.SourceQuery{Terms: "citations", Limit: 1})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if len(response.Records) != 1 {
		t.Fatalf("records = %#v", response.Records)
	}
	record := response.Records[0]
	wantAuthors := []library.Author{
		{Given: "Tianyu", Family: "Gao", ORCID: "0000-0002-1825-0097"},
		{Given: "Jean-Luc van der", Family: "Berg"},
	}
	if !reflect.DeepEqual(record.Authors, wantAuthors) {
		t.Errorf("authors = %#v, want %#v", record.Authors, wantAuthors)
	}
	if want := "Large language models cite other models"; record.Abstract != want {
		t.Errorf("abstract = %q, want %q", record.Abstract, want)
	}
}

func TestOpenAlexSearchLeavesAbstractEmptyWithoutInvertedIndex(t *testing.T) {
	client := coreAuthorsClient(t, `{"results":[{"id":"https://openalex.org/W2","title":"No abstract","abstract_inverted_index":null}]}`)
	response, err := NewOpenAlexConnector(client).Search(context.Background(), core.SourceQuery{Terms: "x", Limit: 1})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if len(response.Records) != 1 || response.Records[0].Abstract != "" || len(response.Records[0].Authors) != 0 {
		t.Fatalf("records = %#v", response.Records)
	}
}

func TestCrossrefSearchKeepsAuthorsAndCleansTitleMarkup(t *testing.T) {
	client := coreAuthorsClient(t, `{"message":{"items":[{
  "DOI":"10.2139/ssrn.1","title":["&lt;p&gt;Benchmarking &lt;i&gt;Hallucination&lt;/i&gt; &amp;amp; Recall&lt;/p&gt;"],
  "author":[
    {"given":"William H.","family":"Walters","ORCID":"http://orcid.org/0000-0002-1825-0097"},
    {"name":"The Citation Consortium"},
    {"family":"Wilder"}
  ]
},{"DOI":"10.2139/ssrn.2","title":["Plain <sub>2</sub> title for p &lt; 0.05"]}]}}`)
	response, err := NewCrossrefConnector(client).Search(context.Background(), core.SourceQuery{Terms: "hallucination", Limit: 2})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if len(response.Records) != 2 {
		t.Fatalf("records = %#v", response.Records)
	}
	if want := "Benchmarking Hallucination & Recall"; response.Records[0].Title != want {
		t.Errorf("title = %q, want %q", response.Records[0].Title, want)
	}
	if want := "Plain 2 title for p < 0.05"; response.Records[1].Title != want {
		t.Errorf("title = %q, want %q", response.Records[1].Title, want)
	}
	wantAuthors := []library.Author{
		{Given: "William H.", Family: "Walters", ORCID: "0000-0002-1825-0097"},
		{Family: "The Citation Consortium"},
		{Family: "Wilder"},
	}
	if !reflect.DeepEqual(response.Records[0].Authors, wantAuthors) {
		t.Errorf("authors = %#v, want %#v", response.Records[0].Authors, wantAuthors)
	}
}

func TestArXivSearchKeepsAuthors(t *testing.T) {
	client := coreAuthorsClient(t, `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom">
  <entry>
    <id>http://arxiv.org/abs/2305.14627v2</id>
    <title>Text with citations</title>
    <summary>Fixture.</summary>
    <published>2023-05-24T00:00:00Z</published>
    <author><name>Tianyu Gao</name></author>
    <author><name> Danqi  Chen </name></author>
    <author><name>Plato</name></author>
  </entry>
</feed>`)
	connector := NewArXivConnector(client)
	response, err := connector.Search(context.Background(), core.SourceQuery{Terms: "citations", Limit: 1})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	want := []library.Author{{Given: "Tianyu", Family: "Gao"}, {Given: "Danqi", Family: "Chen"}, {Family: "Plato"}}
	if len(response.Records) != 1 || !reflect.DeepEqual(response.Records[0].Authors, want) {
		t.Fatalf("search authors = %#v, want %#v", response.Records, want)
	}
	record, _, err := connector.LookupPaperByArXivID(context.Background(), "2305.14627")
	if err != nil {
		t.Fatalf("LookupPaperByArXivID returned error: %v", err)
	}
	if !reflect.DeepEqual(record.Authors, want) {
		t.Errorf("lookup authors = %#v, want %#v", record.Authors, want)
	}
}

func TestSemanticScholarSearchKeepsAuthorsWhenReturned(t *testing.T) {
	client := coreAuthorsClient(t, `{"data":[{"paperId":"s2-1","title":"Text with citations","authors":[{"authorId":"1","name":"Tianyu Gao"},{"authorId":"2","name":"Chen, Danqi"},{"authorId":"3","name":""}]}]}`)
	response, err := NewSemanticScholarConnector(client).Search(context.Background(), core.SourceQuery{Terms: "citations", Limit: 1})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	want := []library.Author{{Given: "Tianyu", Family: "Gao"}, {Given: "Danqi", Family: "Chen"}}
	if len(response.Records) != 1 || !reflect.DeepEqual(response.Records[0].Authors, want) {
		t.Fatalf("authors = %#v, want %#v", response.Records, want)
	}
}
