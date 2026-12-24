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

package session

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/playbook"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// rerunFieldSync owns the re-run dialog's four input fields, three
// checkboxes, and the sync logic between them (design-docs/Rerun.md's
// "Extend rerun dialog") - increment 4 of the NewLiveTUI refactor (see the
// plan this session worked from). Deliberately does NOT own openRerunDialog/
// submitRerun: those stay as liveSession-level closures (the "bridge" into
// the rest of NewLiveTUI's shared state - resetting s.expanded/s.currentID/
// s.resolveCache etc, calling requestRerun, closing dialogs), and
// deliberately does NOT own the *tview.Form container itself
// (liveSession.rerunForm) - that widget is also reached directly by the
// dialog-layout code, SetInputCapture, and SetMouseCapture (none of which
// this increment touches), so it stays a plain liveSession field and is
// passed into this type by reference, the same "shared reference it doesn't
// own outright" shape livesession_tabsearch.go's tabSearchPanel already
// established for tabs/bottomBar.
type rerunFieldSync struct {
	form *tview.Form // shared - liveSession.rerunForm; rebuild() populates it via Clear/AddFormItem

	state                *playbook.PlaybookState
	knownTags            []string
	knownPlayNames       []string
	knownGroups          *atomic.Pointer[[]string] // nil, or not yet stored: no group suggestions (see main.go)
	initialRerunDefaults runner.InitialRerunDefaults

	playField     *tview.InputField
	tagsField     *tview.InputField
	skipTagsField *tview.InputField
	hostsField    *tview.InputField
	// eeField (design-docs/ExecutionEnvironments.md) is the image to run in,
	// empty for the host; showEE is false where an execution environment
	// can't apply (debug), which leaves the field out of the form.
	eeField *tview.InputField
	showEE  bool
	// debug is the restart dialog of `debug` (DebugMode.md, "Restart"): only
	// the tags, skip-tags and hosts fields - no play to start with, and no
	// last run whose failures the checkboxes could use.
	debug bool
	// role is a `role` session's dialog: a role is run through a stub with
	// one play, so "Start with play" and "Resume where failed" (which only
	// writes into it) are left out of the form.
	role                    bool
	resumeCheckbox          *tview.Checkbox
	onlyFailedCheckbox      *tview.Checkbox
	onlyUnreachableCheckbox *tview.Checkbox

	// currentFailedHosts/currentUnreachableHosts/currentResumePlay are
	// recomputed fresh every time the dialog opens (rebuild, below) from
	// whichever PlaybookState is relevant - the just-finished generation's
	// own live state for every case except the "rerun" verb's very first
	// dialog open, where nothing has run yet in this process and
	// initialRerunDefaults (computed from a replayed run log,
	// runner.ReplayRunLog) is used once instead. The checkboxes' own
	// changed-handlers below always read these three fields' current
	// values, never values captured at construction time.
	currentFailedHosts      []string
	currentUnreachableHosts []string
	currentResumePlay       string

	// syncingPlayField/syncingHostsField mark "this SetText call is a
	// checkbox's own doing, not a keystroke" so playField's/hostsField's
	// own changed-handlers below can tell the difference and skip reacting
	// to their own checkbox-driven writes - without this, checking a box
	// would immediately observe its own write as if the user had just
	// typed it and instantly undo the very check that caused it.
	// suppressPlayClear/suppressHostsClear mark the opposite direction:
	// "this checkbox is being unchecked *because* the user just edited its
	// linked field, not because they clicked the checkbox itself" - per
	// Rerun.md, unchecking a checkbox this way must leave the field's new
	// text alone (the user's own edit), while unchecking it by clicking it
	// directly must clear the field. Both paths fire the exact same
	// SetChangedFunc callback, so this is what tells them apart.
	syncingPlayField   bool
	syncingHostsField  bool
	suppressPlayClear  bool
	suppressHostsClear bool

	// acDismissed tracks whether the user has already Escaped the
	// currently-showing autocomplete drop-down once - needed alongside the
	// plain has-matches check in autocompleteOpenNow, not instead of it.
	// Confirmed live: Escape doesn't change the field's own text, so a
	// naive "does the current text have matches" check still says yes
	// immediately afterward (e.g. text "database" still substring-matches
	// itself), which would swallow every subsequent Escape as "dismiss the
	// drop-down" forever and never actually close the dialog. Reset to
	// false by resetDismissed, wired to all four fields' own
	// SetChangedFunc, so any real text change (typing, or a pick) starts a
	// fresh interaction - only set true from SetInputCapture's own Escape
	// case, right when it lets an Escape through to dismiss what it
	// believes is currently showing (hence exported-within-package field
	// access from tui.go rather than a method: that call site isn't part
	// of this subsystem).
	acDismissed bool

	// appliedInitialRerunFlags is a one-shot latch: --only-failed/--only-
	// unreachable/--resume-where-failed (initialRerunDefaults) only ever
	// get to pre-check a box once, the very first time rebuild runs - a
	// later reopen (the user cancelled and pressed 'r' again) must never
	// re-check a box the user has since unchecked by hand.
	appliedInitialRerunFlags bool
}

