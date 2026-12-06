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
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"code.aw.net/claude/tangsible/internal/eebuild"
	"code.aw.net/claude/tangsible/internal/eeverify"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// TabNames are the tabs, in order; the Playbook tab follows when there is
// one (TabNamesFor).
var TabNames = []string{"General", "Ansible", "Python", "System packages"}

// TabNamesFor is TabNames plus "Playbook <file>" when res has a playbook.
func TabNamesFor(res *Result) []string {
	names := append([]string(nil), TabNames...)
	if res.PlaybookTab() {
		names = append(names, "Playbook "+filepath.Base(res.Playbook))
	}
	return names
}

func tag(color, text string) string { return "[" + color + "]" + text + "[-]" }

func heading(text string) string {
	return "[" + uikit.HeadingColor + "::b]" + tview.Escape(text) + "[-::-]\n"
}

func field(label, value string) string {
	if value == "" {
		value = tag(uikit.AnnotationColor, "not set")
	} else {
		value = tview.Escape(value)
	}
	return fmt.Sprintf("  [%s]%-18s[-] %s\n", uikit.KeyHighlightColor, label, value)
}

func note(text string) string { return tag(uikit.AnnotationColor, tview.Escape(text)) + "\n" }

func errorText(text string) string {
	return "[" + uikit.AsyncErrorColor + "::b]Error[-::-]\n\n" + tview.Escape(text) + "\n"
}

// HumanSize is a byte count in MB/GB.
func HumanSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	default:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
}

// Age says how long ago t was ("14 months ago"), "" for a zero time.
func Age(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < 24*time.Hour:
		return "today"
	case d < 48*time.Hour:
		return "yesterday"
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	case d < 2*365*24*time.Hour:
		return fmt.Sprintf("%d months ago", int(d.Hours()/24/30))
	}
	return fmt.Sprintf("%d years ago", int(d.Hours()/24/365))
}

