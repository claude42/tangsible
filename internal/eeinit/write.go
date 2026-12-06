package eeinit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxBackups is how many numbered backups of the draft are kept: ".1" (the
// newest) to ".5" (the oldest)
// (design-docs/EEInit.md, "Replacing an existing draft").
const MaxBackups = 5

// staleTempAge is how old a leftover temporary file must be to be removed.
const staleTempAge = time.Hour

// WriteResult is what WriteDraft did.
type WriteResult struct {
	// Unchanged: the file already held exactly this content; nothing was written.
	Unchanged bool
	// Created: there was no file before; Replaced: there was one and it is now
	// the new draft.
	Created, Replaced bool
	// Backup is the base name of the backup of the old file, "" if none was made.
	Backup string
	// Pruned are the backups removed to stay within MaxBackups; Warnings are
	// failures that did not stop the write.
	Pruned, Warnings []string
}

// CheckOutputPath fails when path exists and is not a regular file (a symlink,
// a directory): writing through a symlink would change its target, replacing
// it would break it.
func CheckOutputPath(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if !fi.Mode().IsRegular() {
		kind := "not a regular file"
		if fi.Mode()&fs.ModeSymlink != 0 {
			kind = "a symlink"
		} else if fi.IsDir() {
			kind = "a directory"
		}
		return fmt.Errorf("%s is %s; not replacing it", filepath.Base(path), kind)
	}
	return nil
}

func dirNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

func tempPrefix(base string) string { return "." + base + ".tmp-" }

// removeStaleTemps removes leftover temporary files (a crashed or killed
// earlier run) older than staleTempAge.
func removeStaleTemps(dir, base string) {
	for _, name := range dirNames(dir) {
		if !strings.HasPrefix(name, tempPrefix(base)) {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(dir, name)); err == nil && fi.Mode().IsRegular() && time.Since(fi.ModTime()) > staleTempAge {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// stageTemp writes content to a new temporary file next to path, with mode,
// and returns its path. The file is created exclusively.
func stageTemp(path string, content []byte, mode fs.FileMode) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), tempPrefix(filepath.Base(path))+"*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	fail := func(err error) (string, error) {
		f.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := f.Chmod(mode); err != nil {
		return fail(err)
	}
	if _, err := f.Write(content); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// rotateBackups makes room for a new backup and keeps path as ".1": the
// newest backup always has the number 1. A ".<MaxBackups>" is removed (its
// name is returned), every other ".N" below it moves to ".N+1", then path is
// hard-linked to ".1", so path itself stays in place (and complete) until it
// is replaced. Where links are not available the file is copied, exclusively.
// Only the names ".1" to ".<MaxBackups>" are looked at. A crash in between
// loses at most the oldest backup, never path.
func rotateBackups(path string) (backup string, pruned []string, err error) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	name := func(n int) string { return fmt.Sprintf("%s.%d", base, n) }
	if _, err := os.Lstat(filepath.Join(dir, name(MaxBackups))); err == nil {
		if err := os.Remove(filepath.Join(dir, name(MaxBackups))); err != nil {
			return "", nil, err
		}
		pruned = append(pruned, name(MaxBackups))
	}
	for n := MaxBackups - 1; n >= 1; n-- {
		src := filepath.Join(dir, name(n))
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		if err := os.Rename(src, filepath.Join(dir, name(n+1))); err != nil {
			return "", pruned, err
		}
	}
	dst := filepath.Join(dir, name(1))
	if err := os.Link(path, dst); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", pruned, fmt.Errorf("%s appeared meanwhile (another ee init running?)", name(1))
		}
		// no hard links here: copy
		if err := copyExclusive(path, dst); err != nil {
			return "", pruned, err
		}
	}
	return name(1), pruned, nil
}

func copyExclusive(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// syncDir makes the rename durable; best effort.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// WriteDraft puts content at path (design-docs/EEInit.md, "Replacing an
// existing draft"). An existing file with the same content is left alone. A
// different one is kept as backup ".1" (unless backup is false; older backups
// move up by one, see rotateBackups), then replaced; at most MaxBackups backups
// remain. The old file is never renamed away: the new content is written to a
// temporary file first, the backup is a hard link, and the temporary file is renamed over path (atomic), so at every
// instant path holds the complete old or the complete new content.
func WriteDraft(path string, content []byte, backup bool) (WriteResult, error) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	removeStaleTemps(dir, base)
	// A file that appears while the new one is created without a previous
	// file is the "existing" case: start over.
	for attempt := 0; attempt < 3; attempt++ {
		res, again, err := writeOnce(path, content, backup)
		if !again {
			return res, err
		}
	}
	return WriteResult{}, fmt.Errorf("%s keeps appearing while it is written", base)
}

func writeOnce(path string, content []byte, backup bool) (res WriteResult, again bool, err error) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	if err := CheckOutputPath(path); err != nil {
		return res, false, err
	}
	mode := fs.FileMode(0o644)
	existed := false
	if fi, err := os.Lstat(path); err == nil {
		existed = true
		mode = fi.Mode().Perm()
		old, err := os.ReadFile(path)
		if err != nil {
			return res, false, err
		}
		if bytes.Equal(old, content) {
			res.Unchanged = true
			return res, false, nil
		}
	}
	tmp, err := stageTemp(path, content, mode)
	if err != nil {
		return res, false, err
	}
	defer os.Remove(tmp) // gone after the rename; this is for the failures

	if existed {
		if backup {
			if res.Backup, res.Pruned, err = rotateBackups(path); err != nil {
				return res, false, fmt.Errorf("backing up %s: %w", base, err)
			}
		}
		if err := os.Rename(tmp, path); err != nil {
			return res, false, err
		}
		res.Replaced = true
	} else {
		// link, not rename: it fails if a file appeared meanwhile
		if err := os.Link(tmp, path); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return res, true, nil
			}
			// no hard links: an exclusive create
			f, cerr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if cerr != nil {
				if errors.Is(cerr, fs.ErrExist) {
					return res, true, nil
				}
				return res, false, cerr
			}
			_, werr := f.Write(content)
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				os.Remove(path)
				return res, false, werr
			}
		}
		res.Created = true
	}
	syncDir(dir)

	return res, false, nil
}
