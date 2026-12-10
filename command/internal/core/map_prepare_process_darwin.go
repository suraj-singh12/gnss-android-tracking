package core

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func (p preparationProcess) overMemory() bool {
	group, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", p.group)
	if err != nil || len(group) == 0 {
		return false
	}
	pids := make([]string, 0, len(group))
	for _, proc := range group {
		pids = append(pids, strconv.Itoa(int(proc.Proc.P_pid)))
	}
	// macOS ps exposes resident memory for native workers in this one group.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/ps", "-o", "rss=", "-p", strings.Join(pids, ",")).Output()
	if err != nil {
		return false
	}
	var kib int64
	for _, value := range strings.Fields(string(out)) {
		n, _ := strconv.ParseInt(value, 10, 64)
		kib += n
	}
	return kib*1024 > prepNativeMemory
}
