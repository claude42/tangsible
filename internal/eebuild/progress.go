package eebuild

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// Step is a marker podman prints as a build step starts:
// "[2/4] STEP 11/13: RUN ...". Stage is 0 where the marker has no stage
// (older podman prints "STEP 3/13: ..."). A stage's step count is printed only
// when that stage starts and the stages do not run in order (independent ones
// run side by side), so the total number of steps is not known up front: the
// bar (Tracker.Fraction) gives every stage an equal share instead.
type Step struct {
	Stage, Stages int
	Step, Steps   int
}

var (
	stepMarker = regexp.MustCompile(`^(?:\[(\d+)/(\d+)\] )?STEP (\d+)/(\d+): ?(.*)$`)
	// dockerMarker is BuildKit's plain-progress line as a step starts:
	// "#19 [final 8/9] RUN ...", or "#5 [2/3] COPY ..." for an unnamed stage.
	// The stage may follow a platform (Apple's container: "[linux/amd64
	// base 1/4]"); it is kept with the stage, so each platform's stages
	// count separately.
	dockerMarker = regexp.MustCompile(`^#\d+ \[((?:[a-z0-9]+/[a-z0-9]+(?:/[a-z0-9]+)? )?[^\s\]]+ )?(\d+)/(\d+)\] (.*)$`)
	ansiEscape   = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")
)

// ParseStep reads a step marker from line (colours are ignored); text is what
// the step does ("RUN mkdir ...").
func ParseStep(line string) (s Step, text string, ok bool) {
	m := stepMarker.FindStringSubmatch(strings.TrimSpace(ansiEscape.ReplaceAllString(line, "")))
	if m == nil {
		return Step{}, "", false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	s = Step{Stage: n(1), Stages: n(2), Step: n(3), Steps: n(4)}
	if s.Step == 0 || s.Steps == 0 || (m[1] != "" && (s.Stage == 0 || s.Stages == 0)) {
		return Step{}, "", false
	}
	return s, m[5], true
}

// ParseDockerStep reads BuildKit's marker from line: the stage's name ("" for
// an unnamed one), the step and the stage's number of steps, and what the step
// does. Unlike podman's, the marker names the stage but not how many there are.
func ParseDockerStep(line string) (stage string, step, steps int, text string, ok bool) {
	m := dockerMarker.FindStringSubmatch(strings.TrimSpace(ansiEscape.ReplaceAllString(line, "")))
	if m == nil {
		return "", 0, 0, "", false
	}
	step, _ = strconv.Atoi(m[2])
	steps, _ = strconv.Atoi(m[3])
	if step == 0 || steps == 0 {
		return "", 0, 0, "", false
	}
	return strings.TrimSpace(m[1]), step, steps, m[4], true
}

// dockerStages is how many stages ansible-builder's Dockerfile has (base,
// galaxy, builder, final): BuildKit does not say, and the last stage starts late.
const dockerStages = 4

// Tracker follows a build's output: how far each stage has come, from the
// step markers; every other line is ignored.
type Tracker struct {
	hasStep bool
	stages  int             // how many there are, from the markers
	best    map[int]float64 // per stage: the most steps it was seen to have finished, as a fraction of its own
	named   map[string]int  // docker: the stages seen, by name, numbered from 1
}

// Feed takes one line of output (without its line end).
func (t *Tracker) Feed(line string) {
	s, _, ok := ParseStep(line)
	if !ok {
		name, step, steps, _, dok := ParseDockerStep(line)
		if !dok {
			return
		}
		if t.named == nil {
			t.named = map[string]int{}
		}
		if _, seen := t.named[name]; !seen {
			t.named[name] = len(t.named) + 1
		}
		s = Step{Stage: t.named[name], Stages: max(len(t.named), dockerStages), Step: step, Steps: steps}
	}
	t.hasStep = true
	t.stages = max(t.stages, s.Stages, 1)
	if t.best == nil {
		t.best = map[int]float64{}
	}
	// A step is shown as it starts: the ones before it are done.
	t.best[s.Stage] = max(t.best[s.Stage], float64(s.Step-1)/float64(s.Steps))
}

// Fraction is how far the build has come, 0 to 1, and false before the first
// step marker. Every stage counts the same, whatever its number of steps (they
// are not known until a stage starts), and each is as far as it was ever seen
// to be, so the stages running out of order or side by side never move the
// bar backwards. A stage that podman skips never moves, so such a build ends
// short of full; it is an estimate, not a measurement.
func (t *Tracker) Fraction() (float64, bool) {
	if !t.hasStep {
		return 0, false
	}
	sum := 0.0
	for _, f := range t.best {
		sum += f
	}
	return min(sum/float64(t.stages), 1), true
}

// maxBar is the widest the bar gets, however wide the terminal is.
const maxBar = 60

// minBar is the narrowest it is worth drawing; below it the percentage stands
// alone.
const minBar = 10

// bar draws f (0 to 1) in cells characters: "██████░░░░".
func bar(f float64, cells int) string {
	full := min(max(int(f*float64(cells)), 0), cells)
	return strings.Repeat("█", full) + strings.Repeat("░", cells-full)
}

// Format is the status line for a build that has run for elapsed, at most
// width columns wide (one less, so the terminal never wraps it; a wrapped line
// cannot be redrawn): "building  1m12s  ████████████░░░░░░░░░░░░░░░░ 41%".
// The bar takes the width that is left, up to maxBar cells; the percentage has
// a fixed width so the bar does not jitter. The time keeps ticking, which is
// the sign of life. Before the first step marker there is only the time.
func (t *Tracker) Format(elapsed time.Duration, width int) string {
	line := "building  " + elapsed.Round(time.Second).String()
	if f, ok := t.Fraction(); ok {
		pct := fmt.Sprintf("%3d%%", int(f*100))
		line += "  "
		if n := min(width-1-len([]rune(line))-1-len(pct), maxBar); n >= minBar {
			line += bar(f, n) + " "
		}
		line += pct
	}
	return truncate(line, width-1)
}

// truncate cuts s to at most n display columns (runes), ending in an ellipsis
// when it had to cut.
func truncate(s string, n int) string {
	r := []rune(s)
	switch {
	case n <= 0:
		return ""
	case len(r) <= n:
		return s
	case n == 1:
		return "…"
	}
	return string(r[:n-1]) + "…"
}

// Progress is the status line: an io.Writer for the build's output that keeps
// a Tracker and redraws one line on out - once a second and on each new step
// marker - until Close erases it. Writes never fail.
type Progress struct {
	out   io.Writer
	width func() int
	start time.Time

	mu      sync.Mutex
	t       Tracker
	partial []byte
	closed  bool

	stop chan struct{}
	done chan struct{}
}

// NewProgress starts the status line on out; width reports the terminal's
// width when asked.
func NewProgress(out io.Writer, width func() int) *Progress {
	p := &Progress{out: out, width: width, start: time.Now(), stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-tick.C:
				p.mu.Lock()
				p.drawLocked()
				p.mu.Unlock()
			}
		}
	}()
	return p
}

