package core

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPreparationLockedCacheRetainsPreviousEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "record")
	if err := writePreparationCacheFile(dir, path, []byte("verified previous")); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	locked, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = writePreparationCacheFile(dir, path, []byte("verified replacement"))
	_ = windows.CloseHandle(locked)
	if err == nil {
		t.Fatal("replacement ignored the locked file")
	}
	if val, err := os.ReadFile(path); err != nil || string(val) != "verified previous" {
		t.Fatalf("lost previous cache: %q %v", val, err)
	}
	if err := writePreparationCacheFile(dir, path, []byte("verified replacement")); err != nil {
		t.Fatal(err)
	}
	if val, err := os.ReadFile(path); err != nil || string(val) != "verified replacement" {
		t.Fatalf("could not resume cache publication: %q %v", val, err)
	}
}