// displayName is the image's own name for itself: its title label, else its
// first tag, else a short ID.
func displayName(i *ImageInfo, asked string) string {
	switch {
	case i == nil:
		return asked
	case i.Meta(LabelTitle) != "":
		return i.Meta(LabelTitle)
	case len(i.Tags) > 0:
		return i.Tags[0]
	}
	return asked
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// inspectingText is the placeholder of every part still waiting for the
// container probe (after its spinner glyph).
const inspectingText = "Inspecting the image..."

// RenderGeneral is the General tab.
func RenderGeneral(r *Result, now time.Time) string {
	var b strings.Builder
	i := r.Info
	b.WriteString(heading("Image"))
	b.WriteString(field("Name", displayName(i, r.Image)))
	b.WriteString(field("Reference", r.Image))
	if i != nil {
		b.WriteString(field("Version", i.Meta(LabelVersion)))
		b.WriteString(field("Documentation", i.Meta(LabelDocs)))
		b.WriteString(field("URL", firstNonEmpty(i.Meta(LabelURL), i.Meta(LabelSource))))
		b.WriteString(field("Size", HumanSize(i.Size)))
		created := ""
		if !i.Created.IsZero() {
			created = i.Created.Format("2006-01-02") + " (" + Age(i.Created, now) + ")"
		}
		b.WriteString(field("Created", created))
		b.WriteString(field("Tags", strings.Join(i.Tags, ", ")))
		b.WriteString(field("Digest", shortID(i.ID)))
		b.WriteString(field("Architecture", i.OS+"/"+i.Architecture))
		b.WriteString(field("Entrypoint", strings.Join(i.Entrypoint, " ")))
		b.WriteString(field("Command", strings.Join(i.Cmd, " ")))
		b.WriteString(field("Working directory", i.WorkingDir))
		b.WriteString(field("User", i.User))
	}
	if p := r.Probe; p != nil {
		b.WriteString(field("Operating system", p.OSName))
		pm := p.PackageManager
		if pm == "" {
			pm = "unknown"
		}
		b.WriteString(field("Package manager", pm))
	}

	b.WriteString("\n" + heading("Base image"))
	switch {
	case r.Base != nil:
		b.WriteString(field("Name", displayName(r.Base.Info, r.Base.Name)))
		b.WriteString(field("Reference", r.Base.Name))
		if r.Base.Info != nil {
			b.WriteString(field("Version", r.Base.Info.Meta(LabelVersion)))
			b.WriteString(field("URL", firstNonEmpty(r.Base.Info.Meta(LabelURL), r.Base.Info.Meta(LabelSource))))
		}
		if r.Base.Approx != "" {
			if r.Base.Moved() {
				b.WriteString(note("Tag of the base image has moved since the build."))
			} else {
				b.WriteString(note("The base image's layers are not the first ones of this image."))
			}
		}
	case r.BaseNote == "":
		// Not looked for yet: the same placeholder as the other tabs.
		b.WriteString(fmt.Sprintf("%c %s\n", r.Busy, inspectingText))
	default:
		b.WriteString(note(r.BaseNote))
	}

	if r.Probe != nil {
		b.WriteString("\n" + heading("Fit for tangsible's own runs"))
		b.WriteString(checkLine(r.Probe.Python != "", "python3", r.Probe.Python+" ("+r.Probe.PyVer+")"))
		b.WriteString(checkLine(r.Probe.Core != "", "ansible-core", r.Probe.Core))
		b.WriteString(checkLine(r.Probe.Binaries["mkfifo"] != "", "mkfifo", r.Probe.Binaries["mkfifo"]))
		b.WriteString(checkLine(r.Probe.HomeWrites, "writable home", r.Probe.Home))
		b.WriteString("\n" + heading("Common binaries"))
		names := make([]string, 0, len(r.Probe.Binaries))
		for n := range r.Probe.Binaries {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			b.WriteString(checkLine(r.Probe.Binaries[n] != "", n, r.Probe.Binaries[n]))
		}
		b.WriteString("\n" + heading("Configuration baked into the image"))
		b.WriteString(field("ansible.cfg", strings.Join(r.Probe.AnsibleCfg, ", ")))
		keys := make([]string, 0, len(r.Probe.Env))
		for k := range r.Probe.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(field(k, r.Probe.Env[k]))
		}
		if len(keys) == 0 {
			b.WriteString(note("  no ANSIBLE_* variables in the image's environment"))
		}
	}
	if r.ProbeErr != "" {
		b.WriteString("\n" + heading("Contents"))
		b.WriteString(note(r.ProbeErr))
	}
	if r.Probe != nil && len(r.Probe.Errors) > 0 {
		b.WriteString("\n" + heading("Things the probe could not read"))
		for _, e := range r.Probe.Errors {
			b.WriteString("  " + tview.Escape(e) + "\n")
		}
	}
	return b.String()
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// resultLine is checkLine that keeps its detail when the check failed.
func resultLine(ok bool, what, detail string) string {
	mark := tag(uikit.OutcomeOKColor, "✔")
	if !ok {
		mark = tag(uikit.WarningColor, "✘")
	}
	return fmt.Sprintf("  %s %-18s %s\n", mark, what, tview.Escape(detail))
}

func checkLine(ok bool, what, detail string) string {
	mark := tag(uikit.OutcomeOKColor, "✔")
	if !ok {
		mark, detail = tag(uikit.WarningColor, "✘"), "missing"
	}
	return fmt.Sprintf("  %s %-18s %s\n", mark, what, tview.Escape(detail))
}

// unavailable is what a tab says when the probe didn't run.
func unavailable(r *Result) string {
	if r.ProbeErr != "" {
		return errorText(r.ProbeErr)
	}
	return ""
}

// legend explains the markers of a compared list.
func legend(r *Result) string {
	if !r.Compared {
		return ""
	}
	if r.Base.Approx != "" {
		text := "(Unable to determine exact base images, package versions are not compared)"
		if r.Base.Moved() {
			text = "(base has moved, package versions are not compared)"
		}
		return fmt.Sprintf("%s not in %s\n", tag(uikit.OutcomeChangedColor, "+"), tview.Escape(r.Base.Name)) + note(text) + "\n"
	}
	return fmt.Sprintf("%s not in %s   %s other version than in the base\n\n",
		tag(uikit.OutcomeChangedColor, "+"), tview.Escape(r.Base.Name), tag(uikit.WarningColor, "~"))
}

func rowLines(rows []Row, withTime bool) string {
	width := 0
	for _, x := range rows {
		width = max(width, len(x.Name))
	}
	vwidth := 0
	for _, x := range rows {
		vwidth = max(vwidth, len(x.Version))
	}
	var b strings.Builder
	for _, x := range rows {
		mark, name := " ", tview.Escape(x.Name)
		pad := strings.Repeat(" ", width-len(x.Name))
		switch x.Status {
		case Added:
			mark, name = tag(uikit.OutcomeChangedColor, "+"), tag(uikit.OutcomeChangedColor, name)
		case Changed:
			mark = tag(uikit.WarningColor, "~")
		}
		version := tview.Escape(x.Version)
		if withTime {
			version += strings.Repeat(" ", vwidth-len(x.Version)) // the dates line up
		}
		line := fmt.Sprintf("%s %s%s  %s", mark, name, pad, version)
		if x.Status == Changed {
			line += "  " + note(" (base: " + x.BaseVersion + ")")[:0] + tag(uikit.AnnotationColor, "(base: "+tview.Escape(x.BaseVersion)+")")
		}
		if withTime && x.Installed > 0 {
			line += "  " + tag(uikit.AnnotationColor, time.Unix(x.Installed, 0).UTC().Format("2006-01-02"))
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func removedLines(rs []Removed) string {
	if len(rs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + heading("In the base image, not in this one"))
	for _, x := range rs {
		b.WriteString("  " + tview.Escape(x.Name) + "  " + tview.Escape(x.Version) + "\n")
	}
	return b.String()
}

// RenderAnsible is the Ansible tab.
func RenderAnsible(r *Result) string {
	if r.Probe == nil {
		return unavailable(r)
	}
	p := r.Probe
	var b strings.Builder
	b.WriteString(heading("Ansible"))
	b.WriteString(field("ansible-core", p.Core))
	b.WriteString(field("ansible-runner", p.Runner))
	b.WriteString("\n" + heading(fmt.Sprintf("Collections (%d)", len(p.Collections))))
	b.WriteString(legend(r))
	rows := p.CollectionRows()
	if r.Compared {
		rows = r.Colls.Rows
	}
	b.WriteString(rowLines(rows, false))
	if r.Compared {
		b.WriteString(removedLines(r.Colls.Removed))
	}
	return b.String()
}

// RenderPython is the Python tab.
func RenderPython(r *Result) string {
	if r.Probe == nil {
		return unavailable(r)
	}
	p := r.Probe
	var b strings.Builder
	b.WriteString(heading("Python"))
	b.WriteString(field("Version", p.PyVer))
	b.WriteString(field("Interpreter", p.Python))
	b.WriteString("\n" + heading(fmt.Sprintf("Packages (%d)", len(p.Pip))))
	b.WriteString(legend(r))
	rows := p.PipRows()
	if r.Compared {
		rows = r.Python.Rows
	}
	b.WriteString(rowLines(rows, false))
	if r.Compared {
		b.WriteString(removedLines(r.Python.Removed))
	}
	return b.String()
}

// RenderSystem is the System packages tab.
func RenderSystem(r *Result) string {
	if r.Probe == nil {
		return unavailable(r)
	}
	p := r.Probe
	var b strings.Builder
	b.WriteString(heading(fmt.Sprintf("System packages (%d)", len(p.Packages))))
	if len(p.Packages) == 0 {
		b.WriteString(note("The image has no package database tangsible can read (rpm, dpkg or apk)."))
		return b.String()
	}
	rows := p.SystemRows()
	if r.Compared {
		b.WriteString(legend(r))
		b.WriteString(rowLines(r.System.Rows, false)) // the date only explains the guess below
		b.WriteString(removedLines(r.System.Removed))
		return b.String()
	}
	b.WriteString(note("No base image was found, showing latest installed packages first.\n"))
	rows = ByInstallTime(rows)
	b.WriteString(rowLines(rows, true))
	return b.String()
}

// RenderPlaybook is the Playbook tab: ee verify's checks, run in the image.
func RenderPlaybook(r *Result) string {
	if r.CheckErr != "" {
		return errorText(r.CheckErr)
	}
	c := r.Check
	if c == nil {
		return ""
	}
	var b strings.Builder
	problems := 0
	var body strings.Builder

	switch {
	case !c.SyntaxRan:
		body.WriteString(resultLine(true, "Syntax check", "not run"))
	case c.SyntaxOK:
		body.WriteString(resultLine(true, "Syntax check", "ok"))
	default:
		problems++
		body.WriteString(resultLine(false, "Syntax check", "failed"))
		out := strings.Split(strings.TrimRight(c.SyntaxOutput, "\n"), "\n")
		for _, l := range eebuild.LastLines(out, 15) {
			body.WriteString("      " + tview.Escape(l) + "\n")
		}
	}
	if !c.Checked {
		problems++
		msg := "could not run"
		if c.CheckErr != "" {
			msg += ": " + c.CheckErr
		}
		for _, l := range []string{"Modules", "Lookups", "Binaries"} {
			body.WriteString(resultLine(false, l, msg))
		}
	} else {
		problems += checkResult(&body, "Modules", c.Modules, "not found", "the image lacks the collection that provides it: add it to the definition and rebuild")
		problems += checkResult(&body, "Lookups", c.Lookups, "not found", "the image lacks the collection that provides it: add it to the definition and rebuild")
		problems += checkResult(&body, "Binaries", c.Binaries, "missing", "add it under dependencies.system in the definition and rebuild")
	}

	b.WriteString(heading("Playbook " + r.Playbook))
	switch problems {
	case 0:
		b.WriteString("  " + tag(uikit.OutcomeOKColor, "The image suits this playbook as far as these checks can tell.") + "\n")
	default:
		b.WriteString(fmt.Sprintf("  %s\n", tag(uikit.WarningColor, fmt.Sprintf("%d check(s) failed.", problems))))
	}
	if c.ImageCore != "" {
		text := c.ImageCore + " in the image"
		if c.HostCore != "" {
			text += " (host: " + c.HostCore + ")"
		}
		b.WriteString(field("ansible-core", text))
	}
	b.WriteString("\n" + body.String())
	b.WriteString("\n" + note("These are the checks of ee verify, run in the existing image. They cannot find what only fails when a task runs."))
	return b.String()
}

// checkResult writes one kind of check and returns 1 when something is
// missing (0 otherwise).
func checkResult(b *strings.Builder, label string, c eeverify.Check, missingWord, hint string) int {
	if c.Total == 0 {
		b.WriteString(resultLine(true, label, "none used by the playbook"))
		return 0
	}
	b.WriteString(resultLine(len(c.Missing) == 0, label, fmt.Sprintf("%d of %d found in the image", c.Total-len(c.Missing), c.Total)))
	for _, m := range c.Missing {
		text := m.Name
		if len(m.Locs) > 0 {
			text += " (" + locsText(m.Locs) + ")"
		}
		b.WriteString(fmt.Sprintf("      %s: %s\n        %s\n", missingWord, tview.Escape(text), tag(uikit.AnnotationColor, tview.Escape("-> "+hint))))
	}
	if len(c.Missing) > 0 {
		return 1
	}
	return 0
}

func locsText(locs []string) string {
	shown := locs
	if len(shown) > 2 {
		shown = shown[:2]
	}
	out := strings.Join(shown, ", ")
	if extra := len(locs) - len(shown); extra > 0 {
		out += fmt.Sprintf(", +%d more", extra)
	}
	return out
}
