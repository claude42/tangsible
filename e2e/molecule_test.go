// Copyright 2026 Klaus Wissmann
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//go:build e2e

// End-to-end tests for `tangsible test` (design-docs/Molecule.md), sharing
// e2e/rerun_test.go's tmux harness. They run real Molecule tests with the
// podman driver against testdata/molecule: needs molecule, podman and a local
// image with Python (TANGSIBLE_MOLECULE_IMAGE, default
// localhost/debian-python:13; the tests skip when it is missing).
package e2e

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// moleculeProject copies testdata/molecule/spikerole to <tmp>/roles/spikerole
// with the scenarios' image replaced by image, and returns <tmp>.
func moleculeProject(t *testing.T, image string) string {
	t.Helper()
	project := t.TempDir()
	src := filepath.Join(repoRoot(t), "testdata", "molecule", "spikerole")
	dstRoot := filepath.Join(project, "roles", "spikerole")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		dst := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if filepath.Base(path) == "molecule.yml" {
			data = []byte(strings.ReplaceAll(string(data), "localhost/debian-python:13", image))
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return project
}

// startMolecule runs `tangsible test spikerole -s <scenario>` in a tmux
// pane and returns the session and the screen once the test is over and the
// view is scrolled to the end, where endNeedle (a line of the summary) is.
func startMolecule(t *testing.T, scenario, endNeedle string) (*tmuxSession, string) {
	s, screen, _, _ := startMoleculeIn(t, scenario, endNeedle)
	return s, screen
}

// startMoleculeIn is startMolecule that also returns the project directory
// the test ran in and the tangsible binary.
func startMoleculeIn(t *testing.T, scenario, endNeedle string) (s *tmuxSession, screen, project, bin string) {
	t.Helper()
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin = buildE2EBinary(t)
	project = moleculeProject(t, image)
	s = startTmuxSession(t)
	s.send(fmt.Sprintf("%s cd %s && %s test spikerole -s %s", sameEnvAsTest(), shellQuote(project), shellQuote(bin), scenario), "Enter")
	s.waitFor("Test ", 240*time.Second)
	// The whole tree is on screen, the summary below it: scroll to the end.
	s.send("End")
	return s, s.waitFor(endNeedle, 30*time.Second), project, bin
}

// sameEnvAsTest is a shell prefix that gives the pane the variables podman and
// molecule read as this process has them: a tmux server started elsewhere keeps
// its own (a different XDG_DATA_HOME hides the images, say).
func sameEnvAsTest() string {
	var b strings.Builder
	for _, name := range []string{"HOME", "PATH", "XDG_RUNTIME_DIR", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "DBUS_SESSION_BUS_ADDRESS"} {
		if v, ok := os.LookupEnv(name); ok {
			fmt.Fprintf(&b, "export %s=%s; ", name, shellQuote(v))
		} else {
			fmt.Fprintf(&b, "unset %s; ", name)
		}
	}
	return b.String()
}

// A failing assert: the finished test shows the test results by default
// (the filter dialog's T toggles them off); the summary names the failed stage
// and counts the checks per host, without localhost.
func TestE2E_Molecule_AssertFailure(t *testing.T) {
	s, screen := startMolecule(t, "assertfail", "Ran 2 checks")
	for _, want := range []string{
		"Filter: Tests", "verify · Verify", "First assert passes", "Content is wrong", "content should have been world",
		"Test failed", "Ran 2 checks on 1 host", "✗ verify", "1 task failed",
		"instance-assertfail : ok=1  skipped=0  failed=1",
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	for _, unwanted := range []string{"create · Create", "converge · Converge", "Not reached", "changed=", "unreachable="} {
		if strings.Contains(screen, unwanted) {
			t.Errorf("the finished test shows %q:\n%s", unwanted, screen)
		}
	}
	if lineStartingWith(screen, "localhost") != "" {
		t.Errorf("the summary lists localhost:\n%s", screen)
	}

	s.send("f")
	s.waitFor("T - Show test results (on/off)", 5*time.Second)
	s.send("T")
	s.waitFor("Filter: All", 5*time.Second)
	s.send("Home")
	all := s.waitFor("create · Create", 5*time.Second)
	for _, want := range []string{"destroy · Destroy", "create · Create"} {
		if !strings.Contains(all, want) {
			t.Errorf("with the filter off the tree lacks %q:\n%s", want, all)
		}
	}
	s.send("q")
}

// lineStartingWith returns the first line of text that begins with prefix
// (leading blanks ignored), or "".
func lineStartingWith(text, prefix string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), prefix) {
			return l
		}
	}
	return ""
}

