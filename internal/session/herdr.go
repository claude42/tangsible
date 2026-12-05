package session

import (
	"os"
	"time"

	"code.aw.net/claude/tangsible/internal/config"
	"code.aw.net/claude/tangsible/internal/eepush"
	"code.aw.net/claude/tangsible/internal/herdr"
	"code.aw.net/claude/tangsible/internal/runner"
	"code.aw.net/claude/tangsible/internal/uikit"
	"golang.org/x/term"
)

// herdrReporter reports the live session's state to herdr
// (design-docs/Herdr.md); nil outside herdr, when switched off, and for
// revisit. Reported only from the event loop (rebuild).
var herdrReporter *herdr.Reporter

// updateHerdr tells herdr what the session is doing; the reporter drops a
// repeat, so this is cheap to call on every rebuild.
func (s *liveSession) updateHerdr(frozen bool) {
	if herdrReporter == nil {
		return
	}
	failed := frozen && uikit.GenuineFailure(int(s.exitCode.Load()), s.state.HadUnreachable, runner.AnsibleUserInterruptedExitCode)
	paused := s.debug.mode && s.debug.pausedHost != ""
	st, msg := herdr.Compute(s.everStarted, frozen, failed, paused, s.debug.lastPauseTask)
	herdrReporter.Report(st, msg)
}

// herdrDoneLinger is how long a batch verb stays alive after reporting idle:
// herdr announces a finished pane only if it is still idle after its
// ui.toast.delay_seconds (default 1 s), and it clears the entry as soon as the
// process is gone.
const herdrDoneLinger = 2 * time.Second

// batchVerb runs a standalone verb that takes a while (ee build, verify,
// push): herdr shows it as working while it runs and as idle with the outcome
// after (the process lingers briefly so herdr can announce it), and the
// configured notify_playbook_finished notification goes out when it ends -
// herdr itself passes no OSC notification on. label names the verb in the
// notification, ok is the idle message of a success.
func batchVerb(cfg config.SettingsConfig, label, ok string, run func() int) int {
	var r *herdr.Reporter
	if config.HerdrEnabled(cfg) {
		r = herdr.Start(os.Getenv)
	}
	r.Report(herdr.Working, "")
	if r != nil {
		eepush.OnConfirm = func(asking bool) {
			if asking {
				r.Report(herdr.Blocked, "waiting for confirmation")
			} else {
				r.Report(herdr.Working, "")
			}
		}
	}
	code := run()
	msg, body := ok, label+" finished successfully"
	if code != 0 {
		msg, body = "failed", label+" failed"
	}
	r.Report(herdr.Idle, msg)
	r.Close(false)
	if r != nil {
		time.Sleep(herdrDoneLinger)
	}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		_ = uikit.SendNotification(config.NotifyPlaybookFinishedKind(cfg), uikit.NotificationTitle, body)
	}
	return code
}
