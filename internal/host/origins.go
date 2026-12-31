package host

import (
	"code.aw.net/claude/tangsible/internal/ansiblever"
	"code.aw.net/claude/tangsible/internal/runner"
	"github.com/rivo/tview"
)

// Whether the Variables tab exists depends on the ansible-core the tools run
// (ansiblever.HostOrigins). On the host that is asked at once, as it takes a
// fraction of a second. In an execution environment it starts a container, so
// the screen opens without the tab and the tab joins when the answer is in.
//
// originsState is touched only on tview's event loop (or before it runs).
var originsState struct {
	done     bool   // the answer is known
	on       bool   // ... and the tab is offered
	watching bool   // the probe was started
	upgrade  func() // adds the tab to the most recently built page
}

// variablesTabEnabled reports whether the Variables tab is offered: it reads
// the file and line every value came from out of ansible's data tags, which
// exist from ansible-core 2.19 (design-docs/Variables.md). A variable so that
// a test can show the views either way.
var variablesTabEnabled = func() bool { return originsState.on }

// probeOrigins asks the ansible-core: a variable for the tests.
var probeOrigins = ansiblever.HostOrigins

// StartOriginsProbe starts asking the ansible-core in an execution
// environment, so the answer is nearer when the first page is built. A
// no-op on the host, where the page build asks itself.
func StartOriginsProbe() {
	if runner.ExecutionEnvironment() != nil {
		go probeOrigins()
	}
}

// settleOrigins makes originsState current for a page about to be built and
// reports whether the answer is still outstanding. Then a page registers
// upgrade, which runs on the event loop once the tab turns out to be offered.
func settleOrigins(app *tview.Application) (pending bool) {
	if originsState.done {
		return false
	}
	if runner.ExecutionEnvironment() == nil {
		originsState.on = probeOrigins()
		originsState.done = true
		return false
	}
	if !originsState.watching {
		originsState.watching = true
		go func() {
			on := probeOrigins()
			app.QueueUpdateDraw(func() {
				originsState.on, originsState.done = on, true
				if on && originsState.upgrade != nil {
					originsState.upgrade()
				}
				originsState.upgrade = nil
			})
		}()
	}
	return true
}
