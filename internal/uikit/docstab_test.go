// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package uikit

import (
	"strings"
	"testing"
)

func TestDocsURL(t *testing.T) {
	cases := map[string]string{
		"> MODULE ansible.builtin.copy (/usr/lib/python3/ansible/modules/copy.py)\n\n  Copies files": "https://docs.ansible.com/ansible/latest/collections/ansible/builtin/copy_module.html",
		"> MODULE community.general.ufw (/x/ufw.py)\n":                                               "https://docs.ansible.com/ansible/latest/collections/community/general/ufw_module.html",
		"> ANSIBLE.BUILTIN.SHELL    (/usr/lib/shell.py)\n":                                           "https://docs.ansible.com/ansible/latest/collections/ansible/builtin/shell_module.html",
		"> MODULE ansible.legacy.ping (/x)\n":                                                        "",
		"> MODULE shell (/x)\n":                                                                      "",
		"Could not find documentation":                                                               "",
		"":                                                                                           "",
	}
	for in, want := range cases {
		got, name := DocsURL(in)
		if got != want || (want == "") != (name == "") {
			t.Errorf("DocsURL(%q) = %q, %q; want %q", in, got, name, want)
		}
	}
	if _, name := DocsURL("> ANSIBLE.BUILTIN.SHELL    (/x)\n"); name != "ansible.builtin.shell" {
		t.Errorf("name = %q", name)
	}
}

func TestBuildDocsTabLink(t *testing.T) {
	url := "https://docs.ansible.com/ansible/latest/collections/ansible/builtin/copy_module.html"
	got := BuildDocsTab(ResolvedRender{Text: "> MODULE ansible.builtin.copy (/x)\n\n  Copies [files]\n"})
	if !strings.Contains(got, "Online:") || !strings.Contains(got, "[:::"+url+"]ansible.builtin.copy on docs.ansible.com[:::-]") || !strings.Contains(got, "Copies [files[]") {
		t.Errorf("BuildDocsTab = %q", got)
	}
	if failed := BuildDocsTab(ResolvedRender{Err: "boom"}); strings.Contains(failed, "Online:") || !strings.Contains(failed, "boom") {
		t.Errorf("a failed fetch: %q", failed)
	}
	if plain := BuildDocsTab(ResolvedRender{Text: "no header"}); strings.Contains(plain, "Online:") || plain != "no header" {
		t.Errorf("no module name: %q", plain)
	}
}
