package debugverb

import (
	"reflect"
	"testing"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/source"
)

func nodes(names ...string) []*playbook.TaskNode {
	var out []*playbook.TaskNode
	for _, n := range names {
		out = append(out, newEmptyTaskNode(n, false))
	}
	return out
}

func TestLocationKey_NthOfTheSameName(t *testing.T) {
	locs := []source.TaskLocation{
		{Path: "/p/site.yml", StartLine: 5, Name: "same"},
		{Path: "/p/site.yml", StartLine: 9, Name: "other"},
		{Path: "/p/site.yml", StartLine: 12, Name: "same"},
	}
	ns := nodes("same", "other", "same")
	for i, want := range []string{"/p/site.yml:5", "/p/site.yml:9", "/p/site.yml:12"} {
		if got := LocationKey(ns, ns[i], locs); got != want {
			t.Errorf("node %d = %q, want %q", i, got, want)
		}
	}
}

func TestLocationKey_KnownPathWinsAndUnknownFallsBack(t *testing.T) {
	ns := nodes("a", "b")
	ns[0].Path = "/p/x.yml:3"
	locs := []source.TaskLocation{{Path: "/p/y.yml", StartLine: 1, Name: "a"}}
	if got := LocationKey(ns, ns[0], locs); got != "/p/x.yml:3" {
		t.Errorf("a task that has run keeps its reported path: %q", got)
	}
	if got := LocationKey(ns, ns[1], locs); got != "" {
		t.Errorf("no such name in the files = %q, want \"\"", got)
	}
	if got := LocationKey(ns, newEmptyTaskNode("a", false), locs); got != "" {
		t.Errorf("a node outside the skeleton = %q, want \"\"", got)
	}
}

func TestLocationKey_RoleTasksAndOnePlaceRunTwice(t *testing.T) {
	locs := []source.TaskLocation{{Path: "/p/roles/r/tasks/main.yml", StartLine: 2, Name: "install"}}
	ns := nodes("r : install", "r : install") // the role is used by two plays
	for i := range ns {
		if got := LocationKey(ns, ns[i], locs); got != "/p/roles/r/tasks/main.yml:2" {
			t.Errorf("node %d = %q", i, got)
		}
	}
}

func TestRemapLocationKeys(t *testing.T) {
	old := []source.TaskLocation{
		{Path: "/p/a.yml", StartLine: 3, Name: "x"},
		{Path: "/p/a.yml", StartLine: 8, Name: "x"},
		{Path: "/p/a.yml", StartLine: 12, Name: "gone"},
	}
	// two lines inserted at the top; the first "x" deleted; "gone" deleted
	new := []source.TaskLocation{{Path: "/p/a.yml", StartLine: 10, Name: "x"}}
	got := RemapLocationKeys([]string{"/p/a.yml:8", "/p/a.yml:12", "TASK: by label", "/p/other.yml:1"}, old, new)
	// :8 was the second "x" and there is only one now: dropped; :12 gone: dropped.
	if want := []string{"TASK: by label", "/p/other.yml:1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	got = RemapLocationKeys([]string{"/p/a.yml:3"}, old, new)
	if want := []string{"/p/a.yml:10"}; !reflect.DeepEqual(got, want) {
		t.Errorf("first x: got %v, want %v", got, want)
	}
}
