package retrieval

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// PageOptions distinguishes omitted limits (legacy retrieval) from zero.
type PageOptions struct {
	MaxBytes *int
	Cursor   *string
}

var errCursor = errors.New("invalid or stale cursor; restart without cursor")

func (o PageOptions) Validate() error {
	if o.MaxBytes != nil && (*o.MaxBytes < 1024 || *o.MaxBytes > 65536) {
		return errors.New("max_bytes must be between 1024 and 65536")
	}
	if o.Cursor != nil && (o.MaxBytes == nil || *o.Cursor == "") {
		return errors.New("cursor requires max_bytes and a nonempty value")
	}
	return nil
}

// Fragment identifies a preview by its half-open UTF-8 byte range in the hit.
type Fragment struct {
	PassageResult
	Start, End  int
	ContentHash string
}

type Page struct {
	Backend    string     `json:"backend"`
	Results    []Fragment `json:"results"`
	NextCursor string     `json:"next_cursor,omitempty"`
}

// Paginate operates only on the ordered hits returned by this retrieval.
func (o PageOptions) Paginate(project, backend, query string, hits []PassageResult) (Page, error) {
	if err := o.Validate(); err != nil {
		return Page{}, err
	}
	if o.MaxBytes == nil {
		return Page{}, errors.New("paging requires max_bytes")
	}
	digest, err := resultDigest(project, backend, query, hits)
	if err != nil {
		return Page{}, err
	}
	i, pos := 0, 0
	if o.Cursor != nil {
		i, pos, err = digest.resume(*o.Cursor, hits)
		if err != nil {
			return Page{}, err
		}
	}
	limit := *o.MaxBytes
	page := Page{Backend: backend, Results: []Fragment{}}
	for ; i < len(hits); i++ {
		hit := hits[i]
		text := hit.Text
		hit.Highlights = nil
		f := Fragment{PassageResult: hit, Start: pos, ContentHash: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text)))}
		// Try a whole hit first: completing the last hit removes the cursor,
		// so the final byte can actually make the encoded page smaller.
		candidate := func(end int) Page {
			f.Text = text[pos:end]
			f.End = end
			p := Page{Backend: backend, Results: append(page.Results, f)}
			if end < len(text) {
				p.NextCursor = digest.cursor(i, end)
			} else if i+1 < len(hits) {
				p.NextCursor = digest.cursor(i+1, 0)
			}
			return p
		}
		fits := func(p Page) bool {
			data, err := json.Marshal(p)
			return err == nil && len(data) <= limit
		}
		if len(text)-pos <= limit {
			if p := candidate(len(text)); fits(p) {
				page = p
				pos = 0
				continue
			}
		}
		// Search only proper prefixes, rounding down to a rune boundary. Each
		// additional rune can only increase the encoded size (including offsets).
		boundary := func(n int) int {
			end := pos + n
			for end > pos && !utf8.RuneStart(text[end]) {
				end--
			}
			return end
		}
		n := sort.Search(min(len(text)-pos, limit+1), func(n int) bool { return !fits(candidate(boundary(n))) })
		if n > 0 {
			if end := boundary(n - 1); end > pos {
				return candidate(end), nil
			}
		}
		if len(page.Results) == 0 {
			return Page{}, errors.New("passage metadata and next fragment do not fit; increase max_bytes")
		}
		return page, nil
	}
	return page, nil
}

// A cursor checks consistency, not authorization. Neither the project path nor
// the backend is read from it; both always come from the current request.
type pageDigest []byte

func resultDigest(project, backend, query string, hits []PassageResult) (pageDigest, error) {
	path, err := filepath.Abs(project)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	if err := enc.Encode([]string{path, backend, query}); err != nil {
		return nil, err
	}
	for _, hit := range hits {
		if !utf8.ValidString(hit.Text) {
			return nil, errors.New("passage text is not valid UTF-8")
		}
		if err := enc.Encode(hit); err != nil {
			return nil, err
		}
	}
	return hash.Sum(nil), nil
}

func (d pageDigest) cursor(i, pos int) string {
	key := fmt.Sprintf("%d.%d", i, pos)
	return fmt.Sprintf("%s.%x", key, sha256.Sum256(append(d, key...)))
}

func (d pageDigest) resume(token string, hits []PassageResult) (int, int, error) {
	a, rest, _ := strings.Cut(token, ".")
	b, _, _ := strings.Cut(rest, ".")
	i, err := strconv.Atoi(a)
	if err != nil || i < 0 || i >= len(hits) {
		return 0, 0, errCursor
	}
	pos, err := strconv.Atoi(b)
	if err != nil || pos < 0 || token != d.cursor(i, pos) {
		return 0, 0, errCursor
	}
	text := hits[i].Text
	if pos > 0 && (pos >= len(text) || !utf8.RuneStart(text[pos])) {
		return 0, 0, errCursor
	}
	return i, pos, nil
}
