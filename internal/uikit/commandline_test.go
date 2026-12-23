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

package uikit

import (
	"errors"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func key(k tcell.Key) *tcell.EventKey { return tcell.NewEventKey(k, 0, tcell.ModNone) }
func runeKey(r rune) *tcell.EventKey  { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone) }
func typeText(c *CommandLine, s string) {
	for _, r := range s {
		c.HandleKey(runeKey(r))
	}
}

func testLine(ran *[]string) *CommandLine {
	c := &CommandLine{}
	c.Complete = func(line string) ([]string, string) {
		switch {
		case line == "de":
			return []string{"debug"}, ""
		case line == "debug":
			return nil, " -l web1"
		case line == "r":
			return []string{"rerun", "revisit", "run"}, ""
		}
		return nil, ""
	}
	c.Run = func(line string) error {
		*ran = append(*ran, line)
		if strings.Contains(line, "bad") {
			return errors.New("refused")
		}
		return nil
	}
	return c
}

func TestCommandLineEditing(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	if c.HandleKey(runeKey('x')) {
		t.Error("a closed line takes no keys")
	}
	c.Show()
	typeText(c, "abd")
	c.HandleKey(key(tcell.KeyLeft))
	c.HandleKey(runeKey('c'))
	if c.Text() != "abcd" {
		t.Fatalf("text %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyBackspace2))
	c.HandleKey(key(tcell.KeyHome))
	c.HandleKey(key(tcell.KeyDelete))
	if c.Text() != "bd" {
		t.Errorf("after backspace and delete: %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyEnd))
	typeText(c, " x y")
	c.HandleKey(key(tcell.KeyCtrlW))
	if c.Text() != "bd x " {
		t.Errorf("Ctrl-W: %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyCtrlU))
	if c.Text() != "" {
		t.Errorf("Ctrl-U: %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyEscape))
	if c.Open {
		t.Error("Esc closes")
	}
}

func TestCommandLineCompletion(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	c.Show()
	typeText(c, "de")
	if got := c.Items(); len(got) != 1 || got[0] != "debug" {
		t.Fatalf("items %q", got)
	}
	c.HandleKey(key(tcell.KeyTab)) // takes the drop-down entry
	if c.Text() != "debug" || c.Ghost() != " -l web1" {
		t.Fatalf("after Tab: %q ghost %q", c.Text(), c.Ghost())
	}
	c.HandleKey(key(tcell.KeyTab)) // takes the dimmed suggestion
	if c.Text() != "debug -l web1" {
		t.Errorf("after the second Tab: %q", c.Text())
	}
	// Enter runs what is typed, not a suggestion.
	c.HandleKey(key(tcell.KeyCtrlU))
	typeText(c, "debug")
	c.HandleKey(key(tcell.KeyEnter))
	if len(ran) != 1 || ran[0] != "debug" || c.Open {
		t.Errorf("ran %q, open %v", ran, c.Open)
	}
}

func TestCommandLineEnterTakesTheVerbAndCtrlFTheSuggestion(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	c.Show()
	typeText(c, "de")
	c.HandleKey(key(tcell.KeyEnter)) // picks the verb, runs nothing
	if c.Text() != "debug" || len(ran) != 0 || !c.Open {
		t.Fatalf("Enter on the drop-down: %q ran %q open %v", c.Text(), ran, c.Open)
	}
	c.HandleKey(key(tcell.KeyCtrlF)) // the dimmed suggestion
	if c.Text() != "debug -l web1" {
		t.Errorf("after Ctrl-F: %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyEnter))
	if len(ran) != 1 || ran[0] != "debug -l web1" {
		t.Errorf("ran %q", ran)
	}
}

func TestCommandLineEnterRunsWhenTheEntryIsAlreadyTyped(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	c.Show()
	typeText(c, "debug")
	c.items = []string{"debug"}
	c.HandleKey(key(tcell.KeyEnter))
	if len(ran) != 1 || ran[0] != "debug" {
		t.Errorf("ran %q", ran)
	}
}

func TestCommandLineBackspaceOnAnEmptyLineCloses(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	c.Show()
	typeText(c, "r")
	c.HandleKey(key(tcell.KeyBackspace2))
	if !c.Open || c.Text() != "" {
		t.Fatalf("Backspace deletes first: open %v text %q", c.Open, c.Text())
	}
	c.HandleKey(key(tcell.KeyBackspace2))
	if c.Open {
		t.Error("Backspace on the empty line closes it")
	}
}

func TestCommandLineDropDownKeys(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	c.Show()
	typeText(c, "r")
	c.HandleKey(key(tcell.KeyDown))
	c.HandleKey(key(tcell.KeyDown))
	c.HandleKey(key(tcell.KeyDown)) // wraps
	c.HandleKey(key(tcell.KeyUp))
	c.HandleKey(key(tcell.KeyTab))
	if c.Text() != "run" {
		t.Errorf("wrap-around selection: %q", c.Text())
	}
}

func TestCommandLineRefusalAndHistory(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	c.Show()
	typeText(c, "bad cmd")
	c.HandleKey(key(tcell.KeyEnter))
	if !c.Open || c.Text() != "bad cmd" || c.err != "refused" {
		t.Fatalf("a refused line stays: open %v text %q err %q", c.Open, c.Text(), c.err)
	}
	typeText(c, "!")
	if c.err != "" {
		t.Error("typing clears the error")
	}
	c.HandleKey(key(tcell.KeyCtrlU))
	typeText(c, "run a")
	c.HandleKey(key(tcell.KeyEnter))
	c.Show()
	typeText(c, "view")
	c.HandleKey(key(tcell.KeyEnter))
	c.Show()
	typeText(c, "dr") // a draft
	c.HandleKey(key(tcell.KeyUp))
	if c.Text() != "view" {
		t.Errorf("Up: %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyUp))
	if c.Text() != "run a" {
		t.Errorf("Up again: %q", c.Text())
	}
	c.HandleKey(key(tcell.KeyDown))
	c.HandleKey(key(tcell.KeyDown))
	if c.Text() != "dr" {
		t.Errorf("Down returns to the draft: %q", c.Text())
	}
}

func TestCommandLineDraw(t *testing.T) {
	var ran []string
	c := testLine(&ran)
	scr := tcell.NewSimulationScreen("")
	if err := scr.Init(); err != nil {
		t.Skip(err)
	}
	defer scr.Fini()
	scr.SetSize(40, 10)
	c.Show()
	typeText(c, "debug")
	c.Draw(scr)
	scr.Show()
	row := func(y int) string {
		var b strings.Builder
		cells, w, _ := scr.GetContents()
		for x := 0; x < w; x++ {
			cell := cells[y*w+x]
			if len(cell.Runes) > 0 {
				b.WriteRune(cell.Runes[0])
			}
		}
		return strings.TrimRight(b.String(), " ")
	}
	if got := row(9); got != ":debug -l web1" {
		t.Errorf("bottom row %q", got)
	}
	c.HandleKey(key(tcell.KeyCtrlU))
	typeText(c, "r")
	c.Draw(scr)
	scr.Show()
	if got := []string{row(6), row(7), row(8)}; !strings.Contains(got[0], "rerun") || !strings.Contains(got[2], "run") {
		t.Errorf("drop-down rows %q", got)
	}
}
