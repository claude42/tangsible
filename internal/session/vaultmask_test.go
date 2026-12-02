package session

import (
	"encoding/json"
	"testing"
)

func TestMaskSnapshot(t *testing.T) {
	vars := json.RawMessage(`{"region":"us-east-1","db_password":"Hunter2pass","url":"pg://admin:hunter2PASS@db","cfg":{"tok":"x","list":["a","b"]},"port":5432,"pin":"1","note":"1 of 1"}`)
	mask := vaultMask{
		Vaulted: [][]any{{"db_password"}, {"cfg", "list", float64(1)}, {"gone", "x"}},
		Secrets: []string{"Hunter2pass", "1"},
	}
	var got map[string]any
	if err := json.Unmarshal(maskSnapshot(vars, mask), &got); err != nil {
		t.Fatal(err)
	}
	if got["db_password"] != "<vaulted>" {
		t.Errorf("vaulted path not masked: %v", got["db_password"])
	}
	if got["url"] != "pg://admin:<vaulted>@db" {
		t.Errorf("derived value: %v", got["url"])
	}
	if got["region"] != "us-east-1" || got["port"] != float64(5432) {
		t.Errorf("unrelated values changed: %v", got)
	}
	list := got["cfg"].(map[string]any)["list"].([]any)
	if list[0] != "a" || list[1] != "<vaulted>" {
		t.Errorf("index path: %v", list)
	}
	if got["note"] != "1 of 1" {
		t.Errorf("secret below the length floor must not be searched for: %v", got["note"])
	}
}

func TestMaskSnapshotEmptyMaskUnchanged(t *testing.T) {
	vars := json.RawMessage(`{"a":"<b>"}`)
	if got := maskSnapshot(vars, vaultMask{}); string(got) != string(vars) {
		t.Errorf("got %s", got)
	}
}

func TestMaskSnapshotKeepsBigNumbersAndHTML(t *testing.T) {
	got := string(maskSnapshot(json.RawMessage(`{"n":12345678901234567890,"s":"<x>","p":"secret1"}`), vaultMask{Vaulted: [][]any{{"p"}}}))
	if got != `{"n":12345678901234567890,"p":"<vaulted>","s":"<x>"}` {
		t.Errorf("got %s", got)
	}
}

func TestParseSnapshotQuery(t *testing.T) {
	vars, mask, origins, ok := parseSnapshotQuery(json.RawMessage(`{"vars":{"a":1},"vaulted":[["a"]],"secrets":["s3cret"],"origins":{"a":{"path":"/p/x.yml","line":3}}}`))
	if !ok || string(vars) != `{"a":1}` || len(mask.Vaulted) != 1 || mask.Secrets[0] != "s3cret" || origins["a"].Line != 3 {
		t.Errorf("got %s %+v %v %v", vars, mask, origins, ok)
	}
	if _, _, _, ok := parseSnapshotQuery(json.RawMessage(`{"a":1}`)); ok {
		t.Error("a bare task_vars object must not parse as a helper reply")
	}
}

func TestMaskSnapshotExemptAndFloor(t *testing.T) {
	vars := json.RawMessage(`{"role_path":"/home/claude/r","dest":"/home/claude/x","user":"claude","url":"pg://hunter2pass@db"}`)
	mask := vaultMask{
		Vaulted: [][]any{{"user"}},
		Secrets: []string{"claude", "hunter2pass"},
		Exempt:  map[string]bool{"role_path": true},
	}
	var got map[string]string
	if err := json.Unmarshal(maskSnapshot(vars, mask), &got); err != nil {
		t.Fatal(err)
	}
	if got["role_path"] != "/home/claude/r" || got["dest"] != "/home/<vaulted>/x" {
		t.Errorf("exempt variable searched, or a whole-word short secret missed: %v", got)
	}
	if got["user"] != "<vaulted>" || got["url"] != "pg://<vaulted>@db" {
		t.Errorf("whole value and long secret still masked: %v", got)
	}
	mask.Secrets = []string{"claude-long-secret"}
	vars = json.RawMessage(`{"role_path":"/x/claude-long-secret","other":"/x/claude-long-secret"}`)
	if err := json.Unmarshal(maskSnapshot(vars, mask), &got); err != nil {
		t.Fatal(err)
	}
	if got["role_path"] != "/x/claude-long-secret" || got["other"] != "/x/<vaulted>" {
		t.Errorf("exempt variable searched anyway: %v", got)
	}
}

func TestParseSnapshotQueryExemptsBuiltins(t *testing.T) {
	_, mask, _, _ := parseSnapshotQuery(json.RawMessage(`{"vars":{},"origins":{"role_path":{"kind":"builtin"},"a":{"kind":"fact"}}}`))
	if !mask.Exempt["role_path"] || mask.Exempt["a"] {
		t.Errorf("got %v", mask.Exempt)
	}
}

// The expectations are what ansible-core 2.22's own masker does with the same
// secrets (checked against 2.22.0b2), except that matching here ignores case.
func TestSecretMaskerLikeAnsible(t *testing.T) {
	m := newSecretMasker([]string{"abcd", "efgh", "longsecret1", "xy"})
	for in, want := range map[string]string{
		"/abcd/":          "/<vaulted>/",
		"abcd_x":          "<vaulted>_x",
		"-abcd-":          "-<vaulted>-",
		"abcd.":           "<vaulted>.",
		"abcd":            "<vaulted>",
		"abcd1":           "abcd1",
		"1abcd":           "1abcd",
		"abcdX":           "abcdX",
		"\u00e9 abcd":     "\u00e9 <vaulted>",
		"abcdefgh":        "<vaulted>",
		"abcd efgh":       "<vaulted> <vaulted>",
		"abcdx efgh":      "abcdx <vaulted>",
		"xabcdefghx":      "x<vaulted>x",
		"xlongsecret1x":   "x<vaulted>x",
		"pre-LONGSECRET1": "pre-<vaulted>",
		"xy xy":           "xy xy",
	} {
		if got := m.mask(in); got != want {
			t.Errorf("mask(%q) = %q, want %q", in, got, want)
		}
	}
	if newSecretMasker([]string{"abc"}) != nil {
		t.Error("a secret under 4 characters must never be searched for")
	}
}
