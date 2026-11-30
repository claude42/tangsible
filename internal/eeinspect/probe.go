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

// Package eeinspect is `tangsible ee inspect` (design-docs/EEinspect.md): it
// describes an existing execution-environment image - what it is built on,
// its Python and ansible, collections and system packages - in a tabbed
// view. The parsers, the base-image comparison and the text of every tab are
// pure; run.go and tui.go do the running and the screen.
package eeinspect

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
)

// ProbeScript is what runs inside the image (python3 -c): one JSON document on
// stdout, the binaries to look for as arguments.
//
//go:embed probe.py
var ProbeScript string

// Binaries are looked for in the image (design-docs/EEinspect.md, "What to
// collect").
var Binaries = []string{"ssh", "sshpass", "git", "rsync", "kubectl", "curl", "jq", "podman", "mkfifo"}

// Package is an installed system package.
type Package struct {
	Name, Version string
	// Installed is the install time (Unix seconds), 0 when unknown (dpkg and
	// apk don't record one).
	Installed int64
}

// Pip is an installed Python package.
type Pip struct{ Name, Version string }

// Collection is an installed Ansible collection.
type Collection struct{ Name, Version, Path string }

// Probe is what the probe script found in one image.
type Probe struct {
	OSName         string // PRETTY_NAME
	OSID, OSLike   string
	OSVersion      string
	PackageManager string // the first of dnf, microdnf, yum, apt-get, apk, zypper found; "" for none
	Family         string // "rpm", "dpkg", "apk" or ""
	Packages       []Package
	Python, PyVer  string
	Pip            []Pip
	Core, Runner   string // ansible-core and ansible-runner versions, "" when absent
	Collections    []Collection
	// Binaries is each binary asked about and where it is, "" if missing.
	Binaries   map[string]string
	Env        map[string]string // ANSIBLE_* in the image's environment
	AnsibleCfg []string          // baked-in config files
	UID        int
	Home       string
	HomeWrites bool
	// Errors are the steps that failed (the rest is still valid).
	Errors []string
}

// rawProbe is probe.py's JSON.
type rawProbe struct {
	OS struct {
		Pretty  string `json:"PRETTY_NAME"`
		ID      string `json:"ID"`
		Like    string `json:"ID_LIKE"`
		Version string `json:"VERSION_ID"`
	} `json:"os"`
	Managers []string `json:"package_managers"`
	Family   string   `json:"package_family"`
	Packages []struct {
		Name      string `json:"name"`
		Version   string `json:"version"`
		Installed int64  `json:"installed"`
	} `json:"packages"`
	Python struct {
		Path    string `json:"path"`
		Version string `json:"version"`
	} `json:"python"`
	Pip []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"pip"`
	Ansible struct {
		Core   *string `json:"core"`
		Runner *string `json:"runner"`
	} `json:"ansible"`
	Collections []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Path    string `json:"path"`
	} `json:"collections"`
	Binaries   map[string]string `json:"binaries"`
	Env        map[string]string `json:"env"`
	AnsibleCfg []string          `json:"ansible_cfg"`
	Identity   struct {
		UID      int    `json:"uid"`
		Home     string `json:"home"`
		Writable bool   `json:"home_writable"`
	} `json:"identity"`
	Errors []string `json:"errors"`
}

// ParseProbe reads the probe script's output. The lists come back sorted by
// name; text that is not the expected JSON is an error.
func ParseProbe(out []byte) (*Probe, error) {
	var r rawProbe
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("unreadable probe output: %w", err)
	}
	p := &Probe{
		OSName: r.OS.Pretty, OSID: r.OS.ID, OSLike: r.OS.Like, OSVersion: r.OS.Version,
		Family: r.Family, Python: r.Python.Path, PyVer: r.Python.Version,
		Binaries: r.Binaries, Env: r.Env, AnsibleCfg: r.AnsibleCfg,
		UID: r.Identity.UID, Home: r.Identity.Home, HomeWrites: r.Identity.Writable,
		Errors: r.Errors,
	}
	if len(r.Managers) > 0 {
		p.PackageManager = r.Managers[0]
	}
	if r.Ansible.Core != nil {
		p.Core = *r.Ansible.Core
	}
	if r.Ansible.Runner != nil {
		p.Runner = *r.Ansible.Runner
	}
	for _, x := range r.Packages {
		p.Packages = append(p.Packages, Package{x.Name, x.Version, x.Installed})
	}
	for _, x := range r.Pip {
		p.Pip = append(p.Pip, Pip{x.Name, x.Version})
	}
	for _, x := range r.Collections {
		p.Collections = append(p.Collections, Collection{x.Name, x.Version, x.Path})
	}
	sort.Slice(p.Packages, func(i, j int) bool { return p.Packages[i].Name < p.Packages[j].Name })
	sort.Slice(p.Pip, func(i, j int) bool { return p.Pip[i].Name < p.Pip[j].Name })
	sort.Slice(p.Collections, func(i, j int) bool { return p.Collections[i].Name < p.Collections[j].Name })
	return p, nil
}
