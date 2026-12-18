package backuply

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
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

// defaultExecWithEnv is like defaultExec but runs the child with an explicit
// environment: the parent environment without any inherited RESTIC_PASSWORD,
// plus env. Use it to pass RESTIC_PASSWORD only to the restic child process.
func defaultExecWithEnv(ctx context.Context, name string, env []string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	base := make([]string, 0, len(os.Environ())+len(env))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "RESTIC_PASSWORD=") {
			continue
		}
		base = append(base, kv)
	}
	cmd.Env = append(base, env...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	stdout := out.String()
	stderr := errBuf.String()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return stdout, stderr, &execError{err: err, stderr: stderr}
		}
		return stdout, stderr, err
	}
	return stdout, stderr, nil
}
