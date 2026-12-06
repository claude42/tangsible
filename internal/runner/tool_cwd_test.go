package runner

import (
	"strings"
	"testing"

	"code.aw.net/claude/tangsible/internal/config"
)

// A tool that reads nothing of the project runs in the directory it is given:
// the real working directory (maybe $HOME) is neither mounted nor warned about.
func TestNewToolCommandCwdOverridesTheProject(t *testing.T) {
	home := t.TempDir()
	empty := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(home)
	s := config.EEFromSettings(config.SettingsConfig{})
	s.Image = "img:1"
	SetExecutionEnvironment(&s)
	defer SetExecutionEnvironment(nil)

	cmd, err := NewToolCommand("python3", []string{"-c", "pass"}, ToolOptions{Cwd: empty})
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(cmd.Args, " ")
	if !strings.Contains(args, empty+":"+empty) {
		t.Errorf("the given directory is not the project mount:\n%s", args)
	}
	if strings.Contains(args, home+":"+home) {
		t.Errorf("the real working directory is mounted:\n%s", args)
	}
	if wd := workdirOf(cmd.Args); wd != empty {
		t.Errorf("workdir %q, want %q", wd, empty)
	}

	cmd, err = NewToolCommand("python3", []string{"-c", "pass"}, ToolOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if args := strings.Join(cmd.Args, " "); !strings.Contains(args, home+":"+home) {
		t.Errorf("without Cwd the current directory is the project:\n%s", args)
	}
}

func workdirOf(args []string) string {
	for i, a := range args {
		if (a == "-w" || a == "--workdir") && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--workdir="); ok {
			return v
		}
	}
	return ""
}
