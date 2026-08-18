package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

const snapshotMagic = "PORTSNP1"
const snapshotSuffix = ".snapshot"

// SnapshotMeta holds metadata about a snapshot file.
type SnapshotMeta struct {
	Path      string
	Seq       uint64
	Timestamp int64
	Size      int64
}

// SnapshotFile is the on-disk layout of a snapshot.
type SnapshotFile struct {
	Magic     string    `json:"magic"`
	Version   int       `json:"version"`
	Seq       uint64    `json:"seq"`
	Timestamp int64     `json:"ts"`
	Records   []*Record `json:"records"`
}

// WriteSnapshot atomically writes a snapshot to disk.
// The file is first written to a temp path, fsynced, then renamed.
func WriteSnapshot(dir string, seq uint64, records []*Record) (*SnapshotMeta, error) {
	sf := SnapshotFile{
		Magic:     snapshotMagic,
		Version:   1,
		Seq:       seq,
		Timestamp: nowUnix(),
		Records:   records,
	}
	data, err := json.Marshal(sf)
	if err != nil {
		return nil, fmt.Errorf("marshal snapshot: %w", err)
	}

	name := fmt.Sprintf("snap-%010d%s", seq, snapshotSuffix)
	finalPath := filepath.Join(dir, name)
	tmpPath := finalPath + ".tmp"

	f, err := os.Create(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("create snapshot tmp: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return nil, fmt.Errorf("write snapshot: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return nil, fmt.Errorf("sync snapshot: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return nil, fmt.Errorf("close snapshot: %w", err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		os.Remove(tmpPath)
		return nil, fmt.Errorf("rename snapshot: %w", err)
	}

	info, _ := os.Stat(finalPath)
	size := int64(0)
	if info != nil {
		size = info.Size()
	}
	return &SnapshotMeta{
		Path:      finalPath,
		Seq:       seq,
		Timestamp: sf.Timestamp,
		Size:      size,
	}, nil
}

// ReadSnapshot loads a snapshot from disk and validates it.
func ReadSnapshot(path string) (*SnapshotFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	var sf SnapshotFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("unmarshal snapshot: %w", err)
	}
	if sf.Magic != snapshotMagic {
		return nil, fmt.Errorf("bad snapshot magic: %q", sf.Magic)
	}
	return &sf, nil
}

// ListSnapshots returns all snapshot files in the directory, sorted by seq.
func ListSnapshots(dir string) ([]SnapshotMeta, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list snapshots: %w", err)
	}
	var metas []SnapshotMeta
	for _, entry := range entries {
		name := entry.Name()
		if !endsWith(name, snapshotSuffix) {
			continue
		}
		fullPath := filepath.Join(dir, name)
		info, err := entry.Info()
		if err != nil {
			continue
		}
		sf, err := ReadSnapshot(fullPath)
		if err != nil {
			continue // skip corrupt snapshots
		}
		metas = append(metas, SnapshotMeta{
			Path:      fullPath,
			Seq:       sf.Seq,
			Timestamp: sf.Timestamp,
			Size:      info.Size(),
		})
	}
	sort.Slice(metas, func(i, j int) bool {
		return metas[i].Seq < metas[j].Seq
	})
	return metas, nil
}

// LatestSnapshot returns the most recent snapshot or nil if none exists.
func LatestSnapshot(dir string) (*SnapshotMeta, error) {
	metas, err := ListSnapshots(dir)
	if err != nil {
		return nil, err
	}
	if len(metas) == 0 {
		return nil, nil
	}
	return &metas[len(metas)-1], nil
}

// PruneSnapshots removes old snapshots, keeping at most maxKeep.
func PruneSnapshots(dir string, maxKeep int) error {
	metas, err := ListSnapshots(dir)
	if err != nil {
		return err
	}
	if len(metas) <= maxKeep {
		return nil
	}
	toRemove := metas[:len(metas)-maxKeep]
	for _, m := range toRemove {
		_ = os.Remove(m.Path)
	}
	return nil
}

func endsWith(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

// ExportIncremental exports all records with seq > sinceSeq.
// This is used for incremental backup / replication.
func ExportIncremental(dir string, sinceSeq uint64, records []*Record) (string, error) {
	var filtered []*Record
	for _, r := range records {
		if r.UpdatedAt > int64(sinceSeq) {
			filtered = append(filtered, r)
		}
	}
	name := fmt.Sprintf("export-inc-%010d.json", sinceSeq)
	path := filepath.Join(dir, name)
	sf := SnapshotFile{
		Magic:     snapshotMagic,
		Version:   1,
		Seq:       sinceSeq,
		Timestamp: nowUnix(),
		Records:   filtered,
	}
	data, err := json.Marshal(sf)
	if err != nil {
		return "", fmt.Errorf("marshal export: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write export: %w", err)
	}
	return path, nil
}
