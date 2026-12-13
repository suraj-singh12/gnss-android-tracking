package core

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (p preparationProcess) overMemory() bool {
	entries, _ := os.ReadDir("/proc")
	group := strconv.Itoa(p.group)
	var pages int64
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if err != nil {
			continue
		}
		stat := string(raw)
		end := strings.LastIndexByte(stat, ')')
		fields := strings.Fields(stat[end+1:])
		if len(fields) > 21 && fields[2] == group {
			resident, _ := strconv.ParseInt(fields[21], 10, 64)
			pages += resident
		}
	}
	return pages*int64(os.Getpagesize()) > prepNativeMemory
}
