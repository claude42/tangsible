package session

import (
	"os"
	"path/filepath"
	"testing"

	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/source"
)

func stateWithTask(path string) *playbook.PlaybookState {
	return &playbook.PlaybookState{Plays: []*playbook.PlayNode{{
		Tasks: []*playbook.TaskNode{{Name: "t", Path: path}},
	}}}
}

// A task that ran from a file the startup index does not cover (an
// installed collection) gets that file read, once.
func TestIndexTaskFilesReadsAnUnknownFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "main.yml")
	if err := os.WriteFile(file, []byte("- name: one\n  ansible.builtin.debug:\n    msg: hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	key := file + ":1"
	s := &liveSession{state: stateWithTask(key), sourceIndex: source.TaskSourceIndex{}}
	s.indexTaskFiles()
	if got := s.sourceIndex[key]; got == "" {
		t.Fatalf("no source for %s: %v", key, s.sourceIndex)
	}

	// read once: not again, even when the file is gone
	delete(s.sourceIndex, key)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	s.indexTaskFiles()
	if _, ok := s.sourceIndex[key]; ok {
		t.Error("the file was read a second time")
	}
}

// What the index already knows stays as it is, and a path that is no file
// (or no index at all) is harmless.
func TestIndexTaskFilesLeavesKnownAndMissingAlone(t *testing.T) {
	s := &liveSession{state: stateWithTask("/a/b.yml:3"), sourceIndex: source.TaskSourceIndex{"/a/b.yml:3": "kept"}}
	s.indexTaskFiles()
	if s.sourceIndex["/a/b.yml:3"] != "kept" || len(s.taskFilesTried) != 0 {
		t.Errorf("known task touched: %v %v", s.sourceIndex, s.taskFilesTried)
	}
	s = &liveSession{state: stateWithTask("/nowhere/x.yml:1"), sourceIndex: source.TaskSourceIndex{}}
	s.indexTaskFiles()
	s = &liveSession{state: stateWithTask("/nowhere/x.yml:1")}
	s.indexTaskFiles() // nil index
}