// newRerunFieldSync builds the four fields and three checkboxes, wires
// every sync/autocomplete handler between them, and registers form as the
// *tview.Form they'll be added to by rebuild(). form/state are shared
// references this type doesn't own; knownTags/knownPlayNames/knownGroups/
// initialRerunDefaults are copied in since NewLiveTUI's own parameters
// aren't needed anywhere outside this subsystem (confirmed by grep before
// this extraction) and so were never hoisted onto liveSession itself.
func newRerunFieldSync(form *tview.Form, state *playbook.PlaybookState, knownTags, knownPlayNames []string, knownGroups *atomic.Pointer[[]string], initialRerunDefaults runner.InitialRerunDefaults, showEE, debug bool) *rerunFieldSync {
	r := &rerunFieldSync{
		showEE:               showEE,
		debug:                debug,
		form:                 form,
		state:                state,
		knownTags:            knownTags,
		knownPlayNames:       knownPlayNames,
		knownGroups:          knownGroups,
		initialRerunDefaults: initialRerunDefaults,
	}

	// There used to be a "Start with task" field here too, gated by its own
	// checkbox in the original design - dropped for two independent
	// reasons. First, design-docs/Rerun.md's "Extend rerun dialog" item 1:
	// task names aren't unique (most playbooks are thin per-play tasks
	// naming the role they call, which repeats across plays), so
	// --start-at-task can't reliably target one exact position - a user
	// can still pass it by hand as a raw ansible-playbook passthrough arg,
	// just with no dedicated field/autocomplete for it here. Second, and
	// still relevant to the checkboxes below even with the field itself
	// gone: live testing of that original "Start at task" checkbox found a
	// genuine tview quirk - InputField.SetDisabled unconditionally calls
	// its own finished(-1), which, once any real Tab/Enter has happened
	// anywhere in the form's lifetime, Form's shared handler replays as a
	// stray navigation key (confirmed against inputfield.go/form.go's own
	// default case for a negative key) - so toggling the checkbox silently
	// advanced focus by one, *in addition to* whatever Tab the user pressed
	// right after, landing text one field over from where it was typed.
	// Checkbox.SetDisabled has the exact same unconditional finished(-1)
	// call (checkbox.go) - so "Resume where failed"/"Only failed"/"Only
	// unreachable" below deliberately never call SetDisabled on anything:
	// they write into playField/hostsField instead of disabling them, and
	// omit themselves from the form entirely (rebuild, below) rather than
	// appearing disabled, when there's nothing for them to do.
	//
	// playField (design-docs/StartWithPlay.md) is a freeform single-value
	// field - empty means "whole playbook." Unlike Tags/Hosts, an empty
	// match here isn't passed straight through to ansible-playbook:
	// requestRerun resolves it into a trimmed, temporary copy of the
	// playbook itself before spawning (runner.NewRequestRerun), rather
	// than any flag ansible-playbook understands natively.
	r.playField = tview.NewInputField().SetLabel("Start with play: ")
	r.tagsField = tview.NewInputField().SetLabel("Limit tags to: ")
	r.skipTagsField = tview.NewInputField().SetLabel("Skip tags: ")
	r.hostsField = tview.NewInputField().SetLabel("Limit hosts to: ")
	r.eeField = tview.NewInputField().SetLabel("Execution environment: ")

	r.resumeCheckbox = tview.NewCheckbox().SetLabel("Resume where failed")
	r.onlyFailedCheckbox = tview.NewCheckbox().SetLabel("Only failed")
	r.onlyUnreachableCheckbox = tview.NewCheckbox().SetLabel("Only unreachable")
	for _, c := range []*tview.Checkbox{r.resumeCheckbox, r.onlyFailedCheckbox, r.onlyUnreachableCheckbox} {
		uikit.StyleCheckbox(c) // focused look; the rest comes from the form (uikit.StyleForm)
	}

	r.resumeCheckbox.SetChangedFunc(r.resumeCheckboxChanged)
	r.onlyFailedCheckbox.SetChangedFunc(func(checked bool) {
		r.setHostsFieldFromCheckboxes(checked, r.onlyUnreachableCheckbox.IsChecked())
	})
	r.onlyUnreachableCheckbox.SetChangedFunc(func(checked bool) {
		r.setHostsFieldFromCheckboxes(r.onlyFailedCheckbox.IsChecked(), checked)
	})

	// Autocomplete (design-docs/Autocomplete.md): tagsField/skipTagsField
	// share one candidate list (knownTags, built once by source.go's
	// BuildTaskSourceIndex - a static scan of the playbook/role YAML tree,
	// the only way to source any tag at all, since Ansible's own event
	// stream never carries a task's tags); hostsField reads state.AllHosts
	// fresh on every call via r.matchHosts, so its own candidates keep
	// growing as the run discovers more hosts; playField shares
	// knownPlayNames' static-scan origin (source.ListTopLevelPlayNames).
	// matchTags/matchHosts/matchPlay are also called directly from
	// autocompleteOpenNow (below), itself called from SetInputCapture -
	// recomputed from the field's own current text on every check rather
	// than mirrored into a bool set only inside these callbacks, since
	// InputField.Blur() clears its drop-down internally without
	// re-invoking this callback, which would let a mirrored flag go stale
	// across a mouse-driven focus change.
	r.wireAutocomplete(r.tagsField, r.matchTags, replaceLastToken)
	r.wireAutocomplete(r.skipTagsField, r.matchTags, replaceLastToken)
	r.wireAutocomplete(r.hostsField, r.matchHosts, replaceLastToken)
	r.wireAutocomplete(r.playField, r.matchPlay, func(current, picked string) string { return picked })

	// playField/hostsField each combine resetDismissed with the "the user
	// just edited me directly, not via a checkbox - break the link" half
	// of the sync logic above (SetChangedFunc holds exactly one callback,
	// so these can't be wired separately). syncingPlayField/
	// syncingHostsField distinguish a checkbox's own SetText call (skip
	// reacting) from a real keystroke (react by unchecking); see their own
	// doc comments above for why suppressPlayClear/suppressHostsClear are
	// also needed alongside them.
	r.playField.SetChangedFunc(r.playFieldChanged)
	r.tagsField.SetChangedFunc(r.resetDismissed)
	r.skipTagsField.SetChangedFunc(r.resetDismissed)
	r.hostsField.SetChangedFunc(r.hostsFieldChanged)

	return r
}

