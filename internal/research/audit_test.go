package research

import (
	"encoding/json"
	"testing"
)

func TestAuditLiterals(t *testing.T) {
	for _, tc := range []struct {
		data, ptr string
		value     any
		line      int
		status    string
	}{
		{"{\"a/b\":[0,\n {\"~\":\n9007199254740993}]}", "/a~1b/1/~0", json.Number("9007199254740993"), 3, ""},
		{`{"a":1,"\u0061":2}`, "/a", nil, 0, "ambiguous"},
		{`{"a":1}`, "/b", nil, 0, "missing"},
		{`{"a":[1,2]}`, "/a", nil, 0, "unresolved"},
		{`true false`, "", nil, 0, "unresolved"},
		{`"32"`, "", "32", 1, ""},
	} {
		v, line, status := (auditBinding{Pointer: &tc.ptr}).literal([]byte(tc.data))
		if v != tc.value || line != tc.line || status != tc.status {
			t.Errorf("%s %s: %#v line %d %s", tc.data, tc.ptr, v, line, status)
		}
	}
	for _, span := range []string{"32\n64", "batch = 32", "32 # batch"} {
		if _, _, status := (auditBinding{StartLine: 1, EndLine: 2}).literal([]byte(span + "\n")); status != "unresolved" {
			t.Errorf("accepted %q", span)
		}
	}
	for _, s := range []string{"3232", "−32", "132", "-32", "32.5", "3.32", "32e4", "32,000", "0,32", "32\u202f000"} {
		if containsLiteral([]byte(s), 0, len(s), "32") {
			t.Error(s)
		}
	}
	if !containsLiteral([]byte("32, then 64"), 0, 2, "32") {
		t.Error("trailing comma is punctuation")
	}
	sentence := []byte("We used batch size 32.")
	if !containsLiteral(sentence, 0, len(sentence), "32") {
		t.Error("sentence punctuation is not part of the number")
	}
}

func TestAuditTypedComparison(t *testing.T) {
	for _, tc := range []struct {
		a, b any
		want string
	}{
		{json.Number("0.001"), json.Number("1e-3"), "match"},
		{json.Number("9007199254740993"), json.Number("9007199254740992"), "mismatch"},
		{json.Number("32"), "32", "mismatch"},
		{false, "false", "mismatch"},
	} {
		if got := literalComparison(tc.a, tc.b); got != tc.want {
			t.Errorf("%#v vs %#v: %s", tc.a, tc.b, got)
		}
	}
}