// Write splits what it is given into lines on "\n" and "\r" (a progress bar
// that rewrites itself is its latest state), keeping a partial line until its
// end arrives.
func (p *Progress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	before, _ := p.t.Fraction()
	data := append(p.partial, b...)
	start := 0
	for i, c := range data {
		if c == '\n' || c == '\r' {
			p.t.Feed(string(data[start:i]))
			start = i + 1
		}
	}
	p.partial = append([]byte(nil), data[start:]...)
	if after, _ := p.t.Fraction(); after != before {
		p.drawLocked()
	}
	return len(b), nil
}

func (p *Progress) drawLocked() {
	if p.closed {
		return
	}
	fmt.Fprintf(p.out, "\r%s\x1b[K", p.t.Format(time.Since(p.start), p.width()))
}

// Close stops the redraws and erases the line.
func (p *Progress) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.mu.Unlock()
	close(p.stop)
	<-p.done
	fmt.Fprint(p.out, "\r\x1b[K")
}

// terminalWidth is the width of the terminal behind f, else $COLUMNS, else 80.
func terminalWidth(f *os.File) func() int {
	return func() int {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
			return w
		}
		if w, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && w > 0 {
			return w
		}
		return 80
	}
}

// Output is where a build's output goes besides the log file: the status line
// on a terminal, the complete output with showOutput (terminal or not), or
// nothing. The returned writer is the one to give Execute; stop erases the
// status line and must be called when the build has ended.
func Output(logFile io.Writer, stderr io.Writer, showOutput bool) (w io.Writer, stop func()) {
	if showOutput {
		return io.MultiWriter(logFile, stderr), func() {}
	}
	if f, ok := stderr.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		p := NewProgress(f, terminalWidth(f))
		return io.MultiWriter(logFile, p), p.Close
	}
	return logFile, func() {}
}