func (r *rerunFieldSync) setPlayField(text string) {
	r.syncingPlayField = true
	r.playField.SetText(text)
	r.syncingPlayField = false
}

// setHostsFieldFromCheckboxes takes both checkboxes' checked state as
// explicit parameters rather than querying onlyFailedCheckbox.IsChecked()/
// onlyUnreachableCheckbox.IsChecked() itself - confirmed live (and against
// checkbox.go's own SetChecked): SetChecked invokes the "changed" callback
// *before* updating its own internal checked field, so a checkbox reading
// its own IsChecked() from inside its own changed-handler sees the state
// it's *leaving*, not the one it's being set to - the resumeCheckbox ->
// onlyFailedCheckbox cascade in resumeCheckboxChanged is exactly such a
// call, and silently computed an empty hosts list until this was passed
// explicitly instead. Each of the two checkboxes' own handlers passes its
// own new checked value directly and only ever queries the *other* one's
// IsChecked() (safe - neither checkbox's own SetChecked call is ever
// nested inside the other's).
func (r *rerunFieldSync) setHostsFieldFromCheckboxes(onlyFailed, onlyUnreachable bool) {
	if r.suppressHostsClear {
		return // this uncheck came from hostsField's own edit handler
		// below - it already holds the text the user just typed, and
		// recomputing here would fight that edit.
	}
	hosts := resolvedRerunHosts(onlyFailed, onlyUnreachable, r.currentFailedHosts, r.currentUnreachableHosts)
	r.syncingHostsField = true
	r.hostsField.SetText(strings.Join(hosts, ","))
	r.syncingHostsField = false
}

