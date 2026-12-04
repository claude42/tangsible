package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/vaultcrypto"
)

func TestParseRekeyArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		want    RekeyArgs
		wantErr string
	}{
		{"a file", []string{"--rekey", "v.yml", "--vault-password-file", "old"},
			RekeyArgs{Args: Args{PasswordFile: "old"}, File: "v.yml"}, ""},
		{"all, with passthrough for the crawl", []string{"--rekey", "-a", "-i", "inv.ini", "--new-password-file=new"},
			RekeyArgs{All: true, NewPasswordFile: "new", Rest: []string{"-i", "inv.ini"}}, ""},
		{"dry run and yes", []string{"-n", "--yes", "--rekey", "v.yml"}, RekeyArgs{File: "v.yml", DryRun: true, Yes: true}, ""},
		{"one vault id", []string{"--rekey", "--vault-id", "prod@old", "v.yml"},
			RekeyArgs{Args: Args{VaultIDs: []string{"prod@old"}}, File: "v.yml"}, ""},
		{"neither file nor -a", []string{"--rekey"}, RekeyArgs{}, "a file or -a is required"},
		{"both", []string{"--rekey", "-a", "v.yml"}, RekeyArgs{}, "either a file or -a"},
		{"two vault ids", []string{"--rekey", "--vault-id", "a@x", "--vault-id", "b@y", "v.yml"}, RekeyArgs{}, "one --vault-id"},
		{"vault id and password file", []string{"--rekey", "--vault-id", "a@x", "--vault-password-file", "y", "v.yml"}, RekeyArgs{}, "given once"},
		{"encrypt vault id", []string{"--rekey", "--encrypt-vault-id", "a", "v.yml"}, RekeyArgs{}, "--encrypt-vault-id"},
		{"both new password sources", []string{"--rekey", "--ask-new-password", "--new-password-file", "n", "v.yml"}, RekeyArgs{}, "can't be used together"},
		{"dangling new password file", []string{"--rekey", "v.yml", "--new-password-file"}, RekeyArgs{}, "needs a value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseRekeyArgs(c.args)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want one with %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func vaultFile(t *testing.T, dir, name string, entries ...[3]string) string { // key, plain, label
	t.Helper()
	var b strings.Builder
	b.WriteString("plain: yes\n")
	for _, e := range entries {
		vs, err := vaultcrypto.EncryptLabeled(e[1], "old", e[2])
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString(e[0] + ": !vault |\n")
		for _, l := range strings.Split(vs, "\n") {
			b.WriteString("  " + l + "\n")
		}
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(b.String()), 0o640); err != nil {
		t.Fatal(err)
	}
	return p
}

func passwords(t *testing.T, dir string) (old, new string) {
	t.Helper()
	old, new = filepath.Join(dir, "old.txt"), filepath.Join(dir, "new.txt")
	os.WriteFile(old, []byte("old\n"), 0o600)
	os.WriteFile(new, []byte("new\n"), 0o600)
	return
}

func run(t *testing.T, a RekeyArgs, in string, interactive bool, crawl crawlFunc) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code = runRekey(a, &o, &e, strings.NewReader(in), interactive, passwordSources{}, crawl)
	return code, o.String(), e.String()
}

func TestRekeyOneFile(t *testing.T) {
	dir := t.TempDir()
	oldPw, newPw := passwords(t, dir)
	f := vaultFile(t, dir, "v.yml", [3]string{"a", "1", ""}, [3]string{"b", "2", ""})
	before, _ := os.ReadFile(f)
	a := RekeyArgs{Args: Args{PasswordFile: oldPw}, File: f, NewPasswordFile: newPw}

	// No terminal and no --yes: refused, nothing written.
	code, _, errs := run(t, a, "", false, nil)
	if code != 2 || !strings.Contains(errs, "--yes") {
		t.Errorf("code %d, %q", code, errs)
	}
	if now, _ := os.ReadFile(f); !bytes.Equal(now, before) {
		t.Fatal("written without a confirmation")
	}
	// Answering no.
	if code, out, _ := run(t, a, "n\n", true, nil); code != 1 || !strings.Contains(out, "Nothing written") {
		t.Errorf("no: code %d, %q", code, out)
	}
	// Dry run.
	a.DryRun = true
	code, out, _ := run(t, a, "", false, nil)
	if code != 0 || !strings.Contains(out, "2 value(s) would be rekeyed") {
		t.Errorf("dry: code %d, %q", code, out)
	}
	if now, _ := os.ReadFile(f); !bytes.Equal(now, before) {
		t.Fatal("a dry run wrote")
	}
	// For real, with --yes.
	a.DryRun, a.Yes = false, true
	code, out, errs = run(t, a, "", false, nil)
	if code != 0 {
		t.Fatalf("code %d, %q %q", code, out, errs)
	}
	for _, want := range []string{"2 value(s) rekeyed", "Rewrote 1 file(s)", "not stored anywhere", oldPw} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	now, _ := os.ReadFile(f)
	if bytes.Equal(now, before) || !strings.HasPrefix(string(now), "plain: yes\na: !vault |\n") {
		t.Errorf("content:\n%s", now)
	}
	if info, _ := os.Stat(f); info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", info.Mode())
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".v.yml.rekey-*")); len(m) != 0 {
		t.Errorf("temp files left: %v", m)
	}
	// Again: nothing to do, nothing written.
	code, out, _ = run(t, a, "", false, nil)
	if code != 0 || !strings.Contains(out, "already on the new password") || strings.Contains(out, "Rewrote") {
		t.Errorf("again: code %d, %q", code, out)
	}
}

