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

package host

import (
	"fmt"
	"os"
	"strings"

	"code.aw.net/claude/tangsible/internal/ansiblever"
	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/jinjaeval"
	"code.aw.net/claude/tangsible/internal/switchcmd"
	"code.aw.net/claude/tangsible/internal/switchline"
	"code.aw.net/claude/tangsible/internal/uikit"
	"code.aw.net/claude/tangsible/internal/variables"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// summaryDoc composes the Summary tab's own three sections
// (design-docs/HostVerb.md's restructured page) from whichever pieces are
// known so far - Characteristics and Keys are set once, immediately after
// the (possibly live) facts fetch completes; Recent grows one line at a
// time as StreamRecentRuns finds matches. render() is called again after
// every change, cheap since every piece is already-formatted, short text.
type summaryDoc struct {
	prefix          string // "(from fact cache)" note, or empty
	characteristics string // formatCharacteristics' own field list, or a
	// pre-rendered Unreachable/Failed/skipped note in its place (see
	// hostFactsResult) - either way, always the Characteristics section's
	// own body.
	recent string
	keys   string // empty when there's nothing to show - no Keys section at all then
}

func (d summaryDoc) render() string {
	var b strings.Builder
	b.WriteString(d.prefix)
	b.WriteString(hostSectionHeading("Characteristics"))
	b.WriteString(d.characteristics)

	b.WriteString("\n")
	b.WriteString(hostSectionHeading("Recent"))
	b.WriteString(d.recent)

	if d.keys != "" {
		b.WriteString("\n")
		b.WriteString(hostSectionHeading("Keys"))
		b.WriteString(d.keys)
	}
	return b.String()
}

// HostDetailTabNames is the fixed tab order buildHostDetailPrimitive
// always builds a fresh TabbedPane in - shared with runHostsListTUI's own
// n/N host-navigation (tabIndexByName), which needs to know this order to
// restore the same tab after rebuilding a brand new TabbedPane for the
// newly-selected host, since TabbedPane itself has no "jump to tab by
// name" method, only relative Next()/Prev(). The Variables tab is left out
// on an ansible-core older than 2.19 (variablesTabEnabled).
func HostDetailTabNames() []string {
	names := []string{"Summary", "Facts"}
	if variablesTabEnabled() {
		names = append(names, "Variables")
	}
	names = append(names, "Packages", "Services", "Groups", "Plays")
	if hostVarsTabEnabled {
		names = append(names, "host_vars")
	}
	return names
}

// variablesTabEnabled reports whether the Variables tab is offered: it reads
// the file and line every value came from out of ansible's data tags, which
// exist from ansible-core 2.19 (design-docs/Variables.md). A variable only so
// that a test can show the views either way.
var variablesTabEnabled = ansiblever.HostOrigins

// hostVarsTabEnabled shows the host_vars tab (the host's own inventory
// variables and verbatim host_vars files). Hidden since the Variables tab
// covers the variables; the code stays so it can be brought back by flipping
// this - its fetch is skipped while it is false.
const hostVarsTabEnabled = false

// detailTabViews lists the tab bodies in HostDetailTabNames' order.
func detailTabViews(summary, facts, variables, groups, plays, packages, services, hostVars tview.Primitive) []tview.Primitive {
	views := []tview.Primitive{summary, facts}
	if variablesTabEnabled() {
		views = append(views, variables)
	}
	views = append(views, packages, services, groups, plays)
	if hostVarsTabEnabled {
		views = append(views, hostVars)
	}
	return views
}

// TabIndexByName finds name's own index in names, defaulting to 0 (the
// first tab) if it's ever not found - shouldn't happen in practice, since
// every caller passes back a name TabbedPane.ActiveName() itself
// produced, but a silent, harmless fallback is better than a panic over a
// cosmetic detail like which tab a host-switch happens to land on.
func TabIndexByName(names []string, name string) int {
	for i, n := range names {
		if n == name {
			return i
		}
	}
	return 0
}

// HostDetailCache holds each host's own five already-rendered tab texts,
// once each has finished fetching, for the remainder of one hosts/
// inventory session - so revisiting a host already seen this session
// (Left/Right/n/N hop, a click, or re-opening after Esc) renders
// instantly instead of re-running all five fetches - including a brand
// new `ansible-playbook` invocation for Summary - from scratch every
// single time. Reported live: "Gathering facts..." reappearing on every
// single revisit, even for a host already fully loaded moments earlier
// (design-docs/HostVerb.md).
//
// Keyed by hostname only, never invalidated within a session - matches
// the live run drill-down's own resolveCache/docsCache, which likewise
// survive a close/reopen within one generation; quitting and reopening
// the whole verb is the way to force a genuinely fresh read. Only ever
// read or written from BuildHostDetailPrimitive itself (always called on
// the main event loop - see its own callers) or from its fetch
// goroutines' app.QueueUpdateDraw callbacks (also the main loop) - no
// mutex needed, the same "one event-loop goroutine" invariant every
// other piece of shared TUI state in this app already follows
// (CLAUDE.md). A nil *HostDetailCache (RunHostDetailStandalone's own
// call, which only ever shows one host once) disables caching entirely -
// every read/write below is guarded accordingly.
//
// summaryFacts caches Summary's own resolved ansible_facts alongside its
// rendered text, not just the text itself - needed so a Summary cache
// hit can still feed the Facts tab (factsOutcomes below) on the rare
// occasion the Facts tab isn't also cached yet (errors are deliberately
// never cached - so it retries fresh even while Summary serves from
// cache).
type HostDetailCache struct {
	summary      map[string]string
	summaryFacts map[string]map[string]interface{}
	factsText    map[string]string
	variables    *variables.Cache
	groups       map[string]string
	plays        map[string]string
	packages     map[string]string
	services     map[string]string
	hostVars     map[string]string
}

// NewHostDetailCache returns an empty HostDetailCache, ready to pass into
// every BuildHostDetailPrimitive call for one hosts/inventory session.
func NewHostDetailCache() *HostDetailCache {
	return &HostDetailCache{
		summary:      map[string]string{},
		summaryFacts: map[string]map[string]interface{}{},
		factsText:    map[string]string{},
		variables:    variables.NewCache(),
		groups:       map[string]string{},
		plays:        map[string]string{},
		packages:     map[string]string{},
		services:     map[string]string{},
		hostVars:     map[string]string{},
	}
}

// BuildHostDetailPrimitive builds design-docs/HostVerb.md's five-tab host
// detail view - a thin header (hostname + playbook, mirroring the
// "template" Verb's own header pattern) and a five-tab body (TabbedPane,
// tabs.go) - shared unchanged between the standalone "host <name>" Verb
// (runHostDetailStandalone) and the "hosts" Verb's own list-then-detail
// flow (runHostsListTUI); the two differ only in what Esc does, which the
// caller wires itself via its own SetInputCapture, not this function.
// Returns the built Flex alongside the TabbedPane/header/footer so the
// caller's own input/mouse capture can drive tab-switching and swallow
// clicks on the header/footer bars, the same way template.go's
// runTemplateTUI does inline for its own, simpler two-tab view.
//
// Every tab's own data is fetched concurrently, each on its own
// goroutine, starting the instant this function returns - not deferred
// until a tab is first viewed - per design-docs/HostVerb.md's own
// "Findings from discussion". The view itself (and each tab's own
// placeholder text) appears immediately; each goroutine updates its own
// tab via app.QueueUpdateDraw once its own fetch completes - the same
// async-update mechanism resolved.go/ansibledoc.go already use for the
// drill-down view's own Resolved/Docs tabs, just kicked off eagerly for
// every tab at once instead of lazily per tab-open.
// pingKnown/pingOK carry the hosts list's own already-known connectivity
// dot for this host, if any (false/false for the standalone "host" Verb,
// which has no ping subsystem at all - RunHostDetailStandalone always
// passes that) - see the Summary tab's own progressive-fetch goroutine
// below for what this changes. cache (HostDetailCache's own doc comment)
// is checked per tab before any fetch starts - a hit renders that tab's
// already-known text immediately, synchronously, no placeholder flash and
// no goroutine at all; a miss fetches exactly as before and stores its
// own result once done. nil disables caching entirely (RunHostDetailStandalone's
// own call, which only ever shows one host once).
func BuildHostDetailPrimitive(app *tview.Application, stubPath, hostname, playbook string, rest []string, footerText string, pingKnown, pingOK bool, cache *HostDetailCache) (*uikit.TabPage, *variables.Pane) {
	playbookLabel := playbook
	if playbookLabel == "" {
		playbookLabel = "(none)"
	}

	summaryView := tview.NewTextView().SetDynamicColors(true)
	factsView := tview.NewTextView().SetDynamicColors(true)
	groupsView := tview.NewTextView().SetDynamicColors(true)
	playsView := tview.NewTextView().SetDynamicColors(true)
	packagesView := tview.NewTextView().SetDynamicColors(true)
	servicesView := tview.NewTextView().SetDynamicColors(true)
	hostVarsView := tview.NewTextView().SetDynamicColors(true)
	uikit.AnimatePlaceholders(app, map[*tview.TextView]string{
		summaryView:  "Gathering facts...",
		factsView:    "Gathering facts...",
		groupsView:   "Loading...",
		playsView:    "Loading...",
		packagesView: "Gathering packages...",
		servicesView: "Gathering services...",
		hostVarsView: "Loading...",
	})
	// Untagged text (the placeholders, most content) needs an explicit color -
	// tview's default is white, invisible on a light [colors] background.
	for _, v := range []*tview.TextView{summaryView, factsView, groupsView, playsView, packagesView, servicesView, hostVarsView} {
		v.SetTextColor(tcell.GetColor(uikit.StandardTextColor))
	}

	var varsCache *variables.Cache
	if cache != nil {
		varsCache = cache.variables
	}
	// No pane, and no crawl, where the tab is not offered; every user of the
	// returned pane already copes with nil.
	var varsPane *variables.Pane
	var varsView tview.Primitive
	if variablesTabEnabled() {
		varsPane = variables.New(app, hostname, playbook, rest, varsCache)
		varsView = varsPane.Primitive()
	}

	tabs := uikit.NewTabbedPane()
	tabs.SetTabs(
		HostDetailTabNames(),
		detailTabViews(summaryView, factsView, varsView, groupsView, playsView, packagesView, servicesView, hostVarsView),
	)

	// searchBar (design-docs/Search.md) replaces the plain footer TextView
	// in flex's own bottom slot - it owns its own hint/search-prompt/
	// match-status states internally, see its own doc comment (uikit).
	// focus falls back to tabs.Primitive() once a search prompt closes,
	// matching this view's own initial SetFocus (both callers below).
	page := uikit.NewTabPage(app, tabs, footerText)
	header, searchBar := page.Header, page.Search
	header.SetText(fmt.Sprintf(" Host: %s   Playbook: %s ", tview.Escape(hostname), tview.Escape(playbookLabel)))

	// fetch runs do in the background and renders its result, same as
	// before, unless cached already has this host's own text from an
	// earlier visit this session - then it's rendered directly, no
	// goroutine, no placeholder flash. cached is nil to disable caching
	// (standalone "host" Verb) - a nil map read is always a safe miss,
	// but a write still needs guarding (writing to a nil map panics).
	fetch := func(view *tview.TextView, cached map[string]string, do func() (string, error)) {
		if cached != nil {
			if text, ok := cached[hostname]; ok {
				view.SetText(text)
				view.ScrollToBeginning()
				return
			}
		}
		go func() {
			text, err := do()
			app.QueueUpdateDraw(func() {
				searchBar.ClearForView(view) // this tab's own content is
				// about to change out from under any search targeting it
				// specifically - design-docs/Search.md's "a search does
				// not survive content changing under it," scoped to just
				// this one tab so a fetch landing on a *different* tab
				// doesn't clear a search that's still perfectly valid.
				if err != nil {
					view.SetText("[" + uikit.AsyncErrorColor + "::b]Error[-::-]\n\n" + tview.Escape(err.Error()))
				} else {
					view.SetText(text)
					if cached != nil {
						cached[hostname] = text // errors are deliberately
						// never cached - a transient failure shouldn't stick
						// around for the rest of the session.
					}
				}
				view.ScrollToBeginning()
			})
		}()
	}

	// factsOutcomes is how Summary's own goroutine hands what it found (the
	// facts, or why there are none: unreachable, failed, skipped) to the Facts
	// tab's goroutine - buffered so the send never blocks.
	factsOutcomes := make(chan factsOutcome, 1)

	// Summary gets its own bespoke goroutine rather than the generic fetch
	// helper above: design-docs/HostVerb.md's own "New ideas" findings -
	// Characteristics/Keys (fast: one cache-check-or-live-gather call) show
	// immediately, then Recent streams in on top of that separately
	// (StreamRecentRuns), since its own state.toml/run-log scan can take
	// several seconds on a project with a long history and has nothing to
	// do with facts at all - blocking the whole tab on it made it feel
	// hung for no reason. skipLiveGather (a host the list's own ping dot
	// already found unreachable) avoids a second, doomed connection
	// attempt just to build this tab - see FetchHostFacts' own doc comment.
	go func() {
		if cache != nil {
			if text, ok := cache.summary[hostname]; ok {
				factsOutcomes <- factsOutcome{facts: cache.summaryFacts[hostname]}
				app.QueueUpdateDraw(func() {
					summaryView.SetText(text)
					summaryView.ScrollToBeginning()
				})
				return
			}
		}
		res, err := FetchHostFacts(stubPath, hostname, rest, pingKnown && !pingOK)
		if err != nil {
			factsOutcomes <- factsOutcome{err: err}
			app.QueueUpdateDraw(func() {
				searchBar.ClearForView(summaryView)
				summaryView.SetText("[" + uikit.AsyncErrorColor + "::b]Error[-::-]\n\n" + tview.Escape(err.Error()))
				summaryView.ScrollToBeginning()
			})
			return
		}
		factsOutcomes <- factsOutcome{facts: res.facts, prefix: res.prefix, note: res.characteristics}
		doc := summaryDoc{prefix: res.prefix, characteristics: res.characteristics, recent: "scanning recent runs..."}
		if keyLines := HostKeyLines(res.facts); len(keyLines) > 0 {
			doc.keys = formatHostKeyLines(keyLines)
		}
		app.QueueUpdateDraw(func() {
			searchBar.ClearForView(summaryView)
			summaryView.SetText(doc.render())
			summaryView.ScrollToBeginning()
		})

		var lines []recentRunLine
		StreamRecentRuns(hostname, func(l recentRunLine) {
			lines = append(lines, l)
			app.QueueUpdateDraw(func() {
				doc.recent = formatRecentRunLines(lines)
				summaryView.SetText(doc.render()) // SetText alone doesn't
				// reset scroll position (tui_drilldown.go's own gotcha,
				// confirmed here too) - deliberately not calling
				// ScrollToBeginning() again on every one of these: doing
				// so would yank the view back to the top every time a new
				// Recent line lands, fighting anyone who scrolled down
				// while it was still streaming in.
			})
		})
		if len(lines) == 0 {
			app.QueueUpdateDraw(func() {
				doc.recent = "no recorded runs found that touched this host\n"
				summaryView.SetText(doc.render())
			})
		}
		// Enqueued after every closure above that might still touch doc
		// (the per-line ones, or the len(lines)==0 fallback) - QueueUpdateDraw
		// runs its closures in order on the one event-loop goroutine, so by
		// the time this one runs, doc.recent already holds its true final
		// value, never a "scanning recent runs..." or partial-streaming one.
		if cache != nil {
			app.QueueUpdateDraw(func() {
				cache.summary[hostname] = doc.render()
				cache.summaryFacts[hostname] = res.facts
			})
		}
	}()

	// Facts renders the moment Summary's gather (or cache read) delivers the
	// facts - not after Summary's own, slower Recent section has streamed in.
	go func() {
		if cache != nil {
			if text, ok := cache.factsText[hostname]; ok {
				app.QueueUpdateDraw(func() {
					factsView.SetText(text)
					factsView.ScrollToBeginning()
				})
				return
			}
		}
		out := <-factsOutcomes
		app.QueueUpdateDraw(func() {
			searchBar.ClearForView(factsView)
			if out.err != nil { // errors are never cached, as in fetch
				factsView.SetText("[" + uikit.AsyncErrorColor + "::b]Error[-::-]\n\n" + tview.Escape(out.err.Error()))
			} else {
				text := RenderHostFacts(out.prefix, out.note, out.facts)
				factsView.SetText(text)
				if cache != nil {
					cache.factsText[hostname] = text
				}
			}
			factsView.ScrollToBeginning()
		})
	}()

	var groupsCache, playsCache, hostVarsCache map[string]string
	if cache != nil {
		groupsCache, playsCache, hostVarsCache = cache.groups, cache.plays, cache.hostVars
	}
	fetch(groupsView, groupsCache, func() (string, error) { return FetchHostGroups(hostname, rest) })
	// Plays gets its own goroutine too: the list renders as soon as the
	// --list-tasks probe is back, then each play's "last ran" line
	// (LastPlayRuns - replays saved run logs, which can take seconds) fills
	// in on top of it.
	go func() {
		if playsCache != nil {
			if text, ok := playsCache[hostname]; ok {
				app.QueueUpdateDraw(func() {
					playsView.SetText(text)
					playsView.ScrollToBeginning()
				})
				return
			}
		}
		entries, note, err := FetchHostPlayEntries(playbook, rest, hostname)
		if err != nil || note != "" {
			app.QueueUpdateDraw(func() {
				searchBar.ClearForView(playsView)
				if err != nil { // errors are never cached, as in fetch
					playsView.SetText("[" + uikit.AsyncErrorColor + "::b]Error[-::-]\n\n" + tview.Escape(err.Error()))
				} else {
					playsView.SetText(tview.Escape(note))
					if playsCache != nil {
						playsCache[hostname] = tview.Escape(note)
					}
				}
				playsView.ScrollToBeginning()
			})
			return
		}
		app.QueueUpdateDraw(func() {
			searchBar.ClearForView(playsView)
			playsView.SetText(RenderHostPlays(entries, nil))
			playsView.ScrollToBeginning()
		})
		wanted := map[string]bool{}
		for _, e := range entries {
			wanted[e.Play] = true
		}
		last := LastPlayRuns(config.ReadState(config.TangsibleStatePath), playbook, hostname, wanted, replaySavedRun)
		text := RenderHostPlays(entries, last)
		app.QueueUpdateDraw(func() {
			playsView.SetText(text) // no ScrollToBeginning: see Summary's Recent
			if playsCache != nil {
				playsCache[hostname] = text
			}
		})
	}()
	// Packages and Services each get their own run, started now like every
	// other tab, so a slow package list never holds anything else back.
	var packagesCache, servicesCache map[string]string
	if cache != nil {
		packagesCache, servicesCache = cache.packages, cache.services
	}
	fetch(packagesView, packagesCache, func() (string, error) {
		return FetchHostExtraFacts(packagesKind, hostname, rest, pingKnown && !pingOK)
	})
	fetch(servicesView, servicesCache, func() (string, error) {
		return FetchHostExtraFacts(servicesKind, hostname, rest, pingKnown && !pingOK)
	})
	if hostVarsTabEnabled {
		fetch(hostVarsView, hostVarsCache, func() (string, error) { return FetchHostVars(hostname, playbook, rest) })
	}

	page.Pre = func(event *tcell.EventKey) bool { return variablesKey(tabs, varsPane, searchBar, event) }
	return page, varsPane
}

// variablesKey offers event to the Variables tab (variables.Pane.HandleKey)
// while it is the active one, and shows what it has to say in the bar; it
// reports whether the tab took the key. The three views call it in their key
// switch after an active search was cleared and before their own Esc/arrows.
func variablesKey(tabs *uikit.TabbedPane, pane *variables.Pane, bar *uikit.TabSearchBar, event *tcell.EventKey) bool {
	if pane == nil || tabs == nil || tabs.ActiveName() != "Variables" {
		return false
	}
	handled, msg := pane.HandleKey(event, bar.HasActive())
	if msg != "" {
		bar.ShowMessage(" " + msg + " ")
	}
	return handled
}

// RunHostDetailStandalone builds and runs "tangsible host <hostname>"'s
// own standalone program (design-docs/HostVerb.md) - a single
// tview.Application showing exactly one host's detail view for the
// process's entire lifetime, no list to go back to. Esc is deliberately
// inert here, same reasoning and precedent as the "template" Verb's own
// view (template.go/runTemplateTUI): only q/Ctrl-C quit, so idly browsing
// tabs can never close the whole thing by reflex.
func RunHostDetailStandalone(hostname, playbook string, rest []string, stubPath string) {
	app := tview.NewApplication()
	app.EnableMouse(true)

	page, _ := BuildHostDetailPrimitive(app, stubPath, hostname, playbook, rest, hostDetailBar, false, false, nil)
	tabs, header, searchBar := page.Tabs, page.Header, page.Search
	if note := noteSuffix(); note != "" {
		header.SetText(strings.TrimRight(header.GetText(false), " ") + "  " + note + " ")
	}
	pages := tview.NewPages().AddPage("main", page.Root, true, true)
	help := uikit.NewHelpOverlay(app, pages)
	evalFn, prefetch := jinjaeval.ForScreen(func() string { return hostname }, rest, jinjaeval.ProjectDir(playbook), nil)
	sl := switchline.New(switchline.Config{
		Prev:     func() switchcmd.Command { return switchcmd.Started },
		Allowed:  func() bool { return !searchBar.IsComposing() },
		Stop:     app.Stop,
		Eval:     evalFn,
		Queue:    func(f func()) { app.QueueUpdateDraw(f) },
		Prefetch: prefetch,
	})
	app.SetAfterDrawFunc(sl.Draw)

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyCtrlC {
			searchBar.CloseComposing()
			app.Stop()
			return nil
		}
		// design-docs/Search.md, same reasoning as tui.go's identically-
		// shaped branch: bypasses normal focus-driven dispatch, confirmed
		// live to not reliably reach a primitive nested this deep.
		if help.HandleKey(event) {
			return nil
		}
		if sl.HandleKey(event) { // ":" - switch to another verb
			return nil
		}
		if page.HandleComposing(event) {
			return nil
		}
		if translated, ok := uikit.TranslateNavAlias(event); ok { // j/k, Space/b, Ctrl-F/B, Ctrl-A/E, </>, G
			return translated
		}
		if uikit.IsHelpKey(event) {
			help.Open(hostDetailHelp, hostDetailHidden(false))
			return nil
		}
		if page.HandleKey(event) { // Esc with a search, the Variables tab's keys, Tab, /, n/N, y
			return nil
		}
		if event.Rune() == 'q' {
			app.Stop()
			return nil
		}
		return event
	})

	app.SetMouseCapture(func(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
		if event == nil {
			return nil, action
		}
		if ev, act, handled := help.HandleMouse(event, action); handled {
			return ev, act
		}
		if sl.HandleMouse(event, action) {
			return nil, action
		}
		if x, y := event.Position(); uikit.InRect(x, y, header) || uikit.InRect(x, y, searchBar.Primitive()) {
			return nil, action
		}
		if action == tview.MouseLeftClick {
			if x, y := event.Position(); tabs.HandleClick(x, y) {
				return nil, action
			}
		}
		return event, action
	})

	app.SetRoot(pages, true).SetFocus(tabs.Primitive())
	if err := app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", err)
	}
}
