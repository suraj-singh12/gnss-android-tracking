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

func runPreparationTool(parent context.Context, pack, name string, output bool, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, prepToolTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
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
			return nil, err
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
		return nil, fmt.Errorf("start %s in preparation process group: %w", name, err)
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
	err = cmd.Wait()
	close(done)
	if reason := <-watched; reason != nil {
		err = reason
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && stdout.truncated {
		err = errors.New("native output exceeded its bounded capture")
	}
	if err != nil {
		diagnostic := bytes.TrimSpace(stderr.data[max(len(stderr.data)-600, 0):])
		if len(diagnostic) != 0 {
			prefix := ""
			if stderr.truncated || len(stderr.data) > 600 {
				prefix = "[diagnostics truncated] "
			}
			return nil, fmt.Errorf("%s failed: %w — %s%s", name, err, prefix, strings.TrimSpace(string(diagnostic)))
		}
		return nil, fmt.Errorf("%s failed: %w", name, err)
	}
	if work != "" {
		if err := checkPrepDisk(work); err != nil {
			return nil, err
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
