package eebuild

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseStep(t *testing.T) {
	for _, c := range []struct {
		line     string
		want     Step
		wantText string
		ok       bool
	}{
		{"[2/4] STEP 11/13: RUN mkdir -p /usr/share/ansible", Step{2, 4, 11, 13}, "RUN mkdir -p /usr/share/ansible", true},
		{"\x1b[1m[1/4] STEP 1/12: FROM base AS base\x1b[0m", Step{1, 4, 1, 12}, "FROM base AS base", true},
		{"STEP 3/13: WORKDIR /build", Step{0, 0, 3, 13}, "WORKDIR /build", true},
		{"[4/4] STEP 22/22: COMMIT x", Step{4, 4, 22, 22}, "COMMIT x", true},
		{"  [3/4] STEP 2/13: ENV A=1  ", Step{3, 4, 2, 13}, "ENV A=1", true},
		{"[0/0] STEP 1/1: X", Step{}, "", false},
		{"[2/4] STEP 0/13: X", Step{}, "", false},
		{"+ echo STEP 1/2: not a marker", Step{}, "", false},
		{"Collecting jmespath", Step{}, "", false},
		{"", Step{}, "", false},
	} {
		got, text, ok := ParseStep(c.line)
		if ok != c.ok || got != c.want || text != c.wantText {
			t.Errorf("ParseStep(%q) = %+v, %q, %v; want %+v, %q, %v", c.line, got, text, ok, c.want, c.wantText, c.ok)
		}
	}
}

// buildExcerpt is from a real `ansible-builder build -v 3` log (stages do not
// run in order; set -x lines and bare layer ids are noise).
const buildExcerpt = `[1/4] STEP 12/12: RUN /output/scripts/pip_install $PYCMD
+ PYCMD=/usr/bin/python3
Requirement already satisfied: pip in /usr/local/lib/python3.14/site-packages (26.0.1)
--> 166933a0c7a6
[3/4] STEP 1/13: FROM a9132481bcab AS builder
[2/4] STEP 13/13: RUN ANSIBLE_GALAXY_DISABLE_GPG_VERIFY=1 ansible-galaxy collection install
Starting galaxy collection install process
--> 6eeb1df65e8a
`

func TestTracker(t *testing.T) {
	var tr Tracker
	if got := tr.Format(5*time.Second, 80); got != "building  5s" {
		t.Errorf("before the first marker only the time: %q", got)
	}
	for _, l := range strings.Split(buildExcerpt, "\n") {
		tr.Feed(l)
	}
	// (11/12 + 0/13 + 12/13 of three of four stages seen, over four: 45%); the
	// bar takes what is left of the 80 columns up to 60 cells
	want := "building  1m12s  " + bar(0.45994, 57) + "  45%"
	if got := tr.Format(72*time.Second, 80); got != want || len([]rune(got)) != 79 {
		t.Errorf("got %q (%d columns), want %q", got, len([]rune(got)), want)
	}
	if got := tr.Format(72*time.Second, 200); !strings.HasPrefix(got, "building  1m12s  "+bar(0.45994, 60)+"  45%") || strings.Count(got, "░")+strings.Count(got, "█") != 60 {
		t.Errorf("at most %d cells: %q", maxBar, got)
	}
	// colours and a progress bar's own redrawing change nothing
	tr.Feed("\x1b[32mCopying blob sha256:abc\x1b[0m")
	if got := tr.Format(time.Hour+2*time.Minute+3*time.Second, 200); !strings.HasPrefix(got, "building  1h2m3s") {
		t.Errorf("got %q", got)
	}
}

func TestFormatWidth(t *testing.T) {
	tr := feed("[2/4] STEP 11/13: RUN something long that does not fit")
	for _, width := range []int{200, 120, 80, 40, 30, 22, 12} {
		got := tr.Format(72*time.Second, width)
		if n := len([]rune(got)); n > width-1 {
			t.Errorf("width %d: %d columns: %q", width, n, got)
		}
		if !strings.HasPrefix(got, "building  1m12s") && width > 22 {
			t.Errorf("width %d: %q", width, got)
		}
	}
	// the bar is worth drawing from minBar cells on: "building  1m12s" and its
	// two spaces, the bar, a space, the percentage (4), and one column left free
	const fixed = 17 + 1 + 4 + 1
	if got := tr.Format(72*time.Second, fixed+minBar-1); got != "building  1m12s   19%" {
		t.Errorf("one cell short of minBar: %q", got)
	}
	if got := tr.Format(72*time.Second, fixed+minBar); got != "building  1m12s  "+bar(10.0/13/4, minBar)+"  19%" {
		t.Errorf("minBar: %q", got)
	}
	if got := tr.Format(time.Second, 1); got != "" {
		t.Errorf("width 1: %q", got)
	}
}

