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

package complete

import (
	"bytes"
	"slices"
	"testing"
)

func fakeDeps(t *testing.T) (Deps, *[][]string, *[]string) {
	t.Helper()
	var hostArgs [][]string
	var playbooks []string
	return Deps{
		Tags: func(p string) []string {
			playbooks = append(playbooks, p)
			return []string{"always", "never", "nginx", "nfs", "web"}
		},
		Hosts: func(a []string) []string {
			hostArgs = append(hostArgs, a)
			return []string{"all", "web", "db", "web1", "web2", "db1", "web1"}
		},
		DefaultPlaybook: func() string { return "site.yml" },
	}, &hostArgs, &playbooks
}

func TestComplete_Tags(t *testing.T) {
	cases := []struct {
		name  string
		words []string
		cur   string
		want  []string
	}{
		{"prefix", []string{"run", "site.yml", "-t"}, "n", []string{"never", "nfs", "nginx"}},
		{"empty offers all", []string{"run", "-t"}, "", []string{"always", "never", "nfs", "nginx", "web"}},
		{"after a comma only the last item completes", []string{"run", "-t"}, "web,n", []string{"web,never", "web,nfs", "web,nginx"}},
		{"implicit run", []string{"site.yml", "--skip-tags"}, "ng", []string{"nginx"}},
		{"debug", []string{"debug", "site.yml", "-t"}, "w", []string{"web"}},
		{"no match", []string{"run", "-t"}, "zzz", nil},
		{"not for host verbs", []string{"hosts", "-t"}, "", nil},
		{"not for ee", []string{"ee", "build", "-t"}, "", nil},
		{"unknown verb", []string{"bogus", "-t"}, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _, _ := fakeDeps(t)
			if got := Complete(d, KindTags, c.cur, c.words); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestComplete_TagsPlaybookChoice(t *testing.T) {
	d, _, playbooks := fakeDeps(t)
	Complete(d, KindTags, "", []string{"run", "-i", "hosts.ini", "other.yml", "-t"})
	Complete(d, KindTags, "", []string{"run", "-t"})
	if want := []string{"other.yml", "site.yml"}; !slices.Equal(*playbooks, want) {
		t.Errorf("playbooks = %v, want %v (the typed one, else the default)", *playbooks, want)
	}
}

func TestComplete_Hosts(t *testing.T) {
	cases := []struct {
		name string
		cur  string
		want []string
	}{
		{"prefix, hosts and groups, no duplicates", "web", []string{"web", "web1", "web2"}},
		{"colon pattern", "db:we", []string{"db:web", "db:web1", "db:web2"}},
		{"comma list", "db,we", []string{"db,web", "db,web1", "db,web2"}},
		{"exclusion", "all:!we", []string{"all:!web", "all:!web1", "all:!web2"}},
		{"intersection", "web:&d", []string{"web:&db", "web:&db1"}},
		{"leading modifier", "!d", []string{"!db", "!db1"}},
		{"regular expression", "~we", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _, _ := fakeDeps(t)
			if got := Complete(d, KindHosts, c.cur, []string{"run", "site.yml", "-l"}); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestComplete_HostsVerbs(t *testing.T) {
	for verb, want := range map[string]bool{"run": true, "rerun": true, "role": true, "debug": true, "view": true, "hosts": false, "vault": false, "template": false} {
		d, _, _ := fakeDeps(t)
		if got := len(Complete(d, KindHosts, "", []string{verb, "-l"})) > 0; got != want {
			t.Errorf("verb %s: offered = %v, want %v", verb, got, want)
		}
	}
}

func TestComplete_HostsForwardsInventoryOptions(t *testing.T) {
	d, hostArgs, _ := fakeDeps(t)
	Complete(d, KindHosts, "", []string{"run", "site.yml", "-i", "a.ini", "--inventory=b.ini", "-t", "x", "--limit", "y", "--vault-id", "v@prompt", "-e", "k=v", "-v", "-l"})
	want := []string{"-i", "a.ini", "--inventory=b.ini", "--vault-id", "v@prompt", "-e", "k=v"}
	if len(*hostArgs) != 1 || !slices.Equal((*hostArgs)[0], want) {
		t.Errorf("ansible-inventory args = %v, want %v (only what it understands)", *hostArgs, want)
	}
}

func TestRun_PrintsOnePerLineAndNothingOnBadInput(t *testing.T) {
	var out bytes.Buffer
	Run([]string{"bogus-kind", "x", "--", "run"}, &out)
	Run([]string{"tags"}, &out)
	if out.Len() != 0 {
		t.Errorf("printed %q for input it cannot answer", out.String())
	}
}
