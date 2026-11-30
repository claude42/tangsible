package session

import "code.aw.net/claude/tangsible/internal/staticplay"

// viewState is the view verb's own part of liveSession (s.view,
// livesession_view.go). The zero value is every other verb's state.
type viewState struct {
	// data is the view verb's static data; non-nil while the session shows
	// the playbook without having run it (nil again after endView).
	data *staticplay.View
	// notice is a transient note after the view bars' hints (reload
	// result); reloading guards against overlapping reloads.
	notice    string
	reloading bool
}
