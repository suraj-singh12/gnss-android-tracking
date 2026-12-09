package core

import (
	"fmt"
	"golang.org/x/sys/windows"
	"path/filepath"
)

func mapDiskReserve(path string, bytes uint64) error {
	if path == ":memory:" {
		return nil
	}
	name, err := windows.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return err
	}
	var free uint64
	if err = windows.GetDiskFreeSpaceEx(name, &free, nil, nil); err != nil {
		return err
	}
	if free < bytes {
		return fmt.Errorf("insufficient disk: %d bytes available; %d bytes required including 128 MiB reserve", free, bytes)
	}
	return nil
}

// mapDiskFree reports free bytes available to Command on the database volume.
func mapDiskFree(path string) (uint64, error) {
	dir := filepath.Dir(path)
	if path == ":memory:" {
		dir = "."
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(name, &free, nil, nil)
	return free, err
}
