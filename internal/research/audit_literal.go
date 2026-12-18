package research

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Follow one RFC 6901 path, keeping offsets in the original blob. A decoded
// map would silently overwrite duplicate keys and discard source locations.
func pointerLiteral(data []byte, pointer string) (any, int, string) {
	var parts []string
	if pointer != "" {
		if !strings.HasPrefix(pointer, "/") {
			return nil, 0, "unresolved"
		}
		parts = strings.Split(pointer[1:], "/")
		for i, s := range parts {
			if strings.Contains(strings.NewReplacer("~0", "", "~1", "").Replace(s), "~") {
				return nil, 0, "unresolved"
			}
			parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var visit func([]string) (any, int, string)
	visit = func(path []string) (any, int, string) {

		tok, err := dec.Token()
		if err != nil {
			return nil, 0, "unresolved"
		}
		delim, container := tok.(json.Delim)
		if !container {
			if len(path) > 0 {
				return nil, 0, "missing"
			}
			// JSON scalars cannot contain literal newlines.
			return tok, 1 + bytes.Count(data[:dec.InputOffset()], []byte("\n")), ""
		}
		if len(path) == 0 {
			return nil, 0, "unresolved"
		}
		var value any
		line, status := 0, "missing"
		found := false
		for i := 0; dec.More(); i++ {
			key := strconv.Itoa(i)
			if delim == '{' {
				k, _ := dec.Token()
				key = k.(string)
			}
			if key != path[0] {
				var skip json.RawMessage
				if dec.Decode(&skip) != nil {
					return nil, 0, "unresolved"
				}
				continue
			}
			if found {
				return nil, 0, "ambiguous"
			}
			found = true
			value, line, status = visit(path[1:])
			if status == "ambiguous" || status == "unresolved" {
				return nil, 0, status
			}
		}
		dec.Token()
		return value, line, status
	}
	return visit(parts)
}

func (b auditBinding) literal(data []byte) (any, int, string) {
	if !utf8.Valid(data) {
		return nil, 0, "unresolved"
	}
	if b.Pointer != nil {
		if b.StartLine != 0 || b.EndLine != 0 || !json.Valid(data) {
			return nil, 0, "unresolved"
		}
		return pointerLiteral(data, *b.Pointer)
	}
	lines := bytes.Split(data, []byte("\n"))
	if b.StartLine < 1 || b.EndLine < b.StartLine || b.EndLine > len(lines) {
		return nil, 0, "unresolved"
	}
	span := bytes.Join(lines[b.StartLine-1:b.EndLine], []byte("\n"))
	if !json.Valid(span) {
		return nil, 0, "unresolved"
	}
	value, line, status := pointerLiteral(span, "")
	if line != 0 {
		line += b.StartLine - 1
	}
	return value, line, status
}
