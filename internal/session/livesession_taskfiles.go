package session

import (
	"code.aw.net/claude/tangsible/internal/source"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// indexTaskFiles makes sure the source of every task on screen is known to
// the Task definition tab and the filters. The index built at startup covers
// the project's own files; a task can also run from elsewhere: a collection
// installed under ~/.ansible, a role on the roles path, a file only a dynamic
// include names. The event carries the file Ansible really loaded, so a task
// whose path the index does not know gets that file read, once.
//
// Runs at the start of every rebuild, on the event loop (the only place the
// index is written). A file that is gone or is no YAML gives nothing and is
// not tried again.
func (s *liveSession) indexTaskFiles() {
	if s.sourceIndex == nil {
		return
	}
	for _, play := range s.state.Plays {
		for _, task := range play.Tasks {
			if _, known := s.sourceIndex[task.Path]; known || task.Path == "" {
				continue
			}
			file := uikit.TaskSourceFile(task.Path)
			if file == "" || s.taskFilesTried[file] {
				continue
			}
			if s.taskFilesTried == nil {
				s.taskFilesTried = map[string]bool{}
			}
			s.taskFilesTried[file] = true
			for key, text := range source.TasksOfFile(file) {
				if _, have := s.sourceIndex[key]; !have {
					s.sourceIndex[key] = text
				}
			}
		}
	}
}
