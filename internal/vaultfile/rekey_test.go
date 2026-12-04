package vaultfile

import (
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/vaultcrypto"
)

// block is "key: !vault |" with the encrypted text indented by indent.
func block(t *testing.T, key, plain, pw, label, indent string) string {
	t.Helper()
	vs, err := vaultcrypto.EncryptLabeled(plain, pw, label)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(key + ": !vault |\n")
	for _, l := range strings.Split(vs, "\n") {
		b.WriteString(indent + l + "\n")
	}
	return b.String()
}

func TestRekeyValuesKeepsEverythingElse(t *testing.T) {
	src := "# secrets\n---\nname: plain   # stays\n" +
		block(t, "token", "t0", "old", "", "  ") +
		"\n# a gap\nnested:\n  deep:\n" + strings.ReplaceAll(block(t, "pw", "p1", "old", "", "      "), "pw:", "    pw:") +
		"list:\n  - a\n" +
		"after: 1\n"
	res, err := Rekey([]byte(src), "default", "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if res.Count(Rekeyed) != 2 || len(res.Items) != 2 {
		t.Fatalf("items = %+v", res.Items)
	}
	if res.Items[0].Name != "token" || res.Items[1].Name != "nested.deep.pw" {
		t.Errorf("names = %+v", res.Items)
	}
	out := string(res.Out)
	for _, keep := range []string{"# secrets\n---\nname: plain   # stays\ntoken: !vault |\n", "\n# a gap\nnested:\n  deep:\n    pw: !vault |\n", "list:\n  - a\nafter: 1\n"} {
		if !strings.Contains(out, keep) {
			t.Errorf("lost %q in\n%s", keep, out)
		}
	}
	if strings.Contains(out, "\n\n\n") || out == src {
		t.Errorf("unexpected layout:\n%s", out)
	}
	// Run again: everything is on the new password already.
	again, err := Rekey(res.Out, "default", "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if again.Count(AlreadyNew) != 2 || string(again.Out) != out {
		t.Errorf("second run: %+v", again.Items)
	}
	// And back: the new content really opens with the new password.
	back, err := Rekey(res.Out, "default", "new", "old")
	if err != nil || back.Count(Rekeyed) != 2 {
		t.Fatalf("back: %v %+v", err, back.Items)
	}
}

func TestRekeyValuesInListAndNoTrailingNewline(t *testing.T) {
	src := strings.TrimSuffix("keys:\n  - !vault |\n"+indentLines(t, "a", "old", "", "        ")+"  - plain\n", "\n")
	res, err := Rekey([]byte(src), "default", "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if res.Count(Rekeyed) != 1 || res.Items[0].Name != "keys[0]" {
		t.Fatalf("items = %+v", res.Items)
	}
	if !strings.HasSuffix(string(res.Out), "  - plain") {
		t.Errorf("the missing final newline changed: %q", res.Out)
	}
}

func indentLines(t *testing.T, plain, pw, label, indent string) string {
	t.Helper()
	vs, err := vaultcrypto.EncryptLabeled(plain, pw, label)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, l := range strings.Split(vs, "\n") {
		b.WriteString(indent + l + "\n")
	}
	return b.String()
}

func TestRekeyVaultIDs(t *testing.T) {
	src := block(t, "plain_id", "a", "old", "", "  ") +
		block(t, "prod", "b", "old", "prod", "  ") +
		block(t, "dev", "c", "devpw", "dev", "  ") +
		block(t, "wrong", "d", "other", "prod", "  ")
	cases := []struct {
		id   string
		want []RekeyStatus // in file order
	}{
		{"default", []RekeyStatus{Rekeyed, OtherID, OtherID, OtherID}},
		{"prod", []RekeyStatus{OtherID, Rekeyed, OtherID, NotOpened}},
	}
	for _, c := range cases {
		res, err := Rekey([]byte(src), c.id, "old", "new")
		if err != nil {
			t.Fatal(err)
		}
		for i, w := range c.want {
			if res.Items[i].Status != w {
				t.Errorf("id %s, %s: status %v, want %v", c.id, res.Items[i].Name, res.Items[i].Status, w)
			}
		}
	}
	// The vault id stays.
	res, _ := Rekey([]byte(src), "prod", "old", "new")
	if !strings.Contains(string(res.Out), "$ANSIBLE_VAULT;1.2;AES256;prod") {
		t.Error("the label is gone")
	}
}

func TestRekeyWholeFile(t *testing.T) {
	vs, err := vaultcrypto.EncryptLabeled("a: 1\nb: 2\n", "old", "prod")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Rekey([]byte(vs+"\n"), "prod", "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if res.Count(Rekeyed) != 1 || res.Items[0].Name != WholeFileName {
		t.Fatalf("items = %+v", res.Items)
	}
	plain, err := vaultcrypto.Decrypt(string(res.Out), "new")
	if err != nil || plain != "a: 1\nb: 2\n" {
		t.Errorf("plain = %q, %v", plain, err)
	}
	if !strings.HasPrefix(string(res.Out), "$ANSIBLE_VAULT;1.2;AES256;prod\n") || !strings.HasSuffix(string(res.Out), "\n") {
		t.Errorf("header or final newline: %q", res.Out)
	}
	if r, _ := Rekey([]byte(vs+"\n"), "default", "old", "new"); r.Items[0].Status != OtherID {
		t.Errorf("another id: %+v", r.Items)
	}
	if r, _ := Rekey([]byte(vs+"\n"), "prod", "nope", "new"); r.Items[0].Status != NotOpened || string(r.Out) != vs+"\n" {
		t.Errorf("wrong password: %+v", r.Items)
	}
}

func TestRekeyLeavesWhatItDoesNotUnderstand(t *testing.T) {
	vs, _ := vaultcrypto.EncryptLabeled("x", "old", "")
	src := "inline: !vault \"" + strings.ReplaceAll(vs, "\n", "\\n") + "\"\n"
	res, err := Rekey([]byte(src), "default", "old", "new")
	if err != nil {
		t.Fatal(err)
	}
	if res.Items[0].Status != Unsupported || string(res.Out) != src {
		t.Errorf("items = %+v", res.Items)
	}
	if _, err := Rekey([]byte("a: [unclosed\n"), "default", "old", "new"); err == nil {
		t.Error("invalid YAML is an error")
	}
	if r, err := Rekey([]byte("plain: 1\n"), "default", "old", "new"); err != nil || len(r.Items) != 0 {
		t.Errorf("a file without vaulted values: %+v %v", r.Items, err)
	}
}