func (r *rerunFieldSync) resumeCheckboxChanged(checked bool) {
	if checked {
		r.setPlayField(r.currentResumePlay)
		r.onlyFailedCheckbox.SetChecked(true) // cascades into
		// setHostsFieldFromCheckboxes via onlyFailedCheckbox's own handler
		// - a real, intended cascade, not a field edit, so no suppress
		// flag needed here.
		return
	}
	if !r.suppressPlayClear {
		r.setPlayField("")
	}
	// Unlike playField above, Only failed's own uncheck here is
	// unconditional - not gated on suppressPlayClear - per Rerun.md:
	// unchecking "Resume where failed" always takes "Only failed" down
	// with it, whether that happened by clicking the checkbox directly or
	// as the side effect of editing playField just above. A no-op if it's
	// already unchecked (the user broke that half of the link separately -
	// see onlyFailedCheckbox's own handler for why that's allowed to
	// stand on its own).
	r.onlyFailedCheckbox.SetChecked(false)
}

func (r *rerunFieldSync) playFieldChanged(text string) {
	r.resetDismissed(text)
	if !r.syncingPlayField && r.resumeCheckbox.IsChecked() {
		r.suppressPlayClear = true
		r.resumeCheckbox.SetChecked(false)
		r.suppressPlayClear = false
	}
}

func (r *rerunFieldSync) hostsFieldChanged(text string) {
	r.resetDismissed(text)
	if !r.syncingHostsField && (r.onlyFailedCheckbox.IsChecked() || r.onlyUnreachableCheckbox.IsChecked()) {
		r.suppressHostsClear = true
		r.onlyFailedCheckbox.SetChecked(false)
		r.onlyUnreachableCheckbox.SetChecked(false)
		r.suppressHostsClear = false
	}
}

func (r *rerunFieldSync) matchTags(text string) []string { return matchToken(r.knownTags, text) }

// matchHosts' candidates are state.AllHosts (live, grows as the run
// discovers hosts - read fresh on every call, not captured once) plus
// knownGroups (the inventory's groups and hosts, fetched once in the
// background at session startup, so possibly not there yet - read fresh on
// every call). The inventory's hosts are what the very first dialog offers,
// before any run has reported one; a host both lists name is offered once.
func (r *rerunFieldSync) matchHosts(text string) []string {
	candidates := append([]string{}, r.state.AllHosts...)
	if r.knownGroups != nil {
		if g := r.knownGroups.Load(); g != nil {
			seen := map[string]bool{}
			for _, h := range candidates {
				seen[h] = true
			}
			for _, n := range *g {
				if !seen[n] {
					candidates = append(candidates, n)
				}
			}
		}
	}
	return matchToken(candidates, text)
}
func (r *rerunFieldSync) matchPlay(text string) []string {
	return matchTaskName(r.knownPlayNames, text)
}

