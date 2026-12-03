// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package variables

import (
	"code.aw.net/claude/tangsible/internal/uikit"
	"encoding/json"
	"errors"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/varscrawl"
	"code.aw.net/claude/tangsible/internal/vaultcrypto"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func noSecrets() ([]vaultcrypto.Secret, error) { return nil, errors.New("no secrets expected") }

func TestDefinitionTextIsTheVerbatimSource(t *testing.T) {
	path := writeFile(t, "web.yml", "# header\nport: 80\nservers:\n  - a\n  - b   # note\nnext: 1\n")
	got, rebuilt, err := definitionText("servers", varscrawl.Definition{Level: "inventory group_vars", Value: json.RawMessage(`["a","b"]`), Path: path, Line: 3})
	if err != nil || rebuilt {
		t.Fatalf("err %v rebuilt %v", err, rebuilt)
	}
	if want := "servers:\n  - a\n  - b   # note\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDefinitionTextKeepsAVaultedValueEncrypted(t *testing.T) {
	enc, err := vaultcrypto.Encrypt("s3cret", "pw")
	if err != nil {
		t.Fatal(err)
	}
	body := "pass: !vault |\n" + indent(enc) + "other: 1\n"
	path := writeFile(t, "v.yml", body)
	got, _, err := definitionText("pass", varscrawl.Definition{Value: json.RawMessage(`"<vaulted>"`), Path: path, Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := "pass: !vault |\n" + indent(enc); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if strings.Contains(got, "s3cret") {
		t.Error("plaintext leaked")
	}
}

func indent(s string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		b.WriteString("  " + l + "\n")
	}
	return b.String()
}

func TestDefinitionTextIsBuiltWhereThereIsNoYAMLLine(t *testing.T) {
	ini := writeFile(t, "hosts.ini", "[web]\nweb1 port=80\n[web:vars]\nport=81\n")
	for name, tc := range map[string]struct {
		d       varscrawl.Definition
		want    string
		rebuilt bool
	}{
		"-e":      {varscrawl.Definition{Level: "extra vars", Value: json.RawMessage(`"x y"`), Desc: "<CLI option '-e'>"}, "port: x y\n", false},
		"ini":     {varscrawl.Definition{Level: "inventory file: group", Value: json.RawMessage(`81`), Path: ini, Line: 4}, "port: 81\n", false},
		"ansible": {varscrawl.Definition{Level: "ansible's answer", FromAnsible: true, Value: json.RawMessage(`{"a":1,"b":[2,3]}`)}, "port:\n    a: 1\n    b:\n        - 2\n        - 3\n", false},
		"changed": {varscrawl.Definition{Level: "inventory group_vars", Value: json.RawMessage(`true`), Path: writeFile(t, "g.yml", "other: 1\n"), Line: 1}, "port: true\n", true},
	} {
		got, rebuilt, err := definitionText("port", tc.d)
		if err != nil || got != tc.want || rebuilt != tc.rebuilt {
			t.Errorf("%s: got %q rebuilt %v err %v, want %q rebuilt %v", name, got, rebuilt, err, tc.want, tc.rebuilt)
		}
	}
}

func TestDefinitionTextOfAFileVaultedAsAWholeIsRefused(t *testing.T) {
	path := writeFile(t, "all.yml", "$ANSIBLE_VAULT;1.1;AES256\n3633\n")
	if _, _, err := definitionText("x", varscrawl.Definition{Value: json.RawMessage(`1`), Path: path, Line: 1}); !errors.Is(err, errWholeFileVault) {
		t.Errorf("err = %v", err)
	}
	if _, _, err := valueText("x", varscrawl.Definition{Value: json.RawMessage(`"<vaulted>"`), Path: path, Line: 1}, noSecrets); !errors.Is(err, errWholeFileVault) {
		t.Errorf("value err = %v", err)
	}
}

func TestValueText(t *testing.T) {
	for raw, want := range map[string]string{
		`"plain text"`:          "plain text",
		`"two\nlines\n"`:        "two\nlines\n",
		`"yes"`:                 "yes",
		`4000`:                  "4000",
		`true`:                  "true",
		`null`:                  "null",
		`["a","b"]`:             "- a\n- b\n",
		`{"z":1,"a":{"k":"v"}}`: "z: 1\na:\n    k: v\n",
	} {
		got, decrypted, err := valueText("x", varscrawl.Definition{Value: json.RawMessage(raw)}, noSecrets)
		if err != nil || decrypted || got != want {
			t.Errorf("valueText(%s) = %q, %v, %v; want %q", raw, got, decrypted, err, want)
		}
	}
	// A string that looks like another type stays a string in a structure.
	got, _, _ := valueText("x", varscrawl.Definition{Value: json.RawMessage(`{"a":"yes","b":"1"}`)}, noSecrets)
	if !strings.Contains(got, `a: "yes"`) || !strings.Contains(got, `b: "1"`) {
		t.Errorf("strings must stay strings: %q", got)
	}
}

func TestValueTextDecryptsVaultedValues(t *testing.T) {
	enc, _ := vaultcrypto.Encrypt("s3cret\n", "pw")
	enc2, _ := vaultcrypto.EncryptLabeled("deep", "pw2", "prod")
	secrets := func() ([]vaultcrypto.Secret, error) {
		return []vaultcrypto.Secret{{ID: "default", Password: "pw"}, {ID: "prod", Password: "pw2"}}, nil
	}
	flat := writeFile(t, "flat.yml", "pass: !vault |\n"+indent(enc))
	got, decrypted, err := valueText("pass", varscrawl.Definition{Value: json.RawMessage(`"<vaulted>"`), Path: flat, Line: 1}, secrets)
	if err != nil || !decrypted || got != "s3cret\n" {
		t.Errorf("flat: %q %v %v", got, decrypted, err)
	}
	nested := writeFile(t, "nested2.yml", "db:\n  user: admin\n  pw: !vault |\n"+indentBy(enc2, 4))
	got, decrypted, err = valueText("db", varscrawl.Definition{Value: json.RawMessage(`{"user":"admin","pw":"<vaulted>"}`), Path: nested, Line: 1}, secrets)
	if err != nil || !decrypted || got != "user: admin\npw: deep\n" {
		t.Errorf("nested: %q %v %v", got, decrypted, err)
	}
}

func indentBy(s string, n int) string {
	pad := strings.Repeat(" ", n)
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		b.WriteString(pad + l + "\n")
	}
	return b.String()
}

func TestValueTextVaultFailures(t *testing.T) {
	enc, _ := vaultcrypto.EncryptLabeled("x", "right", "prod")
	path := writeFile(t, "v.yml", "pass: !vault |\n"+indent(enc))
	d := varscrawl.Definition{Value: json.RawMessage(`"<vaulted>"`), Path: path, Line: 1}

	wrong := func() ([]vaultcrypto.Secret, error) {
		return []vaultcrypto.Secret{{ID: "prod", Password: "wrong"}}, nil
	}
	if _, _, err := valueText("pass", d, wrong); err == nil || !strings.Contains(err.Error(), `vault id "prod"`) {
		t.Errorf("wrong password: %v", err)
	}
	none := func() ([]vaultcrypto.Secret, error) { return nil, errors.New("no password configured") }
	if _, _, err := valueText("pass", d, none); err == nil || !strings.Contains(err.Error(), "no password configured") {
		t.Errorf("no password: %v", err)
	}
	if _, _, err := valueText("pass", varscrawl.Definition{Value: json.RawMessage(`"<vaulted>"`), Desc: "<CLI option '-e'>"}, noSecrets); !errors.Is(err, errNoSource) {
		t.Errorf("no source: %v", err)
	}
}

// ansible tags a list, a dict or a block scalar with the line its value
// starts at, which is below the key.
func TestKeyStartFindsTheKeyAboveTheValuesLine(t *testing.T) {
	lines := strings.Split(strings.TrimSuffix("---\n# c\nfirst: 1\nservers:\n  - a\n  - b\nmotd: |\n  hello\n\n  world\nlist:\n- x\nlast: 2\n", "\n"), "\n")
	for _, c := range []struct {
		name string
		line int
		want int
	}{
		{"first", 3, 2},
		{"servers", 4, 3},
		{"servers", 5, 3}, // the first item's line, as ansible tags it
		{"motd", 8, 6},
		{"list", 12, 10},
		{"last", 13, 12},
		{"servers", 3, -1}, // another key is nearer
		{"servers", 0, -1},
		{"nope", 5, -1},
	} {
		if got := keyStart(lines, c.name, c.line); got != c.want {
			t.Errorf("keyStart(%q, line %d) = %d, want %d", c.name, c.line, got, c.want)
		}
	}
}

func TestDefinitionTextOfABlockValueTaggedBelowItsKey(t *testing.T) {
	path := writeFile(t, "g.yml", "a: 1\nservers:\n  - a\n  - b\nmotd: |\n  hi\n  there\nz: 2\n")
	for name, tc := range map[string]struct {
		line int
		want string
	}{
		"servers": {3, "servers:\n  - a\n  - b\n"},
		"motd":    {6, "motd: |\n  hi\n  there\n"},
	} {
		got, rebuilt, err := definitionText(name, varscrawl.Definition{Level: "inventory group_vars", Value: json.RawMessage(`1`), Path: path, Line: tc.line})
		if err != nil || rebuilt || got != tc.want {
			t.Errorf("%s: got %q rebuilt %v err %v, want %q", name, got, rebuilt, err, tc.want)
		}
	}
}

// A pane with one variable, built without reading anything (no ansible).
func copyTestPane() *Pane {
	p := &Pane{
		app: tview.NewApplication(), pages: tview.NewPages(), list: uikit.NewTreeList(),
		info: tview.NewTextView(), cache: NewCache(), base: "/",
		clipboard: func(string) error { return nil },
	}
	p.res = varscrawl.Result{Variables: []varscrawl.Variable{{Name: "port", Defs: []varscrawl.Definition{
		{Level: "extra vars", Value: json.RawMessage(`80`), Desc: "<CLI option '-e'>"},
	}}}}
	p.rows = flatten(p.res.Variables, nil)
	p.list.AddItem("port", nil)
	p.list.SetCurrentItem(0)
	return p
}

func TestCopyDialogArrowsMoveTheChoice(t *testing.T) {
	p := copyTestPane()
	if msg := p.openCopy(); msg != "" || p.copy == nil {
		t.Fatalf("dialog not opened: %q", msg)
	}
	key := func(k tcell.Key) { p.HandleKey(tcell.NewEventKey(k, 0, tcell.ModNone), false) }
	key(tcell.KeyDown)
	if p.copy.choice != copyDefinition {
		t.Errorf("Down: choice = %v", p.copy.choice)
	}
	key(tcell.KeyDown) // no wraparound
	if p.copy.choice != copyDefinition {
		t.Errorf("Down at the end: choice = %v", p.copy.choice)
	}
	key(tcell.KeyUp)
	key(tcell.KeyUp)
	if p.copy.choice != copyValue {
		t.Errorf("Up: choice = %v", p.copy.choice)
	}
	key(tcell.KeyDown)
	var got string
	p.clipboard = func(s string) error { got = s; return nil }
	key(tcell.KeyEnter)
	if p.copy != nil || got != "port: 80\n" {
		t.Errorf("Enter on the definition: dialog %v, copied %q", p.copy, got)
	}
}

func TestCopyPreviews(t *testing.T) {
	enc, _ := vaultcrypto.Encrypt("x", "pw")
	vaulted := writeFile(t, "v.yml", "pass: !vault |\n"+indent(enc))
	block := writeFile(t, "g.yml", "servers:\n  - a\n  - b\n")
	whole := writeFile(t, "w.yml", "$ANSIBLE_VAULT;1.1;AES256\n3633\n")
	for name, tc := range map[string]struct {
		d          varscrawl.Definition
		val, defin string
	}{
		"scalar": {varscrawl.Definition{Level: "extra vars", Value: json.RawMessage(`"x y"`), Desc: "-e"}, "x y", "servers: x y"},
		"block":  {varscrawl.Definition{Value: json.RawMessage(`["a","b"]`), Path: block, Line: 2}, `["a","b"]`, "servers: …"},
		"vault":  {varscrawl.Definition{Value: json.RawMessage(`"<vaulted>"`), Path: vaulted, Line: 1}, "(vaulted, copied decrypted)", "pass: !vault | …"},
	} {
		n := "servers"
		if name == "vault" {
			n = "pass"
		}
		v, d := copyPreviews(n, tc.d)
		if v != tc.val || d != tc.defin {
			t.Errorf("%s: previews %q / %q, want %q / %q", name, v, d, tc.val, tc.defin)
		}
	}
	if _, d := copyPreviews("x", varscrawl.Definition{Value: json.RawMessage(`1`), Path: whole, Line: 1}); !strings.Contains(d, "encrypted") {
		t.Errorf("whole-file vault: %q", d)
	}
}
