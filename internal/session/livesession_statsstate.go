package session

import (
	"code.aw.net/claude/tangsible/internal/uikit"
	"github.com/rivo/tview"
)

// statsState is the statistics screen's own part of liveSession (s.stats,
// livesession_stats.go): its page's bars and tab pane (hostsView/playsView
// and the other views are the tabs' bodies) and the CSV export dialog.
type statsState struct {
	topBar       *tview.TextView
	bottomBar    *tview.TextView
	tabs         *uikit.TabbedPane
	overviewView *tview.TextView
	hostsView    *tview.TextView
	playsView    *tview.TextView
	timelineView *tview.TextView
	tasksView    *tview.TextView
	allTasksView *tview.TextView
	// playPicker chooses the play the Tasks tab shows;
	// syncing guards its selected callback while renderStats
	// refills the options.
	playPicker *tview.DropDown
	syncing    bool
	// The CSV export dialog ('c'); csvName is the file name it suggests
	// when set (a revisited run's own name) - "" names it after this run
	// (timingCSVFileName), and a re-run from the session clears it.
	exportOpen  bool
	exportInput *tview.InputField
	exportFlex  *tview.Flex
	csvName     string
}