func feed(lines ...string) *Tracker {
	var tr Tracker
	for _, l := range lines {
		tr.Feed(l)
	}
	return &tr
}

func TestFraction(t *testing.T) {
	if _, ok := feed("Copying blob sha256:abc").Fraction(); ok {
		t.Error("no fraction before the first marker")
	}
	for name, c := range map[string]struct {
		lines []string
		want  float64
	}{
		"no stage":          {[]string{"STEP 3/10: RUN x"}, 0.2},
		"first step":        {[]string{"[1/4] STEP 1/12: FROM x"}, 0},
		"one stage of four": {[]string{"[1/4] STEP 11/11: RUN x"}, 10.0 / 11 / 4},
		"stages in order":   {[]string{"[1/2] STEP 5/5: X", "[2/2] STEP 3/4: Y"}, (4.0/5 + 2.0/4) / 2},
		"out of order":      {[]string{"[1/4] STEP 12/12: X", "[3/4] STEP 1/13: Y", "[2/4] STEP 13/13: Z"}, (11.0/12 + 12.0/13) / 4},
		"never backwards":   {[]string{"[2/2] STEP 9/10: X", "[2/2] STEP 2/10: late echo"}, 8.0 / 10 / 2},
		"ended, all stages": {[]string{"[1/2] STEP 2/2: X", "[2/2] STEP 2/2: Y"}, 0.5},
	} {
		got, ok := feed(c.lines...).Fraction()
		if !ok || got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("%s: %v %v, want %v", name, got, ok, c.want)
		}
	}
	// the bar can only grow as markers arrive, whatever their order
	var tr Tracker
	last := 0.0
	for _, l := range []string{"[3/4] STEP 4/13: A", "[1/4] STEP 12/12: B", "[2/4] STEP 3/13: C", "[4/4] STEP 2/21: D", "[2/4] STEP 13/13: E", "[4/4] STEP 21/21: F"} {
		tr.Feed(l)
		if f, _ := tr.Fraction(); f < last {
			t.Fatalf("%q: %v after %v", l, f, last)
		} else {
			last = f
		}
	}
}

