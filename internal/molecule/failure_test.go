package molecule

import (
	"strings"
	"testing"
)

// What Molecule printed for a converge.yml with a module that does not exist
// (colors dropped, but for one escape sequence to be stripped).
const syntaxFailure = "INFO     default ➜ destroy: Executed: Successful\n" +
	"INFO     default ➜ syntax: Executing\n" +
	"  ┌─────────────────────────────────────────────────────────────────\n" +
	"  │ ansible-playbook --inventory\n" +
	"  │ /home/u/.ansible/tmp/molecule.O1NU.default/inventory\n" +
	"  │   --skip-tags molecule-notest,notest\n" +
	"  │   --syntax-check /p/roles/r/molecule/default/converge.yml\n" +
	"  │ \n" +
	"  │ /home/u/venv/site-p\n" +
	"  │   ackages/ansible/_ssh_agent.py:17:\n" +
	"  │   CryptographyDeprecationWarning: DSA is deprecated.\n" +
	"  │ \x1b[31m[ERROR]: couldn't resolve module/action 'ansible.builtin.nosuchmodule'.\x1b[0m\n" +
	"  │   This often indicates a misspelling.\n" +
	"  │ Origin: /p/roles/r/molecule/default/converge.yml:6:7\n" +
	"  │ \n" +
	"  │ 6     - name: A task\n" +
	"  │         ^ column 7\n" +
	"  │ \n" +
	"  └─ Return code: 4 ─────────────────────────────────────────────────\n" +
	"CRITICAL Ansible return code was 4, command was: ansible-playbook --syntax-check\n" +
	"ERROR    default ➜ syntax: Executed: Failed\n" +
	"WARNING  default ➜ syntax: An error occurred during the test sequence action: 'syntax'. Cleaning up.\n" +
	"INFO     default ➜ destroy: Executing\n" +
	"  ┌─────────────────────────────────────────────────────────────────\n" +
	"  │ ansible-playbook destroy.yml\n" +
	"  │ \n" +
	"  │ PLAY RECAP\n" +
	"  └─ Return code: 0 ─────────────────────────────────────────────────\n"

func TestParseFailureReadsTheFailedBox(t *testing.T) {
	action, text := ParseFailure(syntaxFailure)
	if action != "syntax" {
		t.Errorf("action %q", action)
	}
	if !strings.HasPrefix(text, "[ERROR]: couldn't resolve module/action 'ansible.builtin.nosuchmodule'.") {
		t.Errorf("the text starts at ansible's error, without the command or the warning:\n%s", text)
	}
	if strings.Contains(text, "CryptographyDeprecationWarning") || strings.Contains(text, "--syntax-check") || strings.Contains(text, "\x1b") {
		t.Errorf("noise in the text:\n%s", text)
	}
	if !strings.Contains(text, "Origin: /p/roles/r/molecule/default/converge.yml:6:7") || strings.HasSuffix(text, "\n") {
		t.Errorf("the text ends with the origin and no empty lines:\n%q", text)
	}
}

func TestParseFailureWithoutABox(t *testing.T) {
	if a, txt := ParseFailure("INFO  x ➜ idempotence: Executing\nERROR x ➜ idempotence: Executed: Failed\n"); a != "idempotence" || txt != "" {
		t.Errorf("no box: %q %q", a, txt)
	}
	if a, txt := ParseFailure("nothing of molecule here\n"); a != "" || txt != "" {
		t.Errorf("nothing: %q %q", a, txt)
	}
	// Only a box that failed counts, and only one before the failed action.
	out := "  ┌──\n  │ ansible-playbook x\n  │ \n  │ [ERROR]: late\n  └─ Return code: 4 ─\n"
	out = "ERROR a ➜ create: Executed: Failed\n" + out
	if _, txt := ParseFailure(out); txt != "" {
		t.Errorf("a box after the failed action is not its: %q", txt)
	}
}

func TestParseFailureWithoutAnsibleError(t *testing.T) {
	out := "  ┌──\n  │ ansible-playbook x\n  │ \n  │ something odd\n  │ happened\n  └─ Return code: 2 ─\nERROR a ➜ create: Executed: Failed\n"
	if _, txt := ParseFailure(out); txt != "something odd\nhappened" {
		t.Errorf("the output after the command: %q", txt)
	}
}

func TestTailBufferKeepsTheEnd(t *testing.T) {
	b := &tailBuffer{max: 10}
	b.Write([]byte("0123456789"))
	b.Write([]byte("abcde"))
	if got := b.String(); got != "56789abcde" {
		t.Errorf("got %q", got)
	}
}

func TestParseFailureOfMoleculeItself(t *testing.T) {
	out := "CRITICAL Unable to load '/p/roles/r/molecule/default/molecule.yml' (line 4, column 1): while\n" +
		"  parsing a flow node, expected the node content, but found '<stream end>'\n" +
		"WARNING  something harmless\n"
	action, text := ParseFailure(out)
	want := "Unable to load '/p/roles/r/molecule/default/molecule.yml' (line 4, column 1): while parsing a flow node, expected the node content, but found '<stream end>'"
	if action != "" || text != want {
		t.Errorf("got %q, %q; want the CRITICAL line, joined", action, text)
	}
	// Lines that repeat what the tree shows, or are no failure, give nothing.
	for _, noise := range []string{
		"ERROR    Molecule executed 1 scenario (1 failed)\n",
		"CRITICAL Ansible return code was 4, command was: ansible-playbook x\n",
		"INFO     default ➜ destroy: Executing\n",
	} {
		if a, txt := ParseFailure(noise); a != "" || txt != "" {
			t.Errorf("%q: %q %q", noise, a, txt)
		}
	}
	// A failed action with no box is not Molecule's own failure: no text.
	if a, txt := ParseFailure("CRITICAL Idempotence test failed because of the following tasks:\nERROR a ➜ idempotence: Executed: Failed\n"); a != "idempotence" || txt != "" {
		t.Errorf("idempotence: %q %q", a, txt)
	}
}

// Molecule's note that a collection has no "default" scenario to share state
// with is no failure and must not become a scenario's message.
func TestMoleculeLogIgnoresTheCollectionGlobNote(t *testing.T) {
	lines := []string{
		"CRITICAL 'extensions/molecule/default/molecule.yml' glob failed.  Exiting.",
		"INFO     vhs ➜ create: Executing",
		"CRITICAL Unable to load 'extensions/molecule/vhs/molecule.yml' (line 3)",
	}
	if got := moleculeLog(lines); strings.Contains(got, "glob failed") || !strings.Contains(got, "Unable to load") {
		t.Errorf("moleculeLog = %q", got)
	}
}
