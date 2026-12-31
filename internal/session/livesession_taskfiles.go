package session

import (
	"context"
	"os"
	"path/filepath"

	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/source"
	"code.aw.net/claude/tangsible/internal/uikit"
)

// indexTaskFiles makes sure the source of every task on screen is known to
// the Task definition tab and the filters. The index built at startup covers
// the project's own files; a task can also run from elsewhere: a collection
// installed under ~/.ansible, a role on the roles path, a file only a dynamic
// include names. The event carries the file Ansible really loaded, so a task
// whose path the index does not know gets that file read, once. A file the
// host does not have, with an execution environment active, is read out of
// the image (readFromImage): a role or collection installed only there.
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
			if s.readFromImage(file) {
				continue
			}
			for key, text := range source.TasksOfFile(file) {
				if _, have := s.sourceIndex[key]; !have {
					s.sourceIndex[key] = text
				}
			}
		}
	}
	s.startImageFiles()
}

// readFromImage queues file to be read out of the active execution
// environment's image, and reports whether it did: file is an absolute path
// the host does not have. Event loop only.
func (s *liveSession) readFromImage(file string) bool {
	if !filepath.IsAbs(file) || runner.ExecutionEnvironment() == nil {
		return false
	}
	if _, err := os.Stat(file); err == nil {
		return false
	}
	s.imageFilesPending = append(s.imageFilesPending, file)
	return true
}

// startImageFiles reads what readFromImage queued, all of it with one
// container, one read at a time: the tasks of a run stream in, and the files
// that arrive meanwhile go with the next read. A file that cannot be read is
// not tried again; the tab then shows no definition, as before. Event loop
// only.
func (s *liveSession) startImageFiles() {
	if s.imageFilesRunning || len(s.imageFilesPending) == 0 || s.quitting.Load() {
		return
	}
	batch := s.imageFilesPending
	s.imageFilesPending = nil
	s.imageFilesRunning = true
	go func() {
		files, _ := runner.ReadImageFiles(context.Background(), batch)
		if s.quitting.Load() {
			return
		}
		s.app.QueueUpdateDraw(func() {
			s.imageFilesRunning = false
			for file, data := range files {
				for key, text := range source.TasksOfData(file, data) {
					if _, have := s.sourceIndex[key]; !have {
						s.sourceIndex[key] = text
					}
				}
			}
			s.startImageFiles()
			if s.viewingOutput && s.outputTask != nil {
				if _, ok := files[uikit.TaskSourceFile(s.outputTask.Path)]; ok {
					// The open tab was built without it.
					key := resolveKey{s.outputTask, s.outputHost}
					s.renderOutputTabs(s.outputTask, s.outputHost, s.resolveCache[key], s.docsCache[uikit.TaskAction(s.outputTask, s.outputHost)], s.fileCache[key])
				}
			}
			s.rebuild()
		})
	}()
}

// onHost says whether the host has file.
func onHost(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}
