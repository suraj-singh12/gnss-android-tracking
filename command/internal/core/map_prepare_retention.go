package core

import (
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Only the enhanced preparation guard calls these sweeps. Source retention is
// conservative when any persisted approval can still need its inputs.
func (s *Store) prunePreparationSources() {
	var pending bool
	if s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM offline_map_transfers WHERE map_id LIKE 'prep-%')`).Scan(&pending) != nil || pending {
		return
	}
	root := s.path + ".map-cache"
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return
	}
	now := s.Now()
	sweepPreparationDirectory(filepath.Join(root, "worldcover-blocks"), 1024, func(dir *os.Root, name string, entry fs.DirEntry) {
		if entry.Type().IsRegular() && (preparationHexName(name, 32) || strings.HasPrefix(name, "block-")) && olderPreparationFile(entry, now) {
			_ = dir.Remove(name)
		}
	})
	sweepPreparationDirectory(filepath.Join(root, "pbf"), 128, func(dir *os.Root, name string, entry fs.DirEntry) {
		if !entry.Type().IsRegular() || !olderPreparationFile(entry, now) {
			return
		}
		if strings.HasSuffix(name, ".osm.pbf.partial") {
			if dir.Remove(name) == nil {
				_ = dir.Remove(name + ".json")
			}
			return
		}
		base, digest, match := strings.Cut(strings.TrimSuffix(name, ".osm.pbf"), ".snapshot-")
		if !strings.HasSuffix(name, ".osm.pbf") || !match || !preparationHexName(digest, 32) {
			return
		}
		file, err := dir.Open(base + ".osm.pbf.json")
		if err != nil {
			return // retain unknown ownership on missing or invalid metadata
		}
		var record pbfCacheEntry
		info, statErr := file.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			_ = file.Close()
			return
		}
		valid := json.NewDecoder(file).Decode(&record) == nil
		_ = file.Close()
		if valid && record.Snapshot && preparationHexName(record.SHA256, 32) && digest != record.SHA256 {
			_ = dir.Remove(name)
		}
	})
}

func preparationHexName(value string, bytes int) bool {
	if len(value) != bytes*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func olderPreparationFile(entry fs.DirEntry, now time.Time) bool {
	info, err := entry.Info()
	return err == nil && now.Sub(info.ModTime()) > partialMaxAge
}

func sweepPreparationDirectory(path string, limit int, handle func(*os.Root, string, fs.DirEntry)) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return
	}
	dir, err := os.OpenRoot(path)
	if err != nil {
		return
	}
	defer dir.Close()
	file, err := dir.Open(".")
	if err != nil {
		return
	}
	entries, _ := file.ReadDir(limit)
	_ = file.Close()
	for _, entry := range entries {
		handle(dir, entry.Name(), entry)
	}
}

func (s *Store) sweepAbandonedPreparationWork() {
	sweepPreparationDirectory(s.path+".prep-work", 64, func(dir *os.Root, name string, entry fs.DirEntry) {
		if entry.IsDir() && strings.HasPrefix(name, "prep-") && preparationHexName(strings.TrimPrefix(name, "prep-"), 16) {
			_ = os.RemoveAll(filepath.Join(dir.Name(), name))
		}
	})
}
