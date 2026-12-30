package eepush

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/term"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/ee"
	"code.aw.net/claude/tangsible/internal/eebuild"
)

// OnConfirm, when set, is called with true while the confirmation waits for
// an answer and with false once it has one.
var OnConfirm func(asking bool)

// Run is `tangsible ee push` (args are what follows "push"); it returns the
// exit code.
func Run(args []string) int {
	opts, err := ParseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tangsible: %v\n%s\n", err, Usage)
		return 2
	}
	opts.Engine = config.EEFromSettings(config.MergedSettingsConfig()).Engine
	if opts.Engine == ee.EngineContainer {
		fmt.Fprintf(os.Stderr, "tangsible: %s\n", AppleRefusal)
		return 1
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	return push(opts, os.Stdin, interactive, os.Stdout, os.Stderr)
}

// tail keeps the last lines written to it, for the failure report and the
// hint, and passes everything on.
type tail struct {
	mu    sync.Mutex
	out   io.Writer
	lines []string
	part  string
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.part += string(p)
	for {
		i := strings.IndexByte(t.part, '\n')
		if i < 0 {
			break
		}
		if l := strings.TrimSpace(t.part[:i]); l != "" {
			t.lines = append(t.lines, l)
		}
		t.part = t.part[i+1:]
	}
	t.lines = eebuild.LastLines(t.lines, eebuild.TailLines)
	return t.out.Write(p)
}

func (t *tail) text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, "\n") + "\n" + t.part
}

