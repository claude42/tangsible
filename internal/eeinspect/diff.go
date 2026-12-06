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
	"sort"
	"strings"
)

// Status says how an entry differs from the base image.
type Status int

const (
	// Same: the base has the same version. Unknown (the zero value in a list
	// without a base): nothing to compare with.
	Unknown Status = iota
	Same
	Added
	Changed
)

// Row is one entry of a compared list.
type Row struct {
	Name, Version string
	Status        Status
	// BaseVersion is the version in the base, for a Changed row.
	BaseVersion string
	// Installed is a system package's install time (0 unknown).
	Installed int64
}

// Removed is an entry the base has and the image lacks.
type Removed struct{ Name, Version string }

// Comparison is a list set against the base's: Rows are the image's entries,
// those Added or Changed first.
type Comparison struct {
	Rows    []Row
	Removed []Removed
}

// norm is the name pip and the package managers compare by.
func norm(name string) string { return strings.ToLower(strings.ReplaceAll(name, "_", "-")) }

func compare(rows []Row, base map[string]Row, versions bool) Comparison {
	c := Comparison{}
	seen := map[string]bool{}
	for _, r := range rows {
		b, ok := base[norm(r.Name)]
		seen[norm(r.Name)] = true
		switch {
		case !ok:
			r.Status = Added
		case !versions:
			// A base that is only a stand-in: its versions say nothing about
			// this image, so a name both have is just shown as it is.
			r.Status = Same
		case b.Version != r.Version:
			r.Status, r.BaseVersion = Changed, b.Version
		default:
			r.Status = Same
		}
		c.Rows = append(c.Rows, r)
	}
	for k, b := range base {
		if !seen[k] && versions {
			c.Removed = append(c.Removed, Removed{b.Name, b.Version})
		}
	}
	sort.SliceStable(c.Rows, func(i, j int) bool {
		a, b := c.Rows[i], c.Rows[j]
		if (a.Status == Same) != (b.Status == Same) {
			return a.Status != Same
		}
		return false // each group keeps the list's own order
	})
	sort.Slice(c.Removed, func(i, j int) bool { return c.Removed[i].Name < c.Removed[j].Name })
	return c
}

func index(rows []Row) map[string]Row {
	m := make(map[string]Row, len(rows))
	for _, r := range rows {
		m[norm(r.Name)] = r
	}
	return m
}

// SystemRows are the image's system packages as rows (without a base: no
// status).
func (p *Probe) SystemRows() []Row {
	rows := make([]Row, len(p.Packages))
	for i, x := range p.Packages {
		rows[i] = Row{Name: x.Name, Version: x.Version, Installed: x.Installed}
	}
	return rows
}

// PipRows and CollectionRows are the same for Python packages and collections.
func (p *Probe) PipRows() []Row {
	rows := make([]Row, len(p.Pip))
	for i, x := range p.Pip {
		rows[i] = Row{Name: x.Name, Version: x.Version}
	}
	return rows
}

func (p *Probe) CollectionRows() []Row {
	rows := make([]Row, len(p.Collections))
	for i, x := range p.Collections {
		rows[i] = Row{Name: x.Name, Version: x.Version}
	}
	return rows
}

// Compare sets each of img's lists against base's: what was added on top,
// what changed version, what is gone. A system package compares by name only
// (an architecture suffix or epoch is not part of it). With exact false (base
// is only an approximation of the real one) only what was added on top is
// marked: no changed versions, nothing gone.
func Compare(img, base *Probe, exact bool) (system, python, collections Comparison) {
	return compare(img.SystemRows(), index(base.SystemRows()), exact),
		compare(img.PipRows(), index(base.PipRows()), exact),
		compare(img.CollectionRows(), index(base.CollectionRows()), exact)
}

// ByInstallTime orders system packages latest first (packages with no
// install time keep their order, after those that have one): without a base,
// what was installed last is the best guess for "added on top".
func ByInstallTime(rows []Row) []Row {
	out := append([]Row(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Installed > out[j].Installed })
	return out
}
