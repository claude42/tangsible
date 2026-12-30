package ee

import (
	"strings"
	"testing"
)

func TestNeedsRosetta(t *testing.T) {
	const (
		multi = `[{"variants":[{"platform":{"architecture":"amd64","os":"linux"}},{"platform":{"architecture":"arm64","os":"linux"}}]}]`
		amd   = `[{"variants":[{"platform":{"architecture":"amd64","os":"linux"}}]}]`
		arm   = `[{"variants":[{"platform":{"architecture":"arm64","os":"linux"}}]}]`
		none  = `[{"variants":[]}]`
	)
	for _, c := range []struct {
		inspect, arch string
		want          bool
	}{
		{multi, "arm64", false}, {amd, "arm64", true}, {arm, "arm64", false},
		{none, "arm64", false}, {amd, "amd64", false},
	} {
		got, err := NeedsRosetta([]byte(c.inspect), c.arch)
		if err != nil || got != c.want {
			t.Errorf("NeedsRosetta(%s, %s) = %v, %v; want %v", c.inspect, c.arch, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "[]", "{"} {
		if _, err := NeedsRosetta([]byte(bad), "arm64"); err == nil {
			t.Errorf("NeedsRosetta(%q): no error", bad)
		}
	}
}

func TestAppleFileMounts(t *testing.T) {
	isDir := func(p string) bool { return !strings.HasSuffix(p, ".txt") }
	// The file's directory is mounted where the file would land: dropped.
	got, err := appleFileMounts([]Mount{
		{Host: "/p", Container: "/p"}, {Host: "/p/a.txt", Container: "/p/a.txt", ReadOnly: true},
		{Host: "/q/b.txt", Container: "/b.txt"},
	}, isDir)
	if err != nil || len(got) != 2 || got[1].Host != "/q/b.txt" {
		t.Errorf("got %v, %v", got, err)
	}
	// Elsewhere: an error, as the directory's mount would be lost.
	if _, err := appleFileMounts([]Mount{
		{Host: "/e", Container: "/runner/events"}, {Host: "/e/l.txt", Container: "/runner/l.txt"},
	}, isDir); err == nil || !strings.Contains(err.Error(), "/e/l.txt") {
		t.Errorf("err = %v", err)
	}
}
