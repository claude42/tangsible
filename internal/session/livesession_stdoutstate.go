package session

import (
	"code.aw.net/claude/tangsible/internal/runner"
	"github.com/rivo/tview"
)

// stdoutState is the raw-output view's own part of liveSession (s.stdout,
// livesession_stdout.go; the 'o' key). viewingStdout, the mode flag read
// all over the input and rebuild code, stays on liveSession itself.
type stdoutState struct {
	view      *tview.TextView
	topBar    *tview.TextView
	bottomBar *tview.TextView
	search    *tabSearchPanel
	following bool
	// shownLog/shown: which log view currently holds
	// lines from, and how many - syncStdoutView's "what's new" bookmark.
	shownLog *runner.OutputLog
	shown    int
	// rendered counts the lines the view holds (a scope shows fewer than
	// shown), scope is what it shows, lastScope the narrowed one left by A.
	rendered  int
	scope     stdoutScope
	lastScope stdoutScope
	// The 's' save dialog (livesession_stdoutsave.go).
	saveOpen  bool
	saveInput *tview.InputField
	saveFlex  *tview.Flex
}
