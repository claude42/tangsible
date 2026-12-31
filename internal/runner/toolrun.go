package runner

import (
	"bytes"
	"context"
	"os/exec"
	"syscall"
	"time"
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
	return out.Bytes(), err
}
