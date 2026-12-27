package session

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvalLine(t *testing.T) {
	for _, tc := range []struct {
		line, expr string
		ok         bool
	}{
		{"eval", "", true},
		{"eval  inventory_hostname ", "inventory_hostname", true},
		{" eval\tcfg.port + 1", "cfg.port + 1", true},
		{"evaluate x", "", false},
		{"run site.yml", "", false},
		{"q", "", false},
	} {
		expr, ok := evalLine(tc.line)
		if expr != tc.expr || ok != tc.ok {
			t.Errorf("evalLine(%q) = %q, %v; want %q, %v", tc.line, expr, ok, tc.expr, tc.ok)
		}
	}
}

func TestEvalTemplate(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{"greeting | upper", "{{ (greeting | upper) | to_json }}"},
		{"{{ x }}", "{{ (x) | to_json }}"},
		{"  1 + 1  ", "{{ (1 + 1) | to_json }}"},
	} {
		got, err := evalTemplate(tc.expr)
		if err != nil || got != tc.want {
			t.Errorf("evalTemplate(%q) = %q, %v; want %q", tc.expr, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "  ", "a\nb", "{% if x %}y{% endif %}", "a }} b"} {
		if got, err := evalTemplate(bad); err == nil {
			t.Errorf("evalTemplate(%q) = %q, want an error", bad, got)
		}
	}
}

func TestCleanEvalError(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Task failed: 'x' is undefined", "'x' is undefined"},
		{"Task failed: Syntax error in template: unexpected ')'\nOrigin: /tmp/stub.yml:4:7\n\n4  - x", "Syntax error in template: unexpected ')'"},
		{"Task failed: The lookup plugin 'file' failed:\n  File not found.", "The lookup plugin 'file' failed: File not found."},
		{"", "ansible reported an error"},
	} {
		if got := cleanEvalError(tc.in); got != tc.want {
			t.Errorf("cleanEvalError(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestEvalText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`"hello"`, "hello"},
		{`8081`, "8081"},
		{`true`, "true"},
		{`null`, "null"},
		{`{"port": 8080, "names": ["a", "b"]}`, "port: 8080\nnames:\n  - a\n  - b"},
		{`["x", 1]`, "- x\n- 1"},
		{`{"flag": "yes"}`, `flag: "yes"`},
	} {
		got, err := evalText(json.RawMessage(tc.in))
		if err != nil || got != tc.want {
			t.Errorf("evalText(%s) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestEvalShown(t *testing.T) {
	mask := vaultMask{Secrets: []string{"s3cretvalue"}}
	if got := evalShown("pw: s3cretvalue", mask); got != "pw: "+vaultPlaceholder {
		t.Errorf("secret shown: %q", got)
	}
	if got := evalShown("nothing here", mask); got != "nothing here" {
		t.Errorf("plain text changed: %q", got)
	}
	if got := evalShown("pw: s3cretvalue", vaultMask{}); got != "pw: s3cretvalue" {
		t.Errorf("no mask, text changed: %q", got)
	}
}

// TestEvalExpression_Live: ansible evaluates against a snapshot - typed values,
// the snapshot's own variables, an error as one line.
func TestEvalExpression_Live(t *testing.T) {
	requireAnsiblePlaybook(t)
	repoRoot, err := filepath.Abs("../../")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANGSIBLE_CALLBACK_DIR", filepath.Join(repoRoot, "callback"))
	snapshot := json.RawMessage(`{"reg": {"stdout": "x1"}, "item": "a", "cfg": {"port": 8080, "names": ["a", "b"]}, "pw": "s3cretvalue"}`)
	rest := []string{"-i", "localhost,"}
	eval := func(expr string) (string, error) {
		raw, err := evalExpression(expr, "/nonexistent/tasks/main.yml:1", "localhost", rest, snapshot, "/my/real/project")
		if err != nil {
			return "", err
		}
		return evalText(raw)
	}
	for expr, want := range map[string]string{
		`reg.stdout ~ "-" ~ item`: "x1-a",
		`cfg.port + 1`:            "8081",
		`cfg`:                     "port: 8080\nnames:\n  - a\n  - b",
		`pw | length`:             "11",
	} {
		if got, err := eval(expr); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", expr, got, err, want)
		}
	}
	_, err = eval(`nothing_here.x`)
	if err == nil || !strings.Contains(err.Error(), "'nothing_here' is undefined") || strings.Contains(err.Error(), "Origin") {
		t.Errorf("undefined name: %v", err)
	}
	if _, err = eval(`x | nosuchfilter`); err == nil || !strings.Contains(err.Error(), "No filter named 'nosuchfilter'") {
		t.Errorf("unknown filter: %v", err)
	}
}
