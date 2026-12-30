// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package eeinspect

import (
	"os"
	"strings"
	"testing"
)

// testdata/apple-inspect-multiarch.json is `container image inspect` of
// community-ansible-dev-tools (container 1.8.0), history, layers and env cut.
func TestParseAppleImageInspect(t *testing.T) {
	out, err := os.ReadFile("testdata/apple-inspect-multiarch.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ host, arch, digest, layer string }{
		{"arm64", "arm64", "sha256:4ffc00158a88", "sha256:3882d526caff"},
		{"amd64", "amd64", "sha256:076219b9497e", "sha256:61ab957dd430"},
		{"riscv64", "amd64", "sha256:076219b9497e", "sha256:61ab957dd430"}, // no variant: amd64
	} {
		info, err := ParseAppleImageInspect(out, tc.host)
		if err != nil {
			t.Fatal(err)
		}
		if info.Architecture != tc.arch || !strings.HasPrefix(info.Digest, tc.digest) || info.ID != info.Digest ||
			len(info.Layers) != 3 || !strings.HasPrefix(info.Layers[0], tc.layer) {
			t.Errorf("host %s: arch %s digest %s layers %v", tc.host, info.Architecture, info.Digest, info.Layers)
		}
		if info.OS != "linux" || info.User != "root" || info.Created.IsZero() || info.Size == 0 ||
			len(info.Tags) != 1 || info.Tags[0] != "ghcr.io/ansible/community-ansible-dev-tools:latest" {
			t.Errorf("host %s: %+v", tc.host, info)
		}
	}
	for _, bad := range []string{"", "[]", `[{"variants":[]}]`} {
		if _, err := ParseAppleImageInspect([]byte(bad), "arm64"); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestAppleLocalTags(t *testing.T) {
	ls := `[{"configuration":{"name":"ghcr.io/a/ee:1"}},{"configuration":{"name":"ghcr.io/a/ee:2"}},
		{"configuration":{"name":"ghcr.io/a/ee-other:1"}},{"configuration":{"name":"ghcr.io/a/ee@sha256:ab"}}]`
	got := appleLocalTags([]byte(ls), "ghcr.io/a/ee")
	if strings.Join(got, ",") != "ghcr.io/a/ee:1,ghcr.io/a/ee:2" {
		t.Errorf("got %v", got)
	}
}

func TestMissingImageMessageNamesTheEnginesPull(t *testing.T) {
	if m := missingImageMessage("container", "x:1", nil); !strings.Contains(m, "container image pull x:1") {
		t.Errorf("%s", m)
	}
	if m := missingImageMessage("podman", "x:1", nil); !strings.Contains(m, "podman pull x:1") {
		t.Errorf("%s", m)
	}
}