// wireAutocomplete's apply func decides how a picked suggestion gets
// written back into the field: replaceLastToken for the comma-separated
// multi-value fields (Tags/Skip tags/Hosts - only the token currently
// being typed is replaced, everything before the last comma is carried
// through untouched), or a plain whole-field replace for playField, which
// - unlike the other three - has only ever one value to begin with, so
// there's no earlier token to preserve.
func (r *rerunFieldSync) wireAutocomplete(field *tview.InputField, match func(string) []string, apply func(current, picked string) string) {
	uikit.StyleAutocomplete(field)
	field.SetAutocompleteFunc(match).
		SetAutocompleteUseTags(false). // plain hostnames/tags/task names,
		// and avoids a literal '[' in one being misread as a color tag -
		// the same class of bug this app guards against everywhere else
		// dynamic text meets a tags-aware widget.
		SetAutocompletedFunc(func(text string, index, source int) bool {
			// Navigating (arrow keys) only moves the highlight within the
			// drop-down itself - deliberately not previewed into the
			// field's own text. Confirmed live: replaceLastToken's own
			// trailing ", " empties the *next* token, which InputField's
			// own "text changed -> re-run Autocomplete()" housekeeping
			// (inputfield.go) sees as "no more matches" and silently
			// closes the drop-down after a single Down press - so a live
			// preview here would make navigation stop working after one
			// step, not just look different.
			if source == tview.AutocompletedNavigate {
				return false
			}
			field.SetText(apply(field.GetText(), text))
			return true
		})
}

func (r *rerunFieldSync) resetDismissed(string) { r.acDismissed = false }

// autocompleteOpenNow reports whether the currently focused re-run dialog
// field has any live autocomplete matches for its current text - used by
// SetInputCapture to decide whether Enter/Escape should reach the field's
// own native drop-down handling (pick/dismiss) or, as today, submit/close
// the whole dialog.
func (r *rerunFieldSync) autocompleteOpenNow() bool {
	if r.acDismissed {
		return false
	}
	switch {
	case r.playField.HasFocus():
		return len(r.matchPlay(r.playField.GetText())) > 0
	case r.tagsField.HasFocus():
		return len(r.matchTags(r.tagsField.GetText())) > 0
	case r.skipTagsField.HasFocus():
		return len(r.matchTags(r.skipTagsField.GetText())) > 0
	case r.hostsField.HasFocus():
		return len(r.matchHosts(r.hostsField.GetText())) > 0
	default:
		return false
	}
}

// rebuild re-derives currentFailedHosts/currentUnreachableHosts/
// currentResumePlay and rebuilds form's own item list to match - called
// every time the dialog opens (openRerunDialog, tui.go), not just once at
// construction, since "which hosts failed/were unreachable last time" is
// tied to whichever generation most recently finished, not a sticky user
// preference the way playField/tagsField/hostsField's own text is.
//
// len(state.Plays) == 0 is what distinguishes "nothing has run yet in this
// process" (only ever true for the "rerun" verb's very first dialog open -
// a "run"/"role" session's first 'r' press, and a revisit session's own
// replayed state, both already have real plays by the time a dialog can
// open at all) from every other case, where state itself - live or
// replayed - is always the right source over initialRerunDefaults, which
// only that one first-open case ever populates.
//
// tview.Form.Clear(false) only clears the form's own item list (f.items =
// nil) - confirmed via form.go - it never touches the underlying
// *InputField/*Checkbox instances' own text/checked state, so re-adding
// the same instances below is exactly as safe as never having removed
// them.
func (r *rerunFieldSync) rebuild() {
	if len(r.state.Plays) == 0 {
		r.currentFailedHosts = r.initialRerunDefaults.FailedHosts
		r.currentUnreachableHosts = r.initialRerunDefaults.UnreachableHosts
		r.currentResumePlay = resumablePlayName(r.initialRerunDefaults.ResumePlay, r.knownPlayNames)
	} else {
		r.currentFailedHosts = r.state.FailedHosts()
		r.currentUnreachableHosts = r.state.UnreachableHosts()
		r.currentResumePlay = resumablePlayName(r.state.EarliestFailingPlay(), r.knownPlayNames)
	}

	r.form.Clear(false)
	if r.debug {
		r.form.AddFormItem(r.tagsField)
		r.form.AddFormItem(r.skipTagsField)
		r.form.AddFormItem(r.hostsField)
		return
	}
	if !r.role {
		r.form.AddFormItem(r.playField)
		if r.currentResumePlay != "" {
			r.form.AddFormItem(r.resumeCheckbox)
		}
	}
	r.form.AddFormItem(r.tagsField)
	r.form.AddFormItem(r.skipTagsField)
	r.form.AddFormItem(r.hostsField)
	if len(r.currentFailedHosts) > 0 {
		r.form.AddFormItem(r.onlyFailedCheckbox)
	}
	if len(r.currentUnreachableHosts) > 0 {
		r.form.AddFormItem(r.onlyUnreachableCheckbox)
	}
	// Last, after the checkboxes: they belong with the hosts field they
	// write into, and the run-wide environment choice is a different kind
	// of option that shouldn't split them.
	if r.showEE {
		r.form.AddFormItem(r.eeField)
	}

	if !r.appliedInitialRerunFlags {
		r.appliedInitialRerunFlags = true
		if r.initialRerunDefaults.CheckResumeWhereFailed {
			r.resumeCheckbox.SetChecked(true)
		} else if r.initialRerunDefaults.CheckOnlyFailed {
			r.onlyFailedCheckbox.SetChecked(true)
		}
		if r.initialRerunDefaults.CheckOnlyUnreachable {
			r.onlyUnreachableCheckbox.SetChecked(true)
		}
	}
}

