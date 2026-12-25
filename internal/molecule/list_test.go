package molecule

import (
	"reflect"
	"testing"
)

const listOut = `---
- Converged: 'true'
  Created: 'true'
  Driver Name: podman
  Instance Name: debian13
  Provisioner Name: ansible
  Scenario Name: default
- Converged: 'false'
  Created: 'false'
  Driver Name: podman
  Instance Name: fedora44
  Provisioner Name: ansible
  Scenario Name: default
`

func TestParseList(t *testing.T) {
	want := []Instance{
		{Name: "debian13", Scenario: "default", Driver: "podman", Created: true, Converged: true},
		{Name: "fedora44", Scenario: "default", Driver: "podman"},
	}
	if got := ParseList(listOut); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseListWithColourCodes(t *testing.T) {
	coloured := "\x1b[38;2;248;248;242;48;2;39;40;34m---\x1b[0m\n\x1b[48;2;39;40;34m-\x1b[0m Converged: 'false'\n  Created: 'true'\n  Instance Name: a\n  Scenario Name: s\n"
	got := ParseList(coloured)
	if len(got) != 1 || got[0].Name != "a" || got[0].Scenario != "s" || !got[0].Created || got[0].Converged {
		t.Errorf("got %+v", got)
	}
}

func TestParseListUnquotedBooleans(t *testing.T) {
	got := ParseList("- Created: true\n  Converged: false\n  Instance Name: a\n  Scenario Name: s\n")
	if len(got) != 1 || !got[0].Created || got[0].Converged {
		t.Errorf("got %+v", got)
	}
}

func TestParseListUnreadable(t *testing.T) {
	for _, in := range []string{"", "not: [a list", "- 1\n- 2\n", "[]"} {
		if got := ParseList(in); len(got) != 0 {
			t.Errorf("%q gave %+v", in, got)
		}
	}
}

func TestLoginArgs(t *testing.T) {
	want := []string{"login", "-s", "default", "-h", "debian13"}
	if got := LoginArgs(Instance{Name: "debian13", Scenario: "default"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}
