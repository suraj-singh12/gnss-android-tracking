package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The same test binary serves as the worker and its descendant on every OS.
func TestPreparationNativeWorker(t *testing.T) {
	arg := os.Args[len(os.Args)-1]
	mode, value, ok := strings.Cut(arg, "=")
	if !ok {
		return
	}
	switch mode {
	case "prep-child":
		for i := 0; ; i++ {
			if err := os.WriteFile(value, []byte(time.Now().Format(time.RFC3339Nano)), 0600); err != nil {
				os.Exit(3)
			}
			time.Sleep(15 * time.Millisecond)
		}
	case "prep-parent":
		exe, err := os.Executable()
		if err != nil {
			os.Exit(3)
		}
		cmd := exec.Command(exe, "-test.run=^TestPreparationNativeWorker$", "--", "prep-child="+value)
		if err := cmd.Run(); err != nil {
			os.Exit(3)
		}
	case "prep-stderr":
		_, _ = os.Stderr.Write(bytes.Repeat([]byte{'x'}, 2*prepNativeErrors))
		_, _ = os.Stderr.WriteString("last native diagnostic\n")
		os.Exit(2)
	case "prep-stdout":
		chunk := bytes.Repeat([]byte{'x'}, 64<<10)
		for remaining := prepNativeOutput; remaining >= 0; remaining -= len(chunk) {
			_, _ = os.Stdout.Write(chunk)
		}
		os.Exit(0)
	}
}

func TestPreparationNativeCancellationAndOutput(t *testing.T) {
	pack := t.TempDir()
	dir := filepath.Join(pack, "bin")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(dir, "worker")
	if runtime.GOOS == "windows" {
		worker += ".exe"
	}
	// Windows locks the image of the running parent test executable. A hard
	// link shares that lock even after the spawned workers have all exited.
	if runtime.GOOS == "windows" || os.Link(exe, worker) != nil {
		data, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(worker, data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-test.run=^TestPreparationNativeWorker$", "--"}
	if err := runPack(context.Background(), pack, "worker", append(args, "prep-stderr=")...); err == nil || !strings.Contains(err.Error(), "[diagnostics truncated]") || !strings.Contains(err.Error(), "last native diagnostic") || len(err.Error()) > 800 {
		t.Fatalf("unexpected stderr handling: %v", err)
	}
	if out, err := runPackOutput(context.Background(), pack, "worker", append(args, "prep-stdout=")...); err == nil || len(out) != 0 || !strings.Contains(err.Error(), "bounded capture") {
		t.Fatalf("oversized native result survived: %d, %v", len(out), err)
	}
	work := t.TempDir()
	large, err := os.Create(filepath.Join(work, "oversized"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(large.Truncate(65), large.Close()); err != nil {
		t.Fatal(err)
	}
	if err := checkPrepDiskBudget(work, 0, 64); err == nil || !strings.Contains(err.Error(), "disk budget") {
		t.Fatalf("oversized staging passed: %v", err)
	}
	if err := checkPrepDiskBudget(work, ^uint64(0), 128); err == nil || !strings.Contains(err.Error(), "insufficient") {
		t.Fatalf("missing disk reserve passed: %v", err)
	}
	tick := filepath.Join(pack, "child-heartbeat")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- runPack(ctx, pack, "worker", append(args, "prep-parent="+tick)...) }()
	for deadline := time.Now().Add(8 * time.Second); ; {
		if _, err := os.Stat(tick); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child never began writing")
		}
		select {
		case err := <-result:
			t.Fatalf("the process group stopped before cancellation: %v", err)
		case <-time.After(15 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("native group failed to stop within three seconds")
	}
	after, err := os.ReadFile(tick)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if latest, err := os.ReadFile(tick); err != nil || !bytes.Equal(after, latest) {
		t.Fatalf("descendant continued after cancellation: %v", err)
	}
}
