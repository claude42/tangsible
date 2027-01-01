package runner

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"code.aw.net/claude/tangsible/internal/ee"
)

// OutputContext is cmd.Output that stops the command when ctx ends: SIGTERM,
// then SIGKILL if it has not exited after grace (0: no SIGKILL). For a tool
// run in a container (NewToolCommand) the SIGTERM goes to the engine's
// client, which passes it on to the container; a kill of the client alone
// would leave the container running.
func OutputContext(ctx context.Context, cmd *exec.Cmd, grace time.Duration) ([]byte, error) {
	if ctx.Done() == nil {
		return cmd.Output()
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Signal(syscall.SIGTERM)
			if grace > 0 {
				select {
				case <-time.After(grace):
					_ = cmd.Process.Kill()
				case <-done:
				}
			}
		case <-done:
		}
	}()
	err := cmd.Wait()
	close(done)
	if name := appleToolContainer(cmd); name != "" && ctx.Err() != nil {
		// Stopped, Apple's client does not get to remove its --rm container:
		// it would stay behind, stopped.
		rmCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = exec.CommandContext(rmCtx, ee.EngineContainer, "rm", "-f", name).Run()
		cancel()
	}
	return out.Bytes(), err
}

// appleToolContainer is the name NewToolCommand gave a container of Apple's
// container ("container run --rm -i --name NAME ..."), "" for any other
// command.
func appleToolContainer(cmd *exec.Cmd) string {
	a := cmd.Args
	if filepath.Base(cmd.Path) != ee.EngineContainer || len(a) < 6 || a[1] != "run" || a[4] != "--name" {
		return ""
	}
	return a[5]
}
