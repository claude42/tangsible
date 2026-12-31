package host

import (
	"bytes"
	"context"
	"os/exec"
	"syscall"
)

// outputCtx is cmd.Output that sends SIGTERM when ctx ends: for a command run
// in a container the engine's client passes it on, so the container stops
// too (a kill of the client would leave it running).
func outputCtx(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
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
		case <-done:
		}
	}()
	err := cmd.Wait()
	close(done)
	return out.Bytes(), err
}
