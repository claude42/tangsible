package eebuild

import (
	"reflect"
	"testing"
)

func TestBaseImage(t *testing.T) {
	for def, want := range map[string]string{
		"version: 3\nimages:\n  base_image:\n    name: ghcr.io/x/base:1\n": "ghcr.io/x/base:1",
		"version: 3\n": "",
	} {
		if got, err := BaseImage([]byte(def)); err != nil || got != want {
			t.Errorf("BaseImage(%q) = %q, %v; want %q", def, got, err, want)
		}
	}
	if _, err := BaseImage([]byte("images: [")); err == nil {
		t.Error("broken YAML: no error")
	}
}

func TestAppleBuildArgs(t *testing.T) {
	got := AppleBuildArgs("/tmp/c", []string{"a:1", "a:latest"}, []string{"amd64"}, true)
	want := []string{"build", "--progress", "plain", "-f", "/tmp/c/Containerfile", "-t", "a:1", "-t", "a:latest", "--arch", "amd64", "--no-cache", "/tmp/c"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// No architecture: the engine's default; the cache is used.
	got = AppleBuildArgs("/tmp/c", []string{"a:1"}, nil, false)
	want = []string{"build", "--progress", "plain", "-f", "/tmp/c/Containerfile", "-t", "a:1", "/tmp/c"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// From a real `container build --progress plain --arch amd64 --arch arm64`
// of ansible-builder's context, cut down: each platform's four stages count
// on their own.
func TestTrackerAppleTwoPlatforms(t *testing.T) {
	var tr Tracker
	for _, l := range []string{
		"#6 [linux/amd64 base 1/4] COPY _build/scripts/ /output/scripts/",
		"#7 [linux/arm64 base 1/4] COPY _build/scripts/ /output/scripts/",
		"#8 [linux/amd64 base 4/4] RUN /output/scripts/pip_install /usr/bin/python3",
	} {
		tr.Feed(l)
	}
	f, ok := tr.Fraction()
	// amd64 base: 3 of 4 steps done; 8 stages assumed from here (two
	// platforms seen): (0.75 + 0) / 8, at least as the code counts them.
	if !ok || f <= 0 || f >= 0.25 {
		t.Errorf("fraction = %v, %v", f, ok)
	}
}
