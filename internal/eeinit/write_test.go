package eeinit

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const wbase = "execution-environment.yml"

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	return dirNames(dir)
}

func TestWriteNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	res, err := WriteDraft(path, []byte("v1\n"), true)
	if err != nil || !res.Created || res.Replaced || res.Unchanged || res.Backup != "" {
		t.Fatalf("%+v, %v", res, err)
	}
	if read(t, path) != "v1\n" {
		t.Error("content")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", fi.Mode())
	}
	// no temporary file is left
	if got := names(t, dir); !reflect.DeepEqual(got, []string{wbase}) {
		t.Errorf("directory: %v", got)
	}
}

func TestWriteChangedKeepsBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	os.WriteFile(path, []byte("old\n"), 0o640)
	res, err := WriteDraft(path, []byte("new\n"), true)
	if err != nil || !res.Replaced || res.Backup != wbase+".1" {
		t.Fatalf("%+v, %v", res, err)
	}
	if read(t, path) != "new\n" || read(t, path+".1") != "old\n" {
		t.Errorf("content: %q / %q", read(t, path), read(t, path+".1"))
	}
	// the permissions of the file survive (new file and backup)
	for _, p := range []string{path, path + ".1"} {
		if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
			t.Errorf("%s mode %v", p, fi.Mode())
		}
	}
	if got := names(t, dir); len(got) != 2 {
		t.Errorf("directory: %v", got)
	}
	// the next change: the newest backup is still .1, the older one moved to .2
	res, err = WriteDraft(path, []byte("newer\n"), true)
	if err != nil || res.Backup != wbase+".1" || read(t, path+".1") != "new\n" || read(t, path+".2") != "old\n" {
		t.Errorf("%+v, %v", res, err)
	}
}

func TestWriteUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	os.WriteFile(path, []byte("same\n"), 0o644)
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(path, past, past)
	res, err := WriteDraft(path, []byte("same\n"), true)
	if err != nil || !res.Unchanged || res.Replaced || res.Backup != "" {
		t.Fatalf("%+v, %v", res, err)
	}
	if fi, _ := os.Stat(path); !fi.ModTime().Equal(past.Truncate(time.Second)) && time.Since(fi.ModTime()) < time.Hour {
		t.Errorf("an unchanged file was rewritten")
	}
	if got := names(t, dir); !reflect.DeepEqual(got, []string{wbase}) {
		t.Errorf("directory: %v", got)
	}
}

func TestWriteKeepsFiveBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	other := filepath.Join(dir, wbase+".bak")
	os.WriteFile(other, []byte("mine\n"), 0o644)
	os.WriteFile(path, []byte("v0\n"), 0o644)
	var last WriteResult
	for i := 1; i <= 8; i++ {
		var err error
		if last, err = WriteDraft(path, []byte("v"+string(rune('0'+i))+"\n"), true); err != nil {
			t.Fatal(err)
		}
	}
	// the newest backup is always .1: .1 to .5 hold v7 down to v3
	for n := 1; n <= 5; n++ {
		want := "v" + string(rune('0'+8-n)) + "\n"
		if got := read(t, path+"."+string(rune('0'+n))); got != want {
			t.Errorf(".%d holds %q, want %q", n, got, want)
		}
	}
	if _, err := os.Stat(path + ".6"); err == nil {
		t.Error("a sixth backup exists")
	}
	if read(t, path) != "v8\n" {
		t.Errorf("content: %q", read(t, path))
	}
	if !reflect.DeepEqual(last.Pruned, []string{wbase + ".5"}) || last.Backup != wbase+".1" {
		t.Errorf("the last write: %+v", last)
	}
	if read(t, other) != "mine\n" {
		t.Error("a file that is not a backup was touched")
	}
}

// Gaps move up by one like everything else; names outside .1 to .5 are left alone.
func TestWriteRotationGapsAndOtherNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	files := map[string]string{"": "cur", ".1": "b1", ".3": "b3", ".7": "legacy7", ".0": "zero", ".01": "oh-one"}
	for suffix, content := range files {
		os.WriteFile(path+suffix, []byte(content+"\n"), 0o644)
	}
	res, err := WriteDraft(path, []byte("new\n"), true)
	if err != nil || res.Backup != wbase+".1" || len(res.Pruned) != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	want := map[string]string{"": "new", ".1": "cur", ".2": "b1", ".4": "b3", ".7": "legacy7", ".0": "zero", ".01": "oh-one"}
	for suffix, content := range want {
		if got := read(t, path+suffix); got != content+"\n" {
			t.Errorf("%s holds %q, want %q", wbase+suffix, got, content)
		}
	}
	if _, err := os.Stat(path + ".3"); err == nil {
		t.Error(".3 should have moved to .4")
	}
}

func TestWriteNoBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	os.WriteFile(path, []byte("old\n"), 0o644)
	os.WriteFile(path+".1", []byte("older\n"), 0o644)
	res, err := WriteDraft(path, []byte("new\n"), false)
	if err != nil || !res.Replaced || res.Backup != "" || len(res.Pruned) != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	if read(t, path) != "new\n" || read(t, path+".1") != "older\n" {
		t.Error("content")
	}
	if got := names(t, dir); len(got) != 2 {
		t.Errorf("a backup was made or removed: %v", got)
	}
}

func TestWriteRefusesSymlinkAndDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.yml")
	os.WriteFile(target, []byte("keep\n"), 0o644)
	link := filepath.Join(dir, wbase)
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks")
	}
	if err := CheckOutputPath(link); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlink: %v", err)
	}
	if _, err := WriteDraft(link, []byte("new\n"), true); err == nil {
		t.Error("a symlink must be refused")
	}
	if read(t, target) != "keep\n" {
		t.Error("the symlink's target was written")
	}
	d := filepath.Join(dir, "sub", wbase)
	os.MkdirAll(d, 0o755)
	if err := CheckOutputPath(d); err == nil || !strings.Contains(err.Error(), "directory") {
		t.Errorf("directory: %v", err)
	}
	if err := CheckOutputPath(filepath.Join(dir, "missing.yml")); err != nil {
		t.Errorf("a missing file is fine: %v", err)
	}
}

func TestWriteRemovesStaleTemps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	stale := filepath.Join(dir, tempPrefix(wbase)+"old")
	fresh := filepath.Join(dir, tempPrefix(wbase)+"fresh")
	os.WriteFile(stale, []byte("x"), 0o600)
	os.WriteFile(fresh, []byte("x"), 0o600)
	past := time.Now().Add(-3 * time.Hour)
	os.Chtimes(stale, past, past)
	if _, err := WriteDraft(path, []byte("v\n"), true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("a stale temporary file was left")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a recent temporary file (maybe another run's) was removed")
	}
}

// A crash after the backup and before the rename (steps 2 and 3 only): the
// output file is whole, the backup exists, and a later run recovers.
func TestCrashBetweenBackupAndRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	os.WriteFile(path, []byte("old\n"), 0o644)
	tmp, err := stageTemp(path, []byte("new\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	backup, _, err := rotateBackups(path)
	if err != nil || backup != wbase+".1" {
		t.Fatalf("%q, %v", backup, err)
	}
	// ... killed here: the output path still holds the complete old file
	if read(t, path) != "old\n" || read(t, path+".1") != "old\n" {
		t.Fatalf("state after the crash: %q %q", read(t, path), read(t, path+".1"))
	}
	if _, err := os.Stat(tmp); err != nil {
		t.Fatal("the temporary file is expected to be left behind")
	}
	// a full run recovers: the new content, the old one again as .1 and .2
	// (harmless), the stray temp is young so it stays (it is not ours to delete)
	res, err := WriteDraft(path, []byte("new\n"), true)
	if err != nil || !res.Replaced || read(t, path) != "new\n" {
		t.Fatalf("%+v, %v", res, err)
	}
	if read(t, path+".1") != "old\n" || read(t, path+".2") != "old\n" {
		t.Error("backups after recovering")
	}
}

// A crash while staging: the temporary file is incomplete, the output file untouched.
func TestStageFailureLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing-dir", wbase)
	if _, err := WriteDraft(path, []byte("x"), true); err == nil {
		t.Error("expected an error for a missing directory")
	}
	if got := names(t, dir); len(got) != 0 && !(len(got) == 1 && got[0] == "missing-dir") {
		t.Errorf("directory: %v", got)
	}
}