// s.tagsPreFilled/s.skipTagsPreFilled/s.hostsPreFilled latch true the first
// time openRerunDialog ever pre-fills each field, independent of what the
// field then contains - deliberately not re-derived from GetText() == ""
// on every open (that was the original design, and a real bug caught
// live: clearing a field to "" is itself a meaningful, intentional edit -
// Reassemble treats an empty Hosts as "no --limit, all hosts" - but
// GetText() == "" can't tell that apart from "never touched," so the
// *next* open silently re-pre-filled over the user's own deliberate
// choice to clear it). A one-time latch has no such ambiguity: once a
// field has been pre-filled once, it is never touched by this function
// again, regardless of what the user does with it afterward, empty
// included.

// openRerunDialog (Rerun.md's 'r' key - see SetInputCapture, gated there
// on processDone since re-running only makes sense once a run has
// finished). Play is never pre-filled from the tree cursor - there's no
// single "current play" to derive one from reliably - but it IS
// pre-filled from s.initialPlay (this process's own invocation's own
// --start-at-play, if any - design-docs/StartWithPlay.md), the same way
// Tags/Hosts pre-fill from s.initialTags/s.initialHosts: only the very
// first time the dialog is opened at all - see s.playPreFilled/
// s.tagsPreFilled/s.skipTagsPreFilled/s.hostsPreFilled above - every open
// after that leaves the field alone, whatever it now contains.
func (s *liveSession) openRerunDialog() {
	s.rerunDialogOpen = true
	if s.debug.mode {
		if s.debug.sess != nil && !s.processDone.Load() {
			s.rerunForm.SetTitle(" Restart - ends the paused run (enter/esc) ")
		} else {
			s.rerunForm.SetTitle(" Restart (enter: restart, esc: cancel) ")
		}
	}

	if !s.playPreFilled && !s.isRole {
		s.rerunFields.playField.SetText(s.initialPlay)
		s.playPreFilled = true
	}
	if !s.tagsPreFilled {
		s.rerunFields.tagsField.SetText(s.initialTags)
		s.tagsPreFilled = true
	}
	if !s.skipTagsPreFilled {
		s.rerunFields.skipTagsField.SetText(s.initialSkipTags)
		s.skipTagsPreFilled = true
	}
	if !s.hostsPreFilled {
		s.rerunFields.hostsField.SetText(s.initialHosts)
		s.hostsPreFilled = true
	}
	if !s.eePreFilled {
		// What this session runs in right now (empty: the host) - the
		// process-wide setting main/revisit activated, runner.
		// ExecutionEnvironment.
		image := ""
		if ee := runner.ExecutionEnvironment(); ee != nil {
			image = ee.Image
		}
		s.rerunFields.eeField.SetText(image)
		s.eePreFilled = true
	}

	// s.rerunFields.rebuild runs after the one-shot text pre-fills above,
	// deliberately - on the "rerun" verb's very first open, its own
	// CLI-flag-driven checkbox pre-check (initialRerunDefaults) writes
	// into s.rerunFields.playField/hostsField too (via the checkboxes'
	// own SetChangedFunc cascade), and that write needs to be the one
	// that wins. Running this first (tried live, reverted) let the plain
	// s.initialPlay/s.initialHosts pre-fill above - "" for both, since a
	// --resume-where-failed/--only-failed invocation has no
	// --start-at-play/-l of its own - clobber right back over what the
	// checkbox cascade had just filled in. Every open after the first
	// re-derives the three checkboxes' own availability/defaults fresh
	// regardless (see its own doc comment for why this, unlike the text
	// fields' one-shot latches above, is never itself one-time-only) -
	// reordering relative to those latches only matters for the one open
	// where both fire.
	s.rerunFields.rebuild()

	// What the fields hold when the dialog opens was not typed just now: no
	// completion drop-down is open, so Enter submits at once instead of
	// picking a suggestion (acDismissed is reset by the next edit). After
	// the pre-fills and rebuild above, whose SetText calls reset it.
	s.rerunFields.acDismissed = true
	s.rerunForm.SetFocus(0) // always start on the Play field (the first,
	// broadest-scope option - design-docs/StartWithPlay.md), not
	// wherever focus happened to be left inside the form the last time
	// it closed.
	s.pages.ShowPage("rerun")
	s.app.SetFocus(s.rerunForm)
	if s.viewingOutput {
		// Over the drill-down (debug's restart): its tabs may still report
		// focus (TabbedPane.Blur's doc comment) and would take the keys
		// meant for the form's fields.
		s.outputTabs.Blur()
	}
}