func TestBar(t *testing.T) {
	for f, want := range map[float64]string{0: "░░░░░░░░░░", 0.04: "░░░░░░░░░░", 0.5: "█████░░░░░", 0.99: "█████████░", 1: "██████████"} {
		if got := bar(f, 10); got != want {
			t.Errorf("bar(%v) = %q, want %q", f, got, want)
		}
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestProgressWriter(t *testing.T) {
	var out lockedBuffer
	p := NewProgress(&out, func() int { return 100 })
	// chunks that cut lines (and a marker) in two, and a \r-rewritten line
	for _, chunk := range []string{"[1/4] STE", "P 2/12: ARG X\nCopying blob sha256:1\rCopying blob sha256:2\rCopying", " blob sha256:3\n"} {
		if n, err := p.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	p.Close()
	p.Close() // idempotent
	s := out.String()
	if !strings.Contains(s, "\r") || !strings.Contains(s, "  2%") {
		t.Errorf("no status line drawn (1/12 of one stage of four is 2%%): %q", s)
	}
	if !strings.HasSuffix(s, "\r\x1b[K") {
		t.Errorf("the line is not erased at the end: %q", s)
	}
	// the marker arrived in two chunks and was drawn once it was whole
	if strings.Contains(s, "  0%") {
		t.Errorf("a partial marker was drawn: %q", s)
	}
	if f, _ := p.t.Fraction(); f < 0.0208 || f > 0.0209 {
		t.Errorf("fraction = %v", f)
	}
}

func TestOutputShowOutputAndPlain(t *testing.T) {
	var log, errOut bytes.Buffer
	w, stop := Output(&log, &errOut, true)
	w.Write([]byte("line one\n"))
	stop()
	if log.String() != "line one\n" || errOut.String() != "line one\n" {
		t.Errorf("show-output: log %q, stderr %q", log.String(), errOut.String())
	}
	// not a terminal: the log only, nothing drawn
	log.Reset()
	errOut.Reset()
	w, stop = Output(&log, &errOut, false)
	w.Write([]byte("[1/4] STEP 1/2: X\n"))
	stop()
	if log.String() != "[1/4] STEP 1/2: X\n" || errOut.Len() != 0 {
		t.Errorf("plain: log %q, stderr %q", log.String(), errOut.String())
	}
}

func TestParseDockerStep(t *testing.T) {
	for _, c := range []struct {
		line, stage string
		step, steps int
		text        string
		ok          bool
	}{
		{"#8 [base 4/5] RUN /usr/bin/dnf install python3 -y", "base", 4, 5, "RUN /usr/bin/dnf install python3 -y", true},
		{"#19 [final 8/9] RUN echo spike-final-step", "final", 8, 9, "RUN echo spike-final-step", true},
		{"#5 [2/3] COPY a b", "", 2, 3, "COPY a b", true},
		{"\x1b[1m#7 [builder 3/6] COPY x /y\x1b[0m", "builder", 3, 6, "COPY x /y", true},
		{"#1 [internal] load build definition from Dockerfile", "", 0, 0, "", false},
		{"#8 0.130 Updating and loading repositories:", "", 0, 0, "", false},
		{"#8 DONE 0.1s", "", 0, 0, "", false},
		{"[2/4] STEP 11/13: RUN mkdir", "", 0, 0, "", false},
		{"#5 [base 0/5] X", "", 0, 0, "", false},
		// Apple's container: the platform comes first and stays with the stage.
		{"#6 [linux/amd64 base 1/4] COPY _build/scripts/ /output/scripts/", "linux/amd64 base", 1, 4, "COPY _build/scripts/ /output/scripts/", true},
		{"#9 [linux/arm64/v8 builder 1/6] WORKDIR /build", "linux/arm64/v8 builder", 1, 6, "WORKDIR /build", true},
		{"#1 [resolver] fetching image...ghcr.io/x/y:1", "", 0, 0, "", false},
	} {
		stage, step, steps, text, ok := ParseDockerStep(c.line)
		if ok != c.ok || stage != c.stage || step != c.step || steps != c.steps || text != c.text {
			t.Errorf("ParseDockerStep(%q) = %q %d/%d %q %v", c.line, stage, step, steps, text, ok)
		}
	}
}

// From a real `ansible-builder build --container-runtime docker -v 3`: the
// stages are named, and their number is not given, so four are assumed
// (ansible-builder's Dockerfile has base, galaxy, builder and final).
func TestTrackerDocker(t *testing.T) {
	var tr Tracker
	if _, ok := tr.Fraction(); ok {
		t.Error("a fraction before any marker")
	}
	for _, l := range []string{
		"#1 [internal] load build definition from Dockerfile",
		"#5 [base 1/5] FROM ghcr.io/ansible-community/community-ee-base:2.21.6-1",
		"#8 [base 4/5] RUN /usr/bin/dnf install python3 -y",
		"#8 0.130 Updating and loading repositories:",
	} {
		tr.Feed(l)
	}
	f, ok := tr.Fraction()
	if !ok || f <= 0 || f >= 0.25 {
		t.Errorf("only the base stage, 3 of 5 steps done: %v %v, want below a quarter", f, ok)
	}
	for _, l := range []string{
		"#9 [base 5/5] RUN x", "#10 [galaxy 1/3] FROM base", "#11 [builder 1/4] FROM base",
		"#12 [final 1/9] FROM base", "#18 [final 8/9] RUN y", "#20 [final 9/9] RUN rm -rf /output",
	} {
		tr.Feed(l)
	}
	g, _ := tr.Fraction()
	if g <= f || g > 1 {
		t.Errorf("the bar did not move forward: %v after %v", g, f)
	}
}
