package jinjaeval

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplate(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{"greeting | upper", "{{ (greeting | upper) | to_json }}"},
		{"{{ x }}", "{{ (x) | to_json }}"},
		{"  1 + 1  ", "{{ (1 + 1) | to_json }}"},
	} {
		got, err := Template(tc.expr)
		if err != nil || got != tc.want {
			t.Errorf("Template(%q) = %q, %v; want %q", tc.expr, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "  ", "a\nb", "{% if x %}y{% endif %}", "a }} b"} {
		if got, err := Template(bad); err == nil {
			t.Errorf("Template(%q) = %q, want an error", bad, got)
		}
	}
}

func TestCleanError(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"Task failed: 'x' is undefined", "'x' is undefined"},
		{"Task failed: Syntax error in template: unexpected ')'\nOrigin: /tmp/stub.yml:4:7\n\n4  - x", "Syntax error in template: unexpected ')'"},
		{"Task failed: The lookup plugin 'file' failed:\n  File not found.", "The lookup plugin 'file' failed: File not found."},
		{"Task failed: Finalization of task args for 'ansible.builtin.debug' failed: Error while resolving value for 'msg': 'x' is undefined", "'x' is undefined"},
		{"", "ansible reported an error"},
	} {
		if got := CleanError(tc.in); got != tc.want {
			t.Errorf("CleanError(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`"hello"`, "hello"},
		{`8081`, "8081"},
		{`true`, "true"},
		{`null`, "null"},
		{`{"port": 8080, "names": ["a", "b"]}`, "port: 8080\nnames:\n  - a\n  - b"},
		{`["x", 1]`, "- x\n- 1"},
		{`{"flag": "yes"}`, `flag: "yes"`},
	} {
		got, err := Text(json.RawMessage(tc.in))
		if err != nil || got != tc.want {
			t.Errorf("Text(%s) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestMaskedText(t *testing.T) {
	for _, tc := range []struct{ plain, red, want string }{
		{`"s3cret"`, `"$REDACTED$"`, "<vaulted>"},
		{`"pw=s3cret"`, `"pw=$REDACTED$"`, "<vaulted>"},
		{`{"a":"s3cret","b":1,"c":["x","s3cret"]}`, `{"a":"$REDACTED$","b":1,"c":["x","$REDACTED$"]}`, "a: <vaulted>\nb: 1\nc:\n  - x\n  - <vaulted>"},
		{`{"z":1,"a":"s3cret"}`, `{"z":1,"a":"$REDACTED$"}`, "z: 1\na: <vaulted>"},  // the order of keys is the value's
		{`{"pw":"s3cret","n":1}`, `{"$REDACTED$":"$REDACTED$","n":1}`, "<vaulted>"}, // a redacted key: hide it all
		{`"plain"`, `"plain"`, "plain"},
		{`"s3cret"`, ``, "s3cret"},
		{`{"a":1}`, `"unrelated"`, "a: 1"},
	} {
		got, err := MaskedText(json.RawMessage(tc.plain), json.RawMessage(tc.red))
		if err != nil || got != tc.want {
			t.Errorf("MaskedText(%s, %s) = %q, %v; want %q", tc.plain, tc.red, got, err, tc.want)
		}
	}
}

func TestMentionsFacts(t *testing.T) {
	for expr, want := range map[string]bool{
		"ansible_facts.hostname": true, "ansible_hostname": true, "x | facts": true,
		"greeting": false, "inventory_hostname": false,
	} {
		if MentionsFacts(expr) != want {
			t.Errorf("MentionsFacts(%q) != %v", expr, want)
		}
	}
}

// TestRun_Live: a stub play loads the project's variables; vaulted values come
// back in clear with the redacted twin, an error is one line.
func TestRun_Live(t *testing.T) {
	for _, bin := range []string{"ansible-playbook", "ansible-vault", "ansible-inventory"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
	if err := checkAnsible(); err != nil {
		t.Skip(err.Error())
	}
	repoRoot, err := filepath.Abs("../../")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANGSIBLE_CALLBACK_DIR", filepath.Join(repoRoot, "callback"))

	dir := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("vpw", "vaultpassword\n")
	write("inv.ini", "[web]\nalpha ansible_connection=local\n")
	write("ansible.cfg", "[defaults]\nvault_password_file = "+filepath.Join(dir, "vpw")+"\ninterpreter_python = auto_silent\n")
	cmd := exec.Command("ansible-vault", "encrypt_string", "s3cretvalue", "--name", "db_password")
	cmd.Dir = dir
	vaulted, err := cmd.Output()
	if err != nil {
		t.Fatalf("ansible-vault: %v", err)
	}
	write("group_vars/all.yml", "greeting: hello\ncfg:\n  port: 8080\n"+string(vaulted))

	t.Chdir(dir)
	opts := Options{Host: "alpha", Rest: []string{"-i", filepath.Join(dir, "inv.ini")}, PlaybookDir: dir}
	eval := func(expr string) (shown, copied string, err error) {
		res, err := Run(expr, opts)
		if err != nil {
			return "", "", err
		}
		if shown, err = res.Shown(); err != nil {
			return "", "", err
		}
		copied, err = res.Copied()
		return shown, copied, err
	}
	if shown, copied, err := eval("greeting | upper"); err != nil || shown != "HELLO" || copied != "HELLO" {
		t.Errorf("greeting: %q %q %v", shown, copied, err)
	}
	if shown, _, err := eval("cfg"); err != nil || shown != "port: 8080" {
		t.Errorf("cfg: %q %v", shown, err)
	}
	if shown, copied, err := eval("db_password"); err != nil || shown != Placeholder || copied != "s3cretvalue" {
		t.Errorf("db_password: shown %q, copied %q, %v", shown, copied, err)
	}
	if shown, copied, err := eval(`{"name": db_password, "num": 1}`); err != nil || shown != "name: "+Placeholder+"\nnum: 1" || !strings.Contains(copied, "s3cretvalue") {
		t.Errorf("dict: shown %q, copied %q, %v", shown, copied, err)
	}
	if shown, _, err := eval("playbook_dir"); err != nil || shown != dir {
		t.Errorf("playbook_dir: %q (want %q), %v", shown, dir, err)
	}
	if _, _, err := eval("nothing_here.x"); err == nil || !strings.Contains(err.Error(), "'nothing_here' is undefined") || strings.Contains(err.Error(), "Origin") {
		t.Errorf("undefined: %v", err)
	}
}

func TestGatherNote(t *testing.T) {
	res := scanResults([]byte(`{"_event":"v2_runner_on_unreachable","task":{"name":"Gathering Facts"},"hosts":{"abyss":{"msg":"Task failed: ssh: No route to host"},"other":{}}}
not json
{"_event":"v2_runner_on_ok","task":{"name":"x"},"hosts":{"abyss":{}}}
`), "abyss")
	want := " (the facts of abyss could not be gathered: ssh: No route to host)"
	if got := gatherNote(res, "abyss"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := gatherNote(scanResults([]byte(`{"_event":"v2_runner_on_ok","task":{"name":"Gathering Facts"},"hosts":{"abyss":{}}}`), "abyss"), "abyss"); got != "" {
		t.Errorf("a successful gather has a note: %q", got)
	}
}

func TestVersionError(t *testing.T) {
	for _, c := range []struct{ out, want string }{
		{"ansible-playbook [core 2.22.1]\n", ""},
		{"ansible-playbook [core 2.21.7]\n", "eval needs ansible-core 2.22 or newer; this is 2.21.7"},
		{"ansible-playbook [core 2.19.15]\n", "eval needs ansible-core 2.22 or newer; this is 2.19.15"},
		{"not a version\n", ""},
	} {
		got := ""
		if err := versionError(c.out); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("versionError(%q) = %q, want %q", c.out, got, c.want)
		}
	}
}
