package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
)

type Wigolo struct {
	endpoint string
	token    string
	client   *http.Client
}

// NewWigoloFromEnv accepts only a literal loopback address, never a DNS name.
func NewWigoloFromEnv() *Wigolo {
	host, ok := strings.CutPrefix(os.Getenv("RFORGE_WIGOLO_URL"), "http://")
	addr, err := netip.ParseAddrPort(strings.TrimSuffix(host, "/"))
	if !ok || err != nil || !addr.Addr().IsLoopback() || addr.Addr().Zone() != "" || addr.Port() == 0 {
		return nil
	}
	return &Wigolo{client: wigoloHTTP, endpoint: "http://" + addr.String() + "/v1/search", token: os.Getenv("RFORGE_WIGOLO_TOKEN")}
}

// NewReplayWigoloPaperConnector uses only the supplied recording, without
// environment credentials, redirects or a default transport fallback.
func NewReplayWigoloPaperConnector(rt http.RoundTripper) *WigoloPaperConnector {
	if rt == nil {
		return NewWigoloPaperConnector(nil)
	}
	client := *wigoloHTTP
	client.Transport = rt
	return NewWigoloPaperConnector(&Wigolo{endpoint: "http://wigolo.invalid/v1/search", client: &client})
}

// No environment proxy, redirect follow-up, or retrying scholarly transport.
var wigoloHTTP = &http.Client{
	Timeout:       30 * time.Second,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (w *Wigolo) Search(ctx context.Context, q core.WebQuery) (core.WebResponse, error) {
	var zero core.WebResponse
	q, err := q.Normalize()
	if err != nil {
		return zero, err
	}
	body, err := json.Marshal(map[string]any{"query": q.Query, "max_results": q.Limit, "category": q.Category, "read": 0, "search_depth": "balanced"})
	if err != nil {
		return zero, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.endpoint, bytes.NewReader(body))
	if err != nil {
		return zero, errors.New("invalid Wigolo request")
	}
	req.Header.Set("Content-Type", "application/json")
	if w.token != "" {
		req.Header.Set("Authorization", "Bearer "+w.token)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, errors.New("Wigolo request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, errors.New("Wigolo HTTP error")
	}
	const maxBytes = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	if err != nil {
		return zero, errors.New("Wigolo response read failed")
	}
	var reply core.WebResponse
	if len(data) > maxBytes || json.Unmarshal(data, &reply) != nil {
		return zero, core.ErrMalformedWebResponse
	}
	return reply, nil
}