// submitRerun (Enter while s.rerunDialogOpen - see SetInputCapture) reads
// the form's own current values, closes the dialog, and starts a new
// generation - resetting this session's own view state and restarting
// the heartbeat ticker.
func (s *liveSession) submitRerun() {
	if s.debug.mode {
		s.debugSubmitRestart()
		return
	}
	startAtPlay := strings.TrimSpace(s.rerunFields.playField.GetText()) // empty
	// means "whole playbook" - see s.playField's own doc comment.
	if s.isRole {
		startAtPlay = "" // not in the form: a role has one play
	}
	tags := strings.TrimSpace(s.rerunFields.tagsField.GetText())
	skipTags := strings.TrimSpace(s.rerunFields.skipTagsField.GetText())
	hosts := strings.TrimSpace(s.rerunFields.hostsField.GetText())
	if s.rerunFields.showEE {
		// An image selects an execution environment (the rest of its
		// settings come from the configuration), empty the host. Becomes
		// the setting every later generation - and the history entry
		// requestRerun records - uses.
		o := config.EEOverride{Disable: true}
		if image := strings.TrimSpace(s.rerunFields.eeField.GetText()); image != "" {
			o = config.EEOverride{Image: image}
		}
		runner.SetExecutionEnvironment(config.ResolveEE(config.MergedSettingsConfig(), o))
	}
	if !s.debug.mode {
		activateCapture() // the environment may have changed
	}
	s.closeDialogs()

	if s.view.data != nil {
		s.endView() // the view session becomes a run
	}
	if s.role.active {
		s.roleLeave() // the run takes the screen; q brings the files back
	}
	s.noteFilters(tags, skipTags, hosts)
	s.requestRerun(startAtPlay, tags, skipTags, hosts) // resets
	// processDone/exitCode/state synchronously (see main.go) - by the
	// time this returns, s.rebuild() below already sees a running, empty
	// generation.
	s.generationRestarted()
}

