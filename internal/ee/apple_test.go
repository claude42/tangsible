package ee

import (
	"reflect"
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

func TestAppleImage(t *testing.T) {
	const multi = `[{"id":"sha256:0123456789abcdef0123","variants":[` +
		`{"size":100,"platform":{"architecture":"amd64","os":"linux"}},` +
		`{"size":90,"platform":{"architecture":"arm64","os":"linux"}},` +
		`{"size":1,"platform":{"architecture":"unknown","os":"unknown"}}]}]`
	id, size, arches, err := AppleImage([]byte(multi), "arm64")
	if err != nil || id != "0123456789ab" || size != 90 || !reflect.DeepEqual(arches, []string{"amd64", "arm64"}) {
		t.Errorf("multi: %q %d %q %v", id, size, arches, err)
	}
	// No variant for the host: the first one's size.
	const amd = `[{"id":"0123456789abcdef","variants":[{"size":100,"platform":{"architecture":"amd64","os":"linux"}}]}]`
	if id, size, arches, err := AppleImage([]byte(amd), "arm64"); err != nil || id != "0123456789ab" || size != 100 || !reflect.DeepEqual(arches, []string{"amd64"}) {
		t.Errorf("amd64 only: %q %d %q %v", id, size, arches, err)
	}
	for _, bad := range []string{"", "[]", "{"} {
		if _, _, _, err := AppleImage([]byte(bad), "arm64"); err == nil {
			t.Errorf("AppleImage(%q): no error", bad)
		}
	}
}

func TestBuildArches(t *testing.T) {
	for _, c := range []struct {
		base []string
		host string
		want []string
	}{
		{[]string{"amd64"}, "arm64", []string{"amd64"}},          // the community images: Rosetta
		{[]string{"amd64", "arm64"}, "arm64", []string{"arm64"}}, // native when it can
		{[]string{"arm64"}, "arm64", []string{"arm64"}},
		{[]string{"s390x"}, "arm64", nil}, // the engine's default, which fails as the base does
		{nil, "arm64", nil},
	} {
		if got := BuildArches(c.base, c.host); !reflect.DeepEqual(got, c.want) {
			t.Errorf("BuildArches(%q, %s) = %q, want %q", c.base, c.host, got, c.want)
		}
	}
}
