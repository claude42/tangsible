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

package switchcmd

import (
	"strings"

	"code.aw.net/claude/tangsible/internal/complete"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/projectroot"
)

// optKind names what an option is, whichever way it is spelled.
func optKind(flag string) string {
	name, _, _ := strings.Cut(flag, "=")
	switch name {
	case "-l", "--limit":
		return "limit"
	case "-t", "--tags":
		return "tags"
	case "--skip-tags":
		return "skip"
	case "--start-at-play":
		return "play"
	case "--only-failed", "--only-unreachable", "--resume-where-failed":
		return "rerun"
	case "--dialog", "--no-dialog":
		return "dialog"
	}
	return "other"
}

// singleHost says whether a host pattern names exactly one host (or group):
// no list, no pattern syntax.
func singleHost(s string) bool {
	return s != "" && !strings.ContainsAny(s, ",:!&*?[]~ ")
}

// lastLimit is the value of the last -l/--limit among the options, or "".
func lastLimit(opts [][]string) string {
	v := ""
	for _, o := range opts {
		if optKind(o[0]) != "limit" {
			continue
		}
		if name, val, ok := strings.Cut(o[0], "="); ok && name == "--limit" {
			v = val
		} else if len(o) > 1 {
			v = o[1]
		}
	}
	return v
}

// playbookOf is the playbook argument of c, or "".
func playbookOf(c Command, pos []string) string {
	switch c.Verb {
	case config.VerbRun, config.VerbRerun, config.VerbDebug, config.VerbView, config.VerbHosts, config.VerbInventory:
		if len(pos) > 0 {
			return pos[0]
		}
	case config.VerbHost:
		if len(pos) > 1 {
			return pos[1]
		}
	case config.VerbRevisit:
		if len(pos) > 0 {
			low := strings.ToLower(pos[0])
			if strings.HasSuffix(low, ".yml") || strings.HasSuffix(low, ".yaml") {
				return pos[0]
			}
		}
	}
	return ""
}

// Suggest is what completes after the verb `to` when the screen was started
// with prev (design-docs/SwitchVerb.md, "What step 2 offers"): the arguments
// that carry over, as separate words; nil for none.
func Suggest(prev Command, to config.Verb) []string {
	if prev.Verb == config.VerbTest {
		return suggestFromTest(prev, to)
	}
	opts, pos := config.SplitOptions(prev.Args)
	var out []string
	flat := func(groups [][]string) {
		for _, g := range groups {
			out = append(out, g...)
		}
	}
	here := func() {
		if prev.Here && (projectroot.Moves(to) || to == config.VerbRole) {
			out = append(out, config.HereFlag)
		}
	}

	switch {
	case to == config.VerbRevisit:
		if pb := playbookOf(prev, pos); pb != "" {
			out = append(out, pb)
		} else if prev.Verb == config.VerbRole && len(pos) > 0 {
			out = append(out, pos[0])
		}
		for _, o := range opts {
			if k := optKind(o[0]); k == "limit" || k == "tags" {
				out = append(out, o...)
			}
		}
		here()

	case to == config.VerbTest:
		// Only a role carries over (the one typed, as for role), and the
		// scenario the step dialog was last used with.
		if prev.Verb == config.VerbRole && len(pos) > 0 && prev.TestRoot == "" {
			out = append(out, pos[0])
		}
		if prev.Scenario != "" {
			out = append(out, "-s", prev.Scenario)
		}
		here()

	case takesPlaybookOptions(to):
		switch {
		case to == config.VerbRole:
			if prev.Verb == config.VerbRole && len(pos) > 0 {
				out = append(out, pos[0])
			}
		default:
			if pb := playbookOf(prev, pos); pb != "" {
				out = append(out, pb)
			}
		}
		// The hosts a template or host screen was about become -l.
		switch {
		case prev.Verb == config.VerbTemplate && len(pos) > 1:
			out = append(out, "-l", pos[1])
		case prev.Verb == config.VerbHost && len(pos) > 0:
			out = append(out, "-l", pos[0])
		}
		var keep [][]string
		for _, o := range opts {
			switch optKind(o[0]) {
			case "dialog":
				continue
			case "play":
				if to != config.VerbRun && to != config.VerbRerun {
					continue
				}
			case "rerun":
				if to != config.VerbRerun {
					continue
				}
			}
			if (o[0] == "--ee" || o[0] == "--no-ee" || strings.HasPrefix(o[0], "--ee=")) && !takesPlaybookOptions(to) {
				continue
			}
			keep = append(keep, o)
		}
		flat(keep)
		here()

	default: // template, host, hosts, inventory
		switch to {
		case config.VerbTemplate:
			if prev.Verb == config.VerbTemplate {
				out = append(out, pos...)
			}
		case config.VerbHost:
			h := ""
			switch {
			case prev.Verb == config.VerbHost && len(pos) > 0:
				h = pos[0]
			case prev.Verb == config.VerbTemplate && len(pos) > 1 && singleHost(pos[1]):
				h = pos[1]
			case singleHost(lastLimit(opts)):
				h = lastLimit(opts)
			}
			if h != "" {
				out = append(out, h)
				if pb := playbookOf(prev, pos); pb != "" {
					out = append(out, pb)
				}
			}
		default: // hosts, inventory
			if pb := playbookOf(prev, pos); pb != "" {
				out = append(out, pb)
			}
		}
		out = append(out, complete.InventoryArgs(prev.Args)...)
		here()
	}
	return out
}
