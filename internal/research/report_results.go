package research

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// decodeReportResults rejects damaged report inputs without changing the
// permissive ReadPaperResults reader used by legacy consumers.
func decodeReportResults(data []byte, path string) ([]Paper, error) {
	return decodeTitledResults[Paper](data, path)
}

func (p Paper) hasTitle() bool { return p.Title != "" }

func decodeTitledResults[T interface{ hasTitle() bool }](data []byte, path string) ([]T, error) {
	var papers []T
	for i, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var paper T
		if err := json.Unmarshal(line, &paper); err != nil {
			return nil, fmt.Errorf("%s:%d: decode paper: %w", path, i+1, err)
		}
		if paper.hasTitle() {
			papers = append(papers, paper)
		}
	}
	return papers, nil
}
