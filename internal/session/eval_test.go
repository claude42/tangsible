package session

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/jinjaeval"
)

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
		return jinjaeval.Text(raw)
	}
	if _, err := eval(`1`); err != nil && strings.Contains(err.Error(), "eval needs ansible-core") {
		t.Skip(err) // the product refuses eval before ansible-core 2.22: nothing to test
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