// generationRestarted resets the view state for a generation that
// requestRerun has just started and redraws: the re-run dialog's Enter, and
// 'r' of a test session, which has no dialog.
func (s *liveSession) generationRestarted() {
	s.expanded = map[*playbook.TaskNode]bool{}
	s.autoExpanded = map[*playbook.TaskNode]bool{}
	s.messageTasks = nil
	s.messagesCollapsed = false
	s.recapHostExpanded = map[string]bool{}
	s.recapCategoryExpanded = map[recapCategoryRowID]bool{}
	s.currentID = nil
	s.following = true
	s.failureCursorPlaced = false
	s.haveFrozenElapsed = false
	s.frozenElapsed = 0
	s.finishedNotifySent = false
	s.taskFailedNotifyCount = 0
	s.suppressedTaskFailures = 0
	s.lastAppliedSelectedIndex = -1 // a fresh generation's row 0 must not
	// be mistaken for "no change" just because it happens to match
	// whatever index the previous generation last applied.
	s.debug.taskVarsCache = map[debugVarsKey]json.RawMessage{} // captured variables too
	s.debug.vaultMaskCache = map[debugVarsKey]vaultMask{}
	s.debug.originCache = map[debugVarsKey]map[string]string{}
	s.resolveCache = map[resolveKey]uikit.ResolvedRender{} // a new generation
	// means new vars/facts - any cached "Resolved" render is for a
	// previous generation's own values and must not linger.
	s.fileCache = map[resolveKey]uikit.ResolvedRender{} // same reasoning -
	// a new generation's fetched file content is just as stale as its
	// resolved values (closeOutput is s.fileCache's *other* invalidation
	// point, for within-generation staleness).
	s.everStarted = true // only a real transition the very first time
	// this fires for the "rerun" Verb's startup dialog (see
	// startWithRerunDialog) - a harmless no-op reassignment every time
	// after that, since it's already true for every other case.
	if s.revisitActive {
		// A real generation is starting - this session is no longer
		// showing "old data," so the revisit chrome and the Esc-back-
		// to-the-list binding both go away, for good, for the rest of
		// this session (design-docs/Revisit.md). Reset directly on the
		// already-constructed widgets rather than via s.chromeStyle/
		// s.chromeBg (those only ever governed how things started out).
		s.revisitActive = false
		s.topBar.SetTextStyle(s.liveChromeStyle)
		s.outputTopBar.SetTextStyle(s.liveChromeStyle)
		s.outputBottomBar.SetTextStyle(s.liveChromeStyle)
		s.splitHeader.SetTextStyle(s.liveChromeStyle)
		s.bottomBar.SetTextStyle(s.liveChromeStyle)
		s.stdout.topBar.SetTextStyle(s.liveChromeStyle)
		s.stdout.bottomBar.SetTextStyle(s.liveChromeStyle)
		s.splitDivider.SetBackgroundColor(s.liveChromeBg)
		s.outputTabs.SetHeaderStyle(s.liveChromeStyle, s.liveChromeColorName)
		// Style alone isn't enough for s.bottomBar: unlike s.topBar/
		// s.splitHeader (whose visible text is rebuilt from scratch on
		// every s.rebuild() call, always reading chromeColorName/
		// showElapsed/s.revisitActive fresh), s.bottomBar's own text is a
		// plain string baked in once at whichever point last set it
		// (construction, closeOutput, or rebuild's own split-mode
		// toggle) and never otherwise refreshed - a real bug caught
		// live: without this, "Esc: back to the list" kept showing (with
		// the right style/color!) even after a revisit session was
		// promoted to a real rerun and Esc had already stopped doing
		// that.
		s.bottomBar.SetText(s.currentMainBottomBarText())
	}
	s.stats.csvName = "" // a new run: its CSV is named after it
	s.startedAt = time.Now()
	s.rebuild() // clear the previous run's rows immediately, rather than
	// leaving them on screen until the new generation's first event
	// arrives.
	s.startHeartbeat()
}
