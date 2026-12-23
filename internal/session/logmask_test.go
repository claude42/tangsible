package session

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLogMasksTextAndJSON(t *testing.T) {
	m := newLogMasks([]string{"s3cr3t-value", "pä\"ss wörd"})
	if m == nil {
		t.Fatal("no masks")
	}
	if got := m.Text("the value is S3CR3T-value here"); got != "the value is <vaulted> here" {
		t.Errorf("text: %q", got)
	}

	// An event line: the secret in a result, once plain, once with a quote
	// and a non-ASCII letter JSON-escaped both ways.
	for _, line := range []string{
		`{"_event":"v2_runner_on_ok","hosts":{"h":{"msg":"pw is s3cr3t-value"}}}`,
		`{"_event":"x","msg":"pä\"ss wörd"}`,
		`{"_event":"x","msg":"p\u00e4\"ss w\u00f6rd"}`,
	} {
		got := m.JSON(line)
		if strings.Contains(got, "s3cr3t-value") || strings.Contains(got, "ss w") || strings.Contains(got, "rd\"") {
			t.Errorf("secret left in %q -> %q", line, got)
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(got), &v); err != nil {
			t.Errorf("result is not JSON: %q: %v", got, err)
		}
		if !strings.Contains(got, "<vaulted>") {
			t.Errorf("no placeholder in %q", got)
		}
	}

	// A line without a secret is returned unchanged, byte for byte.
	clean := `{"b":1,  "a":"nothing"}`
	if got := m.JSON(clean); got != clean {
		t.Errorf("clean line changed: %q", got)
	}
	// Numbers survive the rewrite.
	if got := m.JSON(`{"n":12345678901234567890,"m":"s3cr3t-value"}`); !strings.Contains(got, "12345678901234567890") {
		t.Errorf("number changed: %q", got)
	}
	// A line that is not JSON is masked as text.
	if got := m.JSON(`not json s3cr3t-value`); got != "not json <vaulted>" {
		t.Errorf("non-JSON line: %q", got)
	}
}

func TestLogMasksIgnoreShortSecrets(t *testing.T) {
	if newLogMasks([]string{"abc", ""}) != nil {
		t.Error("a secret under the minimum length is masked")
	}
}