// A file that appears between the check and the link is "existing", not clobbered.
func TestAppearingFileIsNotClobbered(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, wbase)
	tmp, err := stageTemp(path, []byte("ours\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte("theirs\n"), 0o644) // appears now
	if err := os.Link(tmp, path); err == nil {
		t.Fatal("link must not overwrite")
	}
	if read(t, path) != "theirs\n" {
		t.Error("clobbered")
	}
	// the full procedure on a directory where the file is there treats it as existing
	res, err := WriteDraft(path, []byte("ours\n"), true)
	if err != nil || !res.Replaced || res.Backup != wbase+".1" || read(t, path+".1") != "theirs\n" {
		t.Errorf("%+v, %v", res, err)
	}
}

func TestSummary(t *testing.T) {
	rep := Report{Collections: 3, Pinned: 3, Todos: 3, Implied: 1, Binaries: 3}
	got := Summary(WriteResult{Replaced: true, Backup: wbase + ".1"}, rep, false)
	want := "Created execution-environment.yml. The previous file is saved as execution-environment.yml.1.\n" +
		"\n" +
		"3 collection(s) (3 pinned from this host).\n" +
		"1 package(s) added for lookups or modules; review them in the draft.\n" +
		"3 binaries used on the controller are missing from the base image; see the draft.\n" +
		"\n" +
		"3 TODO(s) to resolve in this file.\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// nothing to report beyond the file: no empty blocks
	got = Summary(WriteResult{Created: true}, Report{Collections: 1, Pinned: 0}, false)
	if got != "Created execution-environment.yml.\n\n1 collection(s).\n" {
		t.Errorf("plain: %q", got)
	}
	// from Galaxy, and deprecated ones
	got = Summary(WriteResult{Created: true}, Report{Collections: 3, Pinned: 2, FromGalaxy: 1, Deprecated: 1}, false)
	if got != "Created execution-environment.yml.\n\n3 collection(s) (2 pinned from this host, 1 from Galaxy).\n1 collection(s) deprecated on Galaxy; see the comment in the draft.\n" {
		t.Errorf("galaxy: %q", got)
	}
	got = Summary(WriteResult{Created: true}, Report{Collections: 2, FromGalaxy: 2}, false)
	if got != "Created execution-environment.yml.\n\n2 collection(s) (2 from Galaxy).\n" {
		t.Errorf("galaxy only: %q", got)
	}
	// TODOs only: one empty line before them
	got = Summary(WriteResult{Created: true}, Report{Todos: 2}, false)
	if got != "Created execution-environment.yml.\n\n2 TODO(s) to resolve in this file.\n" {
		t.Errorf("todos only: %q", got)
	}
	// one binary: singular
	got = Summary(WriteResult{Created: true}, Report{Collections: 2, Pinned: 2, Binaries: 1}, false)
	if !strings.Contains(got, "\n\n2 collection(s) (2 pinned from this host).\n1 binary used on the controller is missing") {
		t.Errorf("singular: %q", got)
	}
	// no backup, pruned backups, unchanged
	got = Summary(WriteResult{Replaced: true}, Report{}, true)
	if !strings.Contains(got, "replaced without a backup (--no-backup)") {
		t.Errorf("no-backup: %q", got)
	}
	got = Summary(WriteResult{Replaced: true, Backup: wbase + ".1", Pruned: []string{wbase + ".5"}}, Report{}, false)
	if !strings.Contains(got, "saved as execution-environment.yml.1.\nRemoved the oldest backup(s): execution-environment.yml.5.") {
		t.Errorf("pruned: %q", got)
	}
	got = Summary(WriteResult{Unchanged: true}, Report{Todos: 1, Binaries: 2}, false)
	if !strings.HasPrefix(got, "execution-environment.yml is unchanged.\n\n2 binaries") || !strings.HasSuffix(got, "\n\n1 TODO(s) to resolve in this file.\n") {
		t.Errorf("unchanged: %q", got)
	}
}

func TestSummaryForNamesTheFile(t *testing.T) {
	got := SummaryFor("ee/prod.yml", WriteResult{Created: true}, Report{}, false)
	if !strings.HasPrefix(got, "Created ee/prod.yml.") {
		t.Errorf("created: %q", got)
	}
	if got := SummaryFor("ee/prod.yml", WriteResult{Unchanged: true}, Report{}, false); !strings.HasPrefix(got, "ee/prod.yml is unchanged.") {
		t.Errorf("unchanged: %q", got)
	}
	if got := SummaryFor("prod.yml", WriteResult{Replaced: true, Backup: "prod.yml.2"}, Report{}, false); !strings.Contains(got, "saved as prod.yml.2") {
		t.Errorf("backup: %q", got)
	}
}
