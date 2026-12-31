package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

// maxImageFile is the largest file ReadImageFiles returns; a task file is
// text of a few kilobytes.
const maxImageFile = 2 << 20

// imageFilesTimeout bounds one read: a container start, the first one of a new
// image taking up to half a minute with podman's keep-id.
const imageFilesTimeout = 90 * time.Second

// imageFilesScript reads the paths on its stdin, one per line, and prints for
// each "<size>\t<path>\n" and then that many bytes, or "-1\t<path>\n" for a
// file that is not a readable regular file.
const imageFilesScript = `while IFS= read -r f; do
  if [ -f "$f" ] && [ -r "$f" ]; then
    printf '%s\t%s\n' "$(wc -c < "$f")" "$f"
    cat -- "$f"
  else
    printf -- '-1\t%s\n' "$f"
  fi
done`

// ReadImageFiles reads files out of the active execution environment's image
// with one throw-away container: what a task or role that exists only in the
// image is made of (a collection installed there), which the host does not
// have. Files that are missing, no regular files, over maxImageFile or whose
// name has a line break are left out of the result; an error comes with
// whatever was read before it. It is for display: the result is never
// written anywhere.
func ReadImageFiles(ctx context.Context, paths []string) (map[string][]byte, error) {
	if ExecutionEnvironment() == nil {
		return nil, errors.New("no execution environment to read from")
	}
	var names []string
	for _, p := range paths {
		if p != "" && !strings.ContainsAny(p, "\n\r") {
			names = append(names, p)
		}
	}
	if len(names) == 0 {
		return map[string][]byte{}, nil
	}
	// The names go in on stdin: an argument that looks like an absolute host
	// path would be translated, or warned about, by the container builder.
	cmd, err := NewToolCommand("sh", []string{"-c", imageFilesScript}, ToolOptions{NoHosts: true})
	if err != nil {
		return nil, err
	}
	cmd.Stdin = strings.NewReader(strings.Join(names, "\n") + "\n")
	ctx, cancel := context.WithTimeout(ctx, imageFilesTimeout)
	defer cancel()
	out, runErr := OutputContext(ctx, cmd, 5*time.Second)
	files, perr := parseImageFiles(bytes.NewReader(out))
	if runErr != nil {
		return files, runErr
	}
	return files, perr
}

// parseImageFiles reads imageFilesScript's output.
func parseImageFiles(r io.Reader) (map[string][]byte, error) {
	files := map[string][]byte{}
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if err == io.EOF && line == "" {
			return files, nil
		}
		if err != nil {
			return files, err
		}
		size, path, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		n, nerr := strconv.Atoi(strings.TrimSpace(size))
		if !ok || nerr != nil {
			return files, errors.New("unexpected output reading files from the image")
		}
		if n < 0 {
			continue
		}
		if n > maxImageFile {
			if _, err := io.CopyN(io.Discard, br, int64(n)); err != nil {
				return files, err
			}
			continue
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(br, data); err != nil {
			return files, err
		}
		files[path] = data
	}
}
