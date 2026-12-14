package eeinit

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWrapCommentsBreaksLongComments(t *testing.T) {
	long := strings.Repeat("word ", 50)
	in := "a: 1\n    # " + long + "\n    - pkg   # " + long + "\nb: 2"
	got := wrapComments(in, 60)
	for _, l := range strings.Split(got, "\n") {
		if utf8.RuneCountInString(l) > 60 {
			t.Errorf("line too long (%d): %q", utf8.RuneCountInString(l), l)
		}
	}
	if !strings.Contains(got, "    - pkg   # word") {
		t.Errorf("entry lost its comment start:\n%s", got)
	}
	if strings.Count(got, "word") != 100 {
		t.Errorf("words lost:\n%s", got)
	}
	for _, l := range strings.Split(got, "\n")[1:] {
		if l != "a: 1" && l != "b: 2" && !strings.Contains(l, "# ") {
			t.Errorf("continuation without #: %q", l)
		}
	}
}

func TestWrapCommentsLeavesShortAndYAMLAlone(t *testing.T) {
	long := "key: " + strings.Repeat("x", 100)
	in := "# short\n" + long + "\n"
	if got := wrapComments(in, 60); got != in {
		t.Errorf("changed:\n%s", got)
	}
}

func TestDraftLinesStayShort(t *testing.T) {
	out, _ := Draft(Inputs{Playbook: "site.yml", Todos: []Todo{{Loc: "roles/x/tasks/main.yml:1", What: strings.Repeat("a long explanation ", 20)}}})
	for _, l := range strings.Split(out, "\n") {
		if utf8.RuneCountInString(l) > maxLineLen {
			t.Errorf("line of %d characters: %q", utf8.RuneCountInString(l), l)
		}
	}
}
