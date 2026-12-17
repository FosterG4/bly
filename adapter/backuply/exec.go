package backuply

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
)

type execError struct {
	err    error
	stderr string
}

func (e *execError) Error() string {
	if e.stderr != "" {
		return e.err.Error() + ": " + e.stderr
	}
	return e.err.Error()
}

func (e *execError) Unwrap() error { return e.err }

func defaultExec(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	stdout := out.String()
	stderr := errBuf.String()
	if err != nil {
		// Preserve exit code information when available.
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return stdout, stderr, &execError{err: err, stderr: stderr}
		}
		return stdout, stderr, err
	}
	return stdout, stderr, nil
}
