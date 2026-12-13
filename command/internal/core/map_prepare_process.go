package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	prepNativeMemory = 1536 << 20
	prepNativeOutput = 8 << 20
	prepNativeErrors = 16 << 10
	prepDiskReserve  = 512 << 20
	prepWorkLimit    = 2 << 30
	prepToolTimeout  = 5 * time.Minute
)

type prepWorkKey struct{}

type nativeCapture struct {
	data      []byte
	limit     int
	keepTail  bool
	truncated bool
}

func (b *nativeCapture) Write(p []byte) (int, error) {
	n := len(p)
	if overflow := len(b.data) + n - b.limit; overflow > 0 {
		b.truncated = true
		if !b.keepTail {
			p = p[:b.limit-len(b.data)]
		} else if n >= b.limit {
			b.data = b.data[:0]
			p = p[n-b.limit:]
		} else {
			copy(b.data, b.data[overflow:])
			b.data = b.data[:len(b.data)-overflow]
		}
	}
	b.data = append(b.data, p...)
	return n, nil
}

type prepToolError struct {
	Tool      string
	ExitCode  int
	Reason    string
	ElapsedMS int64
	Stderr    string
	Truncated bool
	DiskFree  uint64
	Err       error
}

func (e *prepToolError) Error() string {
	if e.Stderr != "" {
		msg := e.Stderr
		truncated := e.Truncated
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
			truncated = true
		}
		prefix := ""
		if truncated {
			prefix = "[diagnostics truncated] "
		}
		return fmt.Sprintf("%s failed: %v — %s%s", e.Tool, e.Err, prefix, msg)
	}
	return fmt.Sprintf("%s failed: %v", e.Tool, e.Err)
}

func (e *prepToolError) Unwrap() error { return e.Err }

func runPreparationTool(parent context.Context, pack, name string, output bool, args ...string) ([]byte, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(parent, prepToolTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		reason := "timeout"
		if errors.Is(err, context.Canceled) {
			reason = "cancelled"
		}
		return nil, &prepToolError{Tool: name, ExitCode: -1, Reason: reason, Err: err}
	}
	tool := filepath.Join(pack, "bin", name)
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	cmd := exec.Command(tool, args...)
	cmd.Env, cmd.Dir = packEnv(pack), os.TempDir()
	cmd.WaitDelay = time.Second
	work, _ := ctx.Value(prepWorkKey{}).(string)
	if work != "" {
		if err := checkPrepDisk(work); err != nil {
			free, _ := mapDiskFree(filepath.Join(work, "scratch"))
			return nil, &prepToolError{Tool: name, ExitCode: -1, Reason: "disk_space", DiskFree: free, Err: err}
		}
		cmd.Env = append(cmd.Env, "CPL_TMPDIR="+work, "TMPDIR="+work, "TMP="+work, "TEMP="+work)
	}
	stderr := nativeCapture{limit: prepNativeErrors, keepTail: true}
	stdout := nativeCapture{limit: prepNativeOutput}
	cmd.Stderr = &stderr
	if output {
		cmd.Stdout = &stdout
	}
	process, err := startPreparationProcess(cmd)
	if err != nil {
		return nil, &prepToolError{Tool: name, ExitCode: -1, Reason: "start_error", ElapsedMS: time.Since(started).Milliseconds(), Err: fmt.Errorf("start %s in preparation process group: %w", name, err)}
	}
	defer process.close()
	done, watched := make(chan struct{}), make(chan error, 1)
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			var reason error
			select {
			case <-done:
				watched <- nil
				return
			case <-ctx.Done():
				reason = ctx.Err()
			case <-ticker.C:
				if work != "" {
					reason = checkPrepDisk(work)
				}
				if reason == nil && process.overMemory() {
					reason = errors.New("preparation exceeded its native memory budget")
				}
			}
			if reason != nil {
				process.kill()
				watched <- reason
				return
			}
		}
	}()
	waitErr := cmd.Wait()
	close(done)
	watchErr := <-watched
	err = waitErr
	if watchErr != nil {
		err = watchErr
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && stdout.truncated {
		err = errors.New("native output exceeded its bounded capture")
	}
	if err != nil {
		exitCode := -1
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		}
		reason := "exit_error"
		switch {
		case errors.Is(err, context.Canceled):
			reason = "cancelled"
		case errors.Is(err, context.DeadlineExceeded):
			reason = "timeout"
		case strings.Contains(err.Error(), "memory budget"):
			reason = "memory_budget"
		case strings.Contains(err.Error(), "disk"):
			reason = "disk_space"
		case strings.Contains(err.Error(), "bounded capture"):
			reason = "output_limit"
		}
		var free uint64
		if work != "" {
			free, _ = mapDiskFree(filepath.Join(work, "scratch"))
		}
		diagnostic := strings.TrimSpace(string(bytes.TrimSpace(stderr.data[max(len(stderr.data)-2048, 0):])))
		return nil, &prepToolError{
			Tool:      name,
			ExitCode:  exitCode,
			Reason:    reason,
			ElapsedMS: time.Since(started).Milliseconds(),
			Stderr:    diagnostic,
			Truncated: stderr.truncated || len(stderr.data) > 2048,
			DiskFree:  free,
			Err:       err,
		}
	}
	if work != "" {
		if err := checkPrepDisk(work); err != nil {
			free, _ := mapDiskFree(filepath.Join(work, "scratch"))
			return nil, &prepToolError{Tool: name, ExitCode: 0, Reason: "disk_space", ElapsedMS: time.Since(started).Milliseconds(), DiskFree: free, Err: err}
		}
	}
	return stdout.data, nil
}

func checkPrepDisk(work string) error {
	return checkPrepDiskBudget(work, prepDiskReserve, prepWorkLimit)
}

func checkPrepDiskBudget(work string, reserve uint64, workLimit int64) error {
	free, err := mapDiskFree(filepath.Join(work, "scratch"))
	if err != nil {
		return err
	}
	if free < reserve {
		return errors.New("insufficient preparation disk space (512 MiB reserve)")
	}
	var bytes int64
	return filepath.WalkDir(work, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // native tools may replace their own intermediates
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		bytes += info.Size()
		if bytes > workLimit {
			return errors.New("preparation staging exceeded its 2 GiB disk budget")
		}
		return nil
	})
}