func push(opts Options, stdin io.Reader, interactive bool, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "tangsible: "+format+"\n", a...)
		return 1
	}
	// The cheap refusals come before any work.
	if err := eebuild.CheckFile(opts.File); err != nil {
		return fail("%v", err)
	}
	if err := eebuild.CheckEngine(opts.Engine); err != nil {
		return fail("%v", err)
	}
	text, err := os.ReadFile(opts.File)
	if err != nil {
		return fail("%s: %v", opts.File, errors.Unwrap(err))
	}
	names, err := eebuild.Tags(text)
	if err != nil {
		return fail("%s: %v", opts.File, err)
	}
	if len(names) == 0 {
		return fail("%s names no image: set options.tags in the definition (tangsible ee init writes a commented tags stanza) and build it with tangsible ee build", opts.File)
	}

	// Every name is checked before any is pushed.
	var problems []string
	var images []Image
	var skipped []string
	for _, n := range names {
		if Local(n) {
			skipped = append(skipped, n)
			continue
		}
		if p := Problem(n); p != "" {
			problems = append(problems, p)
			continue
		}
		id, size, ok := eebuild.ImageOf(opts.Engine, n)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: no such image here; build it with tangsible ee build", n))
			continue
		}
		images = append(images, Image{Name: n, ID: id, Size: size})
	}
	if len(problems) > 0 {
		fmt.Fprintf(stderr, "tangsible: nothing was pushed:\n")
		for _, p := range problems {
			fmt.Fprintf(stderr, "  %s\n", p)
		}
		return 1
	}

	if len(images) == 0 {
		return fail("nothing to push: no name in %s has a registry (%s); put the registry into options.tags, for example registry.example.com/team/name:tag", opts.File, strings.Join(skipped, ", "))
	}
	if !opts.Yes && !interactive {
		return fail("not pushing without a confirmation, and there is no terminal to ask on: use --yes")
	}
	fmt.Fprint(stderr, Summary(images, skipped))
	if !opts.Yes {
		fmt.Fprint(stderr, "Proceed? [y/N] ")
		if OnConfirm != nil {
			OnConfirm(true)
		}
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		if OnConfirm != nil {
			OnConfirm(false)
		}
		if !Accepts(answer) {
			return fail("not pushed")
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	var done []string
	for _, im := range images {
		fmt.Fprintf(stderr, "tangsible: pushing %s ...\n", im.Name)
		digest, out, err := pushOne(ctx, opts.Engine, im.Name, stderr)
		switch {
		case ctx.Err() != nil:
			fmt.Fprintf(stderr, "tangsible: interrupted while pushing %s%s\n", im.Name, pushedList(done))
			return 130
		case err != nil:
			fmt.Fprintf(stderr, "tangsible: pushing %s failed: %v\n", im.Name, err)
			switch {
			case KeychainFailure(out):
				fmt.Fprintf(stderr, "tangsible: %s\n", KeychainHint())
			case AuthFailure(out):
				fmt.Fprintf(stderr, "tangsible: %s\n", LoginHint(opts.Engine, Registry(im.Name)))
			}
			if len(done) > 0 {
				fmt.Fprintf(stderr, "tangsible:%s\n", pushedList(done))
			}
			return 1
		}
		done = append(done, im.Name)
		if digest != "" {
			fmt.Fprintf(stdout, "Pushed %s (%s)\n", im.Name, digest)
		} else {
			fmt.Fprintf(stdout, "Pushed %s\n", im.Name)
		}
	}
	return 0
}

func pushedList(done []string) string {
	if len(done) == 0 {
		return ""
	}
	return " (already pushed: " + strings.Join(done, ", ") + ")"
}

// pushOne runs "push" of the engine ("" is podman) for name, in its own
// process group so an interrupt stops it. It returns the digest (empty when
// there is none) and the last lines of its output. podman writes the digest
// to a file; docker has no such option and says it in the last line of its
// output ("1: digest: sha256:... size: 1234").
func pushOne(ctx context.Context, engine, name string, progress io.Writer) (digest, output string, err error) {
	if engine == "" {
		engine = "podman"
	}
	if engine == ee.EngineContainer {
		return pushApple(ctx, name, progress)
	}
	args := []string{"push", name}
	digestFile := ""
	if engine != eebuild.Docker {
		f, err := os.CreateTemp("", "tangsible-ee-push-")
		if err != nil {
			return "", "", err
		}
		digestFile = f.Name()
		f.Close()
		defer os.Remove(digestFile)
		args = []string{"push", "--digestfile", digestFile, name}
	}

	t := &tail{out: progress}
	cmd := exec.CommandContext(ctx, engine, args...)
	cmd.Stdout, cmd.Stderr = t, t
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 20 * time.Second
	err = cmd.Run()
	if digestFile != "" {
		if b, rerr := os.ReadFile(digestFile); rerr == nil {
			digest = strings.TrimSpace(string(b))
		}
	} else if err == nil {
		digest = dockerDigest(t.text())
	}
	return digest, t.text(), err
}

// pushApple is pushOne for Apple's container: `container image push`, every
// variant of the image. It writes no digest; the image is pushed as its local
// index, so the digest is that index's (appleDigest), read after a
// successful push.
func pushApple(ctx context.Context, name string, progress io.Writer) (digest, output string, err error) {
	t := &tail{out: progress}
	cmd := exec.CommandContext(ctx, ee.EngineContainer, "image", "push", "--progress", "plain", name)
	cmd.Stdout, cmd.Stderr = t, t
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 20 * time.Second
	if err = cmd.Run(); err == nil {
		if out, ierr := exec.Command(ee.EngineContainer, "image", "inspect", name).Output(); ierr == nil {
			digest = appleDigest(out)
		}
	}
	return digest, t.text(), err
}

// appleDigest is the digest of the image's own index in `container image
// inspect` output ("" when there is none).
func appleDigest(inspect []byte) string {
	var images []struct {
		Configuration struct {
			Descriptor struct {
				Digest string `json:"digest"`
			} `json:"descriptor"`
		} `json:"configuration"`
	}
	if json.Unmarshal(inspect, &images) != nil || len(images) == 0 {
		return ""
	}
	return images[0].Configuration.Descriptor.Digest
}

var dockerDigestLine = regexp.MustCompile(`digest: (sha256:[0-9a-f]{64})`)

// dockerDigest is the digest in docker push's output, "" when there is none.
func dockerDigest(output string) string {
	m := dockerDigestLine.FindAllStringSubmatch(output, -1)
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1][1]
}