func TestRekeyReportsWhatItLeaves(t *testing.T) {
	dir := t.TempDir()
	oldPw, newPw := passwords(t, dir)
	f := vaultFile(t, dir, "v.yml", [3]string{"a", "1", ""}, [3]string{"dev", "2", "dev"})
	g := vaultFile(t, dir, "w.yml", [3]string{"lost", "3", ""})
	vs, _ := vaultcrypto.EncryptLabeled("x", "somebody else's", "")
	os.WriteFile(g, []byte("lost: !vault |\n  "+strings.ReplaceAll(vs, "\n", "\n  ")+"\n"), 0o600)
	a := RekeyArgs{Args: Args{PasswordFile: oldPw}, All: true, NewPasswordFile: newPw, Yes: true}
	crawl := func([]string, string, ...string) ([]string, []string, error) {
		return []string{f, g, filepath.Join(dir, "gone.yml")}, nil, nil
	}
	code, out, _ := run(t, a, "", false, crawl)
	if code != 1 {
		t.Errorf("code %d: something was left", code)
	}
	for _, want := range []string{"v.yml: 1 value(s) rekeyed", "1 left alone (other vault id: dev)", "lost (line 1): the old password does not open it", "gone.yml", "can't be retired"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestRekeyRefusesBadPasswords(t *testing.T) {
	dir := t.TempDir()
	oldPw, newPw := passwords(t, dir)
	f := vaultFile(t, dir, "v.yml", [3]string{"a", "1", ""})
	if code, _, errs := run(t, RekeyArgs{Args: Args{PasswordFile: oldPw}, File: f, NewPasswordFile: oldPw, Yes: true}, "", false, nil); code != 1 || !strings.Contains(errs, "is the old one") {
		t.Errorf("same password: %d %q", code, errs)
	}
	empty := filepath.Join(dir, "empty")
	os.WriteFile(empty, []byte("\n"), 0o600)
	if code, _, errs := run(t, RekeyArgs{Args: Args{PasswordFile: oldPw}, File: f, NewPasswordFile: empty, Yes: true}, "", false, nil); code != 1 || !strings.Contains(errs, "empty") {
		t.Errorf("empty password: %d %q", code, errs)
	}
	if code, _, errs := run(t, RekeyArgs{Args: Args{PasswordFile: oldPw}, File: filepath.Join(dir, "none.yml"), NewPasswordFile: newPw, Yes: true}, "", false, nil); code != 1 || !strings.Contains(errs, "none.yml") {
		t.Errorf("missing file: %d %q", code, errs)
	}
}

func TestOldPasswordSpec(t *testing.T) {
	src := passwordSources{IdentityList: []string{"x@y"}, EnvFile: "env.txt"}
	if got := oldPasswordSpec(Args{VaultIDs: []string{"prod@p.txt"}}, src); got != (secretSpec{"prod", "p.txt"}) {
		t.Errorf("vault id: %+v", got)
	}
	if got := oldPasswordSpec(Args{PasswordFile: "f"}, src); got != (secretSpec{"default", "f"}) {
		t.Errorf("password file: %+v", got)
	}
	if got := oldPasswordSpec(Args{}, src); got != (secretSpec{"default", "env.txt"}) {
		t.Errorf("env: %+v", got)
	}
	if got := oldPasswordSpec(Args{}, passwordSources{}); got.Source != askSource {
		t.Errorf("prompt: %+v", got)
	}
}
