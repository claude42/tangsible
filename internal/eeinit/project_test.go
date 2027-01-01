package eeinit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A playbook that is not YAML is an error. The scan skips such a file, so it
// used to give a draft of nothing and exit status 0.
func TestCheckPlaybookYAML(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	for name, text := range map[string]string{
		"plain":      "- hosts: all\n  tasks:\n    - ansible.builtin.ping:\n",
		"empty":      "",
		"vaulted":    "$ANSIBLE_VAULT;1.1;AES256\n6162\n",
		"custom tag": "- hosts: all\n  vars:\n    x: !vault |\n      $ANSIBLE_VAULT;1.1;AES256\n      6162\n",
	} {
		if err := CheckPlaybookYAML(write(name+".yml", text)); err != nil {
			t.Errorf("%s: %v, want none", name, err)
		}
	}

	bad := write("bad.yml", "- hosts: all\n  tasks:\n    - ansible.posix.firewalld: {service: http\n")
	err := CheckPlaybookYAML(bad)
	if err == nil {
		t.Fatal("a playbook with an unclosed {} was accepted")
	}
	if msg := err.Error(); !strings.Contains(msg, bad) || !strings.Contains(msg, "not valid YAML") || strings.Contains(msg, "yaml: ") {
		t.Errorf("error = %q, want the file named, \"not valid YAML\" and no library prefix", msg)
	}
}