// A task that changes in the second converge: the idempotence stage fails
// without any failed task.
func TestE2E_Molecule_IdempotenceFailure(t *testing.T) {
	s, screen := startMolecule(t, "idem", "1 task changed")
	for _, want := range []string{"idempotence · Converge", "Not idempotent command", "✗ idempotence", "1 task changed", "✓ converge"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	s.send("q")
}

// A passing test: every stage is marked, and quitting ends tangsible without
// printing Molecule's output to the terminal.
func TestE2E_Molecule_Passes(t *testing.T) {
	s, screen := startMolecule(t, "default", "Ran 3 checks")
	for _, want := range []string{"Test completed successfully", "✓ verify", "instance : ok=3  skipped=0  failed=0"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "✗") {
		t.Errorf("a passing test shows a failed stage:\n%s", screen)
	}
	s.send("q")
	s.waitForAbsence("Test completed successfully", 10*time.Second)
	left := s.capture()
	for _, unwanted := range []string{"INFO ", "WARNING ", "scenario test matrix", "PLAY ["} {
		if strings.Contains(left, unwanted) {
			t.Errorf("quitting prints Molecule's output (%q) to the terminal:\n%s", unwanted, left)
		}
	}
}

// r runs the test again in the same session; both runs are in the history,
// and revisit opens a saved test run.
func TestE2E_Molecule_RerunAndRevisit(t *testing.T) {
	s, first, project, bin := startMoleculeIn(t, "default", "Ran 3 checks")

	// A test has no r: it is not offered, and the key does nothing.
	if strings.Contains(first, "r: re-run") {
		t.Errorf("a finished test offers r:\n%s", first)
	}
	s.send("r")
	time.Sleep(time.Second)
	if now := s.capture(); strings.Contains(now, "create") && !strings.Contains(now, "Test completed successfully") {
		t.Errorf("r started the test again:\n%s", now)
	}
	s.send("q")

	// Started again from the command line, it is a second run of the same test.
	s.send(fmt.Sprintf("%s cd %s && %s test spikerole -s default", sameEnvAsTest(), shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("Test ", 240*time.Second)
	s.send("End")
	again := s.waitFor("Ran 3 checks", 240*time.Second)
	if !strings.Contains(again, "Filter: Tests") {
		t.Errorf("the second run does not end on the test results:\n%s", again)
	}
	s.send("q")

	state, err := os.ReadFile(filepath.Join(project, ".tangsible", "state.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(state)
	if !strings.Contains(text, "test = ") || strings.Count(text, "run_id = ") != 2 {
		t.Errorf("state.toml lacks the test with its two runs:\n%s", text)
	}
	if strings.Contains(text, "role = ") || strings.Contains(text, "playbook = ") {
		t.Errorf("a test run is recorded as a playbook or a role:\n%s", text)
	}

	s.send(fmt.Sprintf("%s revisit", shellQuote(bin)), "Enter")
	list := s.waitFor("tangsible test spikerole", 20*time.Second)
	if n := strings.Count(list, "tangsible test spikerole"); n != 2 {
		t.Errorf("revisit lists %d test runs, want 2:\n%s", n, list)
	}
	s.send("Enter")
	opened := s.waitFor("Ran 3 checks", 20*time.Second)
	for _, want := range []string{"Filter: Tests", "verify · Verify", "instance : ok=3  skipped=0  failed=0"} {
		if !strings.Contains(opened, want) {
			t.Errorf("the revisited run lacks %q:\n%s", want, opened)
		}
	}
	s.send("q")
}

// A test over all roles: roles without tests are listed, every scenario is a
// row with its result, the checks below it, and the summary is a table.
func TestE2E_Molecule_AllRoles(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	for _, sc := range []string{"assertfail", "convergefail"} {
		if err := os.RemoveAll(filepath.Join(project, "roles", "spikerole", "molecule", sc)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(project, "roles", "plain", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("%s cd %s && %s test", sameEnvAsTest(), shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("Test ", 240*time.Second)
	s.send("End")
	screen := s.waitFor("2 scenarios: 1 passed, 1 failed", 240*time.Second)
	if strings.Contains(screen, "r: re-run") {
		t.Errorf("a test over all roles offers a re-run:\n%s", screen)
	}
	for _, want := range []string{
		"✓ spikerole / default  3 checks",
		"✗ spikerole / idem  failed in idempotence",
		"1 role with no tests",
		"Showing only test results",
		"\n✓ spikerole / default\n",
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "plain") {
		t.Errorf("the role without tests is shown with the test filter on:\n%s", screen)
	}
	if strings.Contains(screen, "converge") && strings.Contains(screen, "create") {
		t.Errorf("the stages are in the tree:\n%s", screen)
	}
	// Filter off: the role without tests is listed, in the tree and the matrix.
	s.send("f")
	s.waitFor("T - Show test results (on/off)", 5*time.Second)
	s.send("T")
	s.waitFor("Filter: All", 5*time.Second)
	s.send("End")
	screen = s.waitFor("  plain  no tests", 5*time.Second)
	if strings.Contains(screen, "Showing only test results") {
		t.Errorf("the filter note stays with the filter off:\n%s", screen)
	}
	s.send("Home")
	s.waitFor("  plain  no tests", 5*time.Second)
	s.send("q")
	s.waitForAbsence("2 scenarios", 10*time.Second)
}

// Plain output, with stdout not a terminal: no TUI, a line per check and
// scenario, the summary, and exit status 1 for a failed scenario.
func TestE2E_Molecule_Plain(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	for _, sc := range []string{"convergefail", "idem", "default"} {
		if err := os.RemoveAll(filepath.Join(project, "roles", "spikerole", "molecule", sc)); err != nil {
			t.Fatal(err)
		}
	}
	report := filepath.Join(t.TempDir(), "out", "junit.xml")
	cmd := exec.Command(bin, "test", "--junit", report)
	cmd.Dir = project
	out, err := cmd.Output() // stdout is a pipe
	exit := 0
	if ee, ok := err.(*exec.ExitError); ok {
		exit = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{
		"spikerole / assertfail\n",
		"  ✓ First assert passes",
		"  ✗ Content is wrong",
		"✗ spikerole / assertfail  1 of 2 checks failed",
		"Summary\n=======",
		"1 scenario: 0 passed, 1 failed.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if exit != 1 {
		t.Errorf("exit status %d, want 1:\n%s", exit, got)
	}
	if strings.Contains(got, "\x1b[") {
		t.Errorf("escape sequences in plain output:\n%s", got)
	}
	xmlText, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<testsuite name="spikerole / assertfail" tests="2" failures="1"`,
		`<testcase name="First assert passes [instance-assertfail]"`,
		`<failure message="content should have been world" type="AssertionError">`,
	} {
		if !strings.Contains(string(xmlText), want) {
			t.Errorf("JUnit report lacks %q:\n%s", want, xmlText)
		}
	}
}

// `t` in the role file view tests the role on the terminal and comes back to
// the files when the test's own screen is left.
func TestE2E_Molecule_RoleShortcut(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	for _, sc := range []string{"assertfail", "convergefail", "idem"} {
		if err := os.RemoveAll(filepath.Join(project, "roles", "spikerole", "molecule", sc)); err != nil {
			t.Fatal(err)
		}
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role spikerole -i localhost, -c local", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	bar := s.waitFor("t: test steps", 30*time.Second)
	if !strings.Contains(bar, "spikerole/tasks/main.yml") {
		t.Fatalf("not the role's files:\n%s", bar)
	}
	s.send("T")
	s.waitFor("checks", 240*time.Second)
	s.send("q") // out of the test
	back := s.waitFor("spikerole/tasks/main.yml", 30*time.Second)
	if !strings.Contains(back, "Role: spikerole") {
		t.Errorf("not back in the role's files:\n%s", back)
	}
	s.send("q")
}

// `t` in the role file view opens the step dialog: the scenario field
// completes, a hotkey runs one step, and the instance stays between steps.
func TestE2E_Molecule_RoleStepDialog(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	t.Cleanup(func() { _ = exec.Command("podman", "rm", "-f", "instance").Run() })
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role spikerole -i localhost, -c local", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("t: test steps", 30*time.Second)

	s.send("t")
	dlg := s.waitFor("Test the role", 5*time.Second)
	for _, want := range []string{"converge", "idempotence", "Scenario:"} {
		if !strings.Contains(dlg, want) {
			t.Errorf("dialog lacks %q:\n%s", want, dlg)
		}
	}
	if strings.Contains(dlg, "Scenario:   default") {
		t.Errorf("the scenario field starts empty:\n%s", dlg)
	}
	if strings.Contains(dlg, "Platform:") {
		t.Errorf("a role with one platform has no platform field:\n%s", dlg)
	}
	// The scenario field completes the role's scenarios; Shift-Tab from the
	// first step goes round to it.
	s.send("BTab")
	s.send("a")
	s.waitFor("assertfail", 5*time.Second)
	s.send("C-u")
	if list := s.waitFor("default", 5*time.Second); !strings.Contains(list, "assertfail") {
		t.Errorf("no completion list:\n%s", list)
	}
	s.send("Escape")                   // the list
	time.Sleep(500 * time.Millisecond) // else tcell reads Escape + Enter as Alt-Enter
	s.send("Enter")                    // back to the steps; an empty scenario is the default one for a step

	s.send("c")
	done := s.waitFor("Completed", 240*time.Second)
	if !strings.Contains(done, "Test: spikerole (default) · converge") || !strings.Contains(done, "Filter: All") {
		t.Errorf("converge is not shown as a step:\n%s", done)
	}
	if !strings.Contains(done, "t: steps") {
		t.Errorf("the bottom bar does not offer t:\n%s", done)
	}
	// t in the finished step opens the dialog for the next one, no q between.
	// verify finds the instance converge left.
	s.send("t")
	s.waitFor("Test the role", 10*time.Second)
	s.send("v")
	if v := s.waitFor("3 checks", 240*time.Second); !strings.Contains(v, "Test: spikerole (default) · verify") {
		t.Errorf("verify is not shown as a step:\n%s", v)
	}
	s.send("t")
	s.waitFor("Test the role", 10*time.Second)
	s.send("d")
	s.waitFor("Completed", 240*time.Second)
	s.send("q")
	s.waitFor("spikerole/tasks/main.yml", 30*time.Second)

	// A step that sends no event keeps its screen, says how it ended, and q
	// comes back to the files.
	s.send("t")
	s.waitFor("Test the role", 5*time.Second)
	s.send("s")
	s.waitFor("Test completed successfully", 120*time.Second)
	s.send("q")
	s.waitFor("spikerole/tasks/main.yml", 30*time.Second)
	if out, _ := exec.Command("podman", "ps", "-a", "--format", "{{.Names}}").Output(); strings.Contains("\n"+string(out), "\ninstance\n") {
		t.Errorf("destroy left the instance:\n%s", out)
	}
	s.send("q")
}

// `c` in the role file view logs in to an instance: nothing is running at
// first, then the only created instance is used without asking, the shell runs
// on the terminal, and the role view is back when it ends.
func TestE2E_Molecule_RoleLogin(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	// Molecule keeps what it created between runs: a test that stopped half way
	// would leave the default scenario "created" for the next one.
	destroy := func() {
		cmd := exec.Command("molecule", "destroy", "-s", "default")
		cmd.Dir = filepath.Join(project, "roles", "spikerole")
		_ = cmd.Run()
		_ = exec.Command("podman", "rm", "-f", "instance").Run()
	}
	destroy()
	t.Cleanup(destroy)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role spikerole -i localhost, -c local", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("c: connect", 30*time.Second)

	// Nothing created yet: the dialog lists the instances and says so.
	s.send("c")
	dlg := s.waitFor("no instance running", 30*time.Second)
	for _, want := range []string{"Log in to an instance", "default / instance", "not created"} {
		if !strings.Contains(dlg, want) {
			t.Errorf("dialog lacks %q:\n%s", want, dlg)
		}
	}
	s.send("Escape")
	time.Sleep(500 * time.Millisecond) // else tcell reads Escape + t as Alt-t

	// Create the instance (the step dialog's r), come back, log in.
	s.send("t")
	s.waitFor("Test the role", 5*time.Second)
	s.send("r")
	s.waitFor("Completed", 240*time.Second)
	// c in the finished test goes straight to the login, without a q first.
	s.waitFor("c: connect", 30*time.Second)
	s.send("c")
	s.waitFor("root@instance", 60*time.Second) // the shell of the instance
	s.send("echo login-$((6*7))", "Enter")
	if out := s.waitFor("login-42", 10*time.Second); strings.Contains(out, "Log in to an instance") {
		t.Errorf("the dialog was shown for a single instance:\n%s", out)
	}
	s.send("exit", "Enter")
	// A login that ends this fast waits for Enter: what Molecule said would
	// be wiped by the switch back.
	s.waitFor("Press Enter to go back to tangsible", 10*time.Second)
	s.send("Enter")
	if back := s.waitFor("c: connect", 30*time.Second); strings.Contains(back, "login-42") {
		t.Errorf("the shell is still on screen after exit:\n%s", back)
	}
	// The role view is alive again; leaving it asks about the instance.
	s.send("q")
	s.waitFor("Quit with instances running", 30*time.Second)
	s.send("q")
}

// A role with several platforms gets a platform field in the step dialog,
// which completes them and refuses one the scenario lacks.
func TestE2E_Molecule_RoleStepDialogPlatform(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	if err := exec.Command("podman", "image", "exists", "localhost/debian-python:13").Run(); err != nil {
		t.Skip("image localhost/debian-python:13 not available")
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, "localhost/debian-python:13")
	multi := filepath.Join(project, "roles", "spikerole", "molecule", "multi")
	if err := os.MkdirAll(multi, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"converge.yml", "verify.yml"} {
		data, err := os.ReadFile(filepath.Join(project, "roles", "spikerole", "molecule", "default", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(multi, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "---\ndriver:\n  name: podman\nplatforms:\n" +
		"  - name: tsg-alpha\n    image: localhost/debian-python:13\n    pre_build_image: true\n" +
		"  - name: tsg-beta\n    image: localhost/debian-python:13\n    pre_build_image: true\n"
	if err := os.WriteFile(filepath.Join(multi, "molecule.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("podman", "rm", "-f", "tsg-alpha", "tsg-beta").Run() })
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role spikerole -i localhost, -c local", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("t: test steps", 30*time.Second)

	s.send("t")
	if dlg := s.waitFor("Platform:", 5*time.Second); strings.Contains(dlg, "Scenario:   default") {
		t.Errorf("dialog:\n%s", dlg)
	}
	// What is typed in the scenario field is kept when the dialog is closed
	// with Esc, for the next time it opens.
	s.send("BTab")
	s.send("multi")
	s.waitFor("Scenario:   multi", 5*time.Second)
	s.send("Escape") // the dialog: the typed name is complete, no list is open
	time.Sleep(500 * time.Millisecond)
	s.send("t")
	if dlg := s.waitFor("Test the role", 5*time.Second); !strings.Contains(dlg, "Scenario:   multi") {
		t.Errorf("the scenario was not remembered:\n%s", dlg)
	}
	// The scenario multi (Shift-Tab goes round to the scenario field), then its
	// platforms are offered while typing.
	s.send("BTab")
	s.waitFor("Enter/Tab: next", 5*time.Second)
	s.send("C-u")
	s.send("multi")
	s.waitFor("Scenario:   multi", 5*time.Second)
	s.send("Tab")  // the steps
	s.send("Down") // the platform: the arrows go through the fields too
	s.waitFor("Only the test step takes one", 5*time.Second)
	s.send("b")
	s.waitFor("tsg-beta", 5*time.Second)
	s.send("C-u")
	s.send("nope")
	s.send("BTab") // the steps: the test step
	s.send("Enter")
	s.waitFor("no platform \"nope\" in multi", 5*time.Second)

	// Only the test step takes a platform: Molecule's other steps have no -p.
	s.send("Tab") // the platform field follows the test step
	s.send("C-u")
	s.send("tsg-alpha")
	s.send("Tab") // the next step
	s.send("c")
	s.waitFor("only the test step takes a platform", 5*time.Second)

	// The test runs on that platform alone.
	s.send("t")
	done := s.waitFor("Test completed successfully", 240*time.Second)
	if strings.Contains(done, "tsg-beta") {
		t.Errorf("the other platform ran too:\n%s", done)
	}
	if !strings.Contains(done, "tsg-alpha") {
		t.Errorf("the platform did not run:\n%s", done)
	}
	s.send("q")
	s.waitFor("spikerole/tasks/main.yml", 30*time.Second)
}

// The o view of a test with several scenarios opens on the scenario the cursor
// is in, without the prefix the loop puts on every line; A shows all of them,
// prefixes kept, and back.
func TestE2E_Molecule_OutputPerScenario(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	for _, sc := range []string{"assertfail", "convergefail"} {
		if err := os.RemoveAll(filepath.Join(project, "roles", "spikerole", "molecule", sc)); err != nil {
			t.Fatal(err)
		}
	}
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("%s cd %s && %s test", sameEnvAsTest(), shellQuote(project), shellQuote(bin)), "Enter")
	s.waitFor("Test ", 240*time.Second)
	s.waitFor("2 scenarios: 1 passed, 1 failed", 240*time.Second)
	s.send("Home")
	s.send("o")
	screen := s.waitFor("Output: spikerole/", 10*time.Second)
	if strings.Contains(screen, "[spikerole/") {
		t.Errorf("the prefix is not cut off:\n%s", screen)
	}
	if !strings.Contains(screen, "A: all/one scenario") {
		t.Errorf("the bottom bar does not offer A:\n%s", screen)
	}
	s.send("A")
	screen = s.waitFor("all scenarios", 10*time.Second)
	if !strings.Contains(screen, "[spikerole/") {
		t.Errorf("the combined view has no prefixes:\n%s", screen)
	}
	s.send("A")
	s.waitFor("Output: spikerole/", 10*time.Second)
	s.send("q")
	s.send("q")
	s.waitForAbsence("2 scenarios", 10*time.Second)
}

// A playbook ansible cannot parse (a module that does not exist) fails the
// syntax check, before any stage that reports a task: the report names that
// action, not the cleanup that ran after it, and carries ansible's own error
// instead of a pointer to the output.
func TestE2E_Molecule_FailureText(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	mol := filepath.Join(project, "roles", "spikerole", "molecule")
	for _, sc := range []string{"assertfail", "convergefail", "idem"} {
		if err := os.RemoveAll(filepath.Join(mol, sc)); err != nil {
			t.Fatal(err)
		}
	}
	broken := "---\n- name: Converge\n  hosts: all\n  gather_facts: false\n  tasks:\n    - name: A task with a module that does not exist\n      ansible.builtin.nosuchmodule:\n        x: 1\n"
	if err := os.WriteFile(filepath.Join(mol, "default", "converge.yml"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "test", "--plain")
	cmd.Dir = project
	cmd.Env = os.Environ()
	out, _ := cmd.CombinedOutput()
	for _, want := range []string{
		"failed in syntax",
		"couldn't resolve module/action 'ansible.builtin.nosuchmodule'",
		"converge.yml:6:7",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(string(out), "failed in destroy") || strings.Contains(string(out), "shows why") {
		t.Errorf("the report blames the cleanup or points to the output:\n%s", out)
	}
}

// Several roles named on the command line: exactly those run, in the order
// given (a role that is not named does not), and an unknown one is an error
// before anything starts.
func TestE2E_Molecule_SeveralRoles(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	first := filepath.Join(project, "roles", "spikerole")
	for _, sc := range []string{"assertfail", "convergefail", "idem"} {
		if err := os.RemoveAll(filepath.Join(first, "molecule", sc)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"second", "third"} {
		if out, err := exec.Command("cp", "-r", first, filepath.Join(project, "roles", name)).CombinedOutput(); err != nil {
			t.Fatalf("cp: %v: %s", err, out)
		}
	}
	run := func(args ...string) (string, int) {
		cmd := exec.Command(bin, append([]string{"test", "--plain"}, args...)...)
		cmd.Dir = project
		cmd.Env = os.Environ()
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}
	out, code := run("third", "spikerole")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, want := range []string{"✓ third / default", "✓ spikerole / default", "2 scenarios: 2 passed"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "second") {
		t.Errorf("a role that was not named ran:\n%s", out)
	}
	if strings.Index(out, "✓ third / default") > strings.Index(out, "✓ spikerole / default") {
		t.Errorf("the roles ran in another order than given:\n%s", out)
	}
	out, code = run("spikerole", "nonesuch")
	if code == 0 || !strings.Contains(out, `"nonesuch"`) || strings.Contains(out, "✓") {
		t.Errorf("an unknown role: exit %d, output:\n%s", code, out)
	}
}

// Molecule failing by itself (a configuration it cannot load) runs no
// ansible-playbook: the report carries Molecule's own message, not just "failed".
func TestE2E_Molecule_FailureTextOfMoleculeItself(t *testing.T) {
	requireE2ETools(t)
	if _, err := exec.LookPath("molecule"); err != nil {
		t.Skip("molecule not installed")
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, "localhost/debian-python:13")
	mol := filepath.Join(project, "roles", "spikerole", "molecule")
	for _, sc := range []string{"assertfail", "convergefail", "idem"} {
		if err := os.RemoveAll(filepath.Join(mol, sc)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mol, "default", "molecule.yml"), []byte("driver:\n  name: podman\nplatforms: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "test", "--plain")
	cmd.Dir = project
	cmd.Env = os.Environ()
	out, _ := cmd.CombinedOutput()
	for _, want := range []string{"failed in molecule", "Unable to load", "molecule.yml"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
}

// Leaving the role view with an instance running asks what to do with it:
// cancel stays, destroy removes the instance and quits.
func TestE2E_Molecule_RoleQuitWithInstances(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	destroy := func() {
		cmd := exec.Command("molecule", "destroy", "-s", "default")
		cmd.Dir = filepath.Join(project, "roles", "spikerole")
		_ = cmd.Run()
		_ = exec.Command("podman", "rm", "-f", "instance").Run()
	}
	destroy()
	t.Cleanup(destroy)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role spikerole -i localhost, -c local; echo EXIT-$?", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("c: connect", 30*time.Second)

	s.send("t")
	s.waitFor("Test the role", 5*time.Second)
	s.send("r")
	s.waitFor("Completed", 240*time.Second)
	s.send("q") // back to the files
	s.waitFor("t: test steps", 30*time.Second)

	s.send("q")
	dlg := s.waitFor("Quit with instances running", 30*time.Second)
	for _, want := range []string{"default / instance", "Quit anyway", "Destroy them and quit", "Cancel"} {
		if !strings.Contains(dlg, want) {
			t.Errorf("dialog lacks %q:\n%s", want, dlg)
		}
	}
	s.send("Escape")
	s.waitForAbsence("Quit with instances running", 10*time.Second)
	if back := s.capture(); strings.Contains(back, "EXIT-") {
		t.Errorf("cancel quit:\n%s", back)
	}
	time.Sleep(500 * time.Millisecond)
	s.send("q")
	s.waitFor("Quit with instances running", 30*time.Second)
	s.send("d")
	s.waitFor("EXIT-0", 120*time.Second)
	out, _ := exec.Command("podman", "ps", "-a", "--format", "{{.Names}}").Output()
	if strings.Contains(string(out), "instance") {
		t.Errorf("the instance is still there after destroy and quit: %s", out)
	}
}

// The verb switch (":") between the role view and a test: the role goes along
// in both directions; a test the role view started has no ":"; leaving the role
// view for another verb with an instance running asks, "test" does not.
func TestE2E_Molecule_SwitchVerb(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := moleculeProject(t, image)
	destroy := func() {
		cmd := exec.Command("molecule", "destroy", "-s", "default")
		cmd.Dir = filepath.Join(project, "roles", "spikerole")
		_ = cmd.Run()
		_ = exec.Command("podman", "rm", "-f", "instance").Run()
	}
	destroy()
	t.Cleanup(destroy)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role spikerole -i localhost, -c local; echo EXIT-$?", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	s.waitFor("c: connect", 30*time.Second)

	// Role view to test: the role is the suggestion; no instance, so no dialog.
	s.send(":")
	s.send("test")
	if p := s.waitFor(":test ", 5*time.Second); !strings.Contains(p, "spikerole") {
		t.Errorf("the suggestion lacks the role:\n%s", p)
	}
	s.send("C-u")
	s.send("test spikerole --step syntax", "Enter")
	s.waitFor("Test ", 120*time.Second)
	done := s.waitFor("Test completed successfully", 120*time.Second)
	if strings.Contains(done, "Leave with instances") {
		t.Errorf("a switch to test asked about instances:\n%s", done)
	}

	// Test to role: the single role is the suggestion.
	s.send(":")
	s.send("role")
	if p := s.waitFor(":role ", 5*time.Second); !strings.Contains(p, "spikerole") {
		t.Errorf("the suggestion lacks the role:\n%s", p)
	}
	s.send("Tab", "Enter")
	s.waitFor("c: connect", 60*time.Second)

	// A test started from the role view has no ":".
	s.send("t")
	s.waitFor("Test the role", 5*time.Second)
	s.send("r")
	s.waitFor("Completed", 240*time.Second)
	s.send(":")
	time.Sleep(time.Second)
	if now := s.capture(); strings.Contains(now, ":run") || strings.Contains(now, "Switch to") {
		t.Errorf(": opened the command line in a test of the role view:\n%s", now)
	}
	s.send("q") // back to the files; the instance is still there

	// Role view to another verb with the instance running: it asks.
	s.send(":")
	s.send("role spikerole -i localhost, -c local", "Enter")
	dlg := s.waitFor("Leave with instances running", 30*time.Second)
	for _, want := range []string{"default / instance", "Switch anyway", "Destroy them and switch", "Cancel"} {
		if !strings.Contains(dlg, want) {
			t.Errorf("dialog lacks %q:\n%s", want, dlg)
		}
	}
	s.send("Escape")
	s.waitForAbsence("Leave with instances running", 10*time.Second)
	if back := s.capture(); strings.Contains(back, "EXIT-") {
		t.Errorf("cancel left the view:\n%s", back)
	}
	time.Sleep(500 * time.Millisecond)
	s.send(":")
	s.send("role spikerole -i localhost, -c local", "Enter")
	s.waitFor("Leave with instances running", 30*time.Second)
	s.send("d")
	s.waitFor("c: connect", 120*time.Second) // the new role view
	out, _ := exec.Command("podman", "ps", "-a", "--format", "{{.Names}}").Output()
	if strings.Contains(string(out), "instance") {
		t.Errorf("the instance is still there after destroy and switch: %s", out)
	}
	s.send("q")
}

// A collection's own scenarios (extensions/molecule, run from its root) are
// found next to its roles': listed under the collection's name, run by -s, and
// named in the error when given as a role.
// collectionProject is a collection (acme.tools) whose role spikerole has no
// molecule/ directory: its one scenario, ext, lives in extensions/molecule.
func collectionProject(t *testing.T, image string) string {
	t.Helper()
	project := moleculeProject(t, image)
	role := filepath.Join(project, "roles", "spikerole")
	write := func(rel, text string) {
		p := filepath.Join(project, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write("galaxy.yml", "namespace: acme\nname: tools\nversion: 1.0.0\nreadme: README.md\nauthors:\n  - tangsible test\n")
	write("README.md", "test collection\n")
	def := filepath.Join(role, "molecule", "default")
	write("extensions/molecule/ext/molecule.yml", read(filepath.Join(def, "molecule.yml")))
	write("extensions/molecule/ext/converge.yml", strings.ReplaceAll(read(filepath.Join(def, "converge.yml")), "spike.spikerole", "acme.tools.spikerole"))
	write("extensions/molecule/ext/verify.yml", read(filepath.Join(def, "verify.yml")))
	for _, sc := range []string{"assertfail", "convergefail", "idem", "default"} {
		if err := os.RemoveAll(filepath.Join(role, "molecule", sc)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(role, "molecule")); err != nil {
		t.Fatal(err)
	}
	return project
}

func TestE2E_Molecule_CollectionScenarios(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := collectionProject(t, image)
	cleanup := func() {
		cmd := exec.Command("molecule", "destroy", "-s", "ext")
		cmd.Dir = project
		_ = cmd.Run()
		_ = exec.Command("podman", "rm", "-f", "instance").Run()
	}
	cleanup()
	t.Cleanup(cleanup)

	// Without -s: a test over all (here the collection's one scenario), a row
	// per scenario under the collection's name.
	cmd := exec.Command(bin, "test", "--plain")
	cmd.Dir = project
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("tangsible test: %v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{"acme.tools / ext\n", "✓ acme.tools / ext  3 checks", "1 scenario: 1 passed, 0 failed."} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	// With -s naming it: shown as a test of one role, without scenario rows.
	one := exec.Command(bin, "test", "--plain", "-s", "ext")
	one.Dir = project
	if out, err = one.Output(); err != nil {
		t.Fatalf("tangsible test -s ext: %v\n%s", err, out)
	}
	if got = string(out); !strings.Contains(got, "Ran 3 checks on 1 host") || strings.Contains(got, "1 scenario:") {
		t.Errorf("-s ext is not shown as a test of one:\n%s", got)
	}

	bad := exec.Command(bin, "test", "--plain", "ext")
	bad.Dir = project
	msg, _ := bad.CombinedOutput()
	if !strings.Contains(string(msg), "ext is a scenario of this collection: use -s ext") {
		t.Errorf("a collection scenario named as a role:\n%s", msg)
	}
}

// In the role view of a role whose tests are a collection's scenarios: no T,
// t needs a scenario (one named like the role is filled in), c logs in to the
// instance the step made, and leaving asks about it.
func TestE2E_Molecule_RoleViewOfACollection(t *testing.T) {
	requireE2ETools(t)
	for _, tool := range []string{"molecule", "podman"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	image := os.Getenv("TANGSIBLE_MOLECULE_IMAGE")
	if image == "" {
		image = "localhost/debian-python:13"
	}
	if err := exec.Command("podman", "image", "exists", image).Run(); err != nil {
		t.Skipf("image %s not available (set TANGSIBLE_MOLECULE_IMAGE)", image)
	}
	bin := buildE2EBinary(t)
	project := collectionProject(t, image)
	// The role is named like the scenario, which the dialog then fills in.
	if err := os.Rename(filepath.Join(project, "roles", "spikerole"), filepath.Join(project, "roles", "ext")); err != nil {
		t.Fatal(err)
	}
	conv := filepath.Join(project, "extensions", "molecule", "ext", "converge.yml")
	text, err := os.ReadFile(conv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conv, []byte(strings.ReplaceAll(string(text), "acme.tools.spikerole", "acme.tools.ext")), 0o644); err != nil {
		t.Fatal(err)
	}
	destroy := func() {
		cmd := exec.Command("molecule", "destroy", "-s", "ext")
		cmd.Dir = project
		_ = cmd.Run()
		_ = exec.Command("podman", "rm", "-f", "instance").Run()
	}
	destroy()
	t.Cleanup(destroy)
	s := startTmuxSession(t)
	s.send(fmt.Sprintf("cd %s && %s %s role ext -i localhost, -c local", shellQuote(project), e2eCallbackEnv(t), shellQuote(bin)), "Enter")
	bar := s.waitFor("c: connect", 30*time.Second)
	if strings.Contains(bar, "T: full test") {
		t.Errorf("the bar offers T:\n%s", bar)
	}
	s.send("T")
	s.waitFor("press t and pick a scenario", 5*time.Second)
	time.Sleep(500 * time.Millisecond)

	// The dialog has the scenario filled in; create the instance.
	s.send("t")
	dlg := s.waitFor("Test the role", 5*time.Second)
	if !strings.Contains(dlg, "ext") {
		t.Errorf("scenario not filled in:\n%s", dlg)
	}
	s.send("r")
	s.waitFor("Completed", 240*time.Second)
	s.waitFor("c: connect", 30*time.Second)
	s.send("c")
	s.waitFor("root@instance", 60*time.Second)
	s.send("exit", "Enter")
	s.waitFor("Press Enter to go back to tangsible", 10*time.Second)
	s.send("Enter")
	s.waitFor("c: connect", 30*time.Second)
	s.send("q")
	s.waitFor("Quit with instances running", 30*time.Second)
	s.send("Escape") // cancel
	s.waitForAbsence("Quit with instances running", 10*time.Second)
	time.Sleep(500 * time.Millisecond) // else tcell reads Escape + : as Alt-:

	// :test offers the scenario without the role (it is named like it, so a
	// role in the suggestion would show), and starts in the collection's root.
	s.send(":")
	s.send("test")
	if p := s.waitFor(":test ", 5*time.Second); strings.Contains(p, ":test ext") || !strings.Contains(p, "-s ext") {
		t.Errorf("the suggestion should be -s ext without the role:\n%s", p)
	}
	s.send("Tab", "Enter")
	s.waitFor("Test completed successfully", 240*time.Second)
	s.send("q")
}
