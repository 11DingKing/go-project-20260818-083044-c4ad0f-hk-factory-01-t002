package storage

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
)

// WAL is an append-only write-ahead log.
// Each entry is a framed (length + CRC) JSON blob.
type WAL struct {
	mu       sync.Mutex
	file     *os.File
	path     string
	syncMode bool
	seq      uint64
}

// OpenWAL opens or creates a WAL file at the given path.
func OpenWAL(path string, syncMode bool) (*WAL, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open wal %s: %w", path, err)
	}
	w := &WAL{
		file:     f,
		path:     path,
		syncMode: syncMode,
	}
	// Recover the last sequence number by scanning.
	if err := w.recoverSeq(); err != nil {
		f.Close()
		return nil, err
	}
	return w, nil
}

func (w *WAL) recoverSeq() error {
	r, err := os.Open(w.path)
	if err != nil {
		return fmt.Errorf("open wal for seq recovery: %w", err)
	}
	defer r.Close()

	data, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read wal for seq recovery: %w", err)
	}
	offset := 0
	for offset < len(data) {
		payload, consumed, err := DecodeFrame(data[offset:])
		if err != nil {
			break // stop at first bad frame
		}
		var entry WALEntry
		if err := json.Unmarshal(payload, &entry); err == nil {
			if entry.Seq > w.seq {
				w.seq = entry.Seq
			}
		}
		offset += consumed
	}
	return nil
}

// Append writes a WAL entry and optionally fsyncs.
func (w *WAL) Append(entry WALEntry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.seq++
	entry.Seq = w.seq

	payload, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal wal entry: %w", err)
	}
	frame, err := EncodeFrame(payload)
	if err != nil {
		return fmt.Errorf("frame wal entry: %w", err)
	}
	if _, err := w.file.Write(frame); err != nil {
		return fmt.Errorf("write wal entry: %w", err)
	}
	if w.syncMode {
		if err := w.file.Sync(); err != nil {
			return fmt.Errorf("sync wal: %w", err)
		}
	}
	return nil
}

// AppendBatch writes multiple entries as a single transaction.
// Entries are preceded by a begin marker and followed by a commit marker.
// If the process crashes before the commit marker, the entries are discarded
// during recovery.
func (w *WAL) AppendBatch(txID string, entries []WALEntry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	// Write begin
	w.seq++
	begin := WALEntry{Seq: w.seq, Op: OpBegin, TxID: txID, Timestamp: nowUnix()}
	if err := w.writeEntry(begin); err != nil {
		return err
	}

	// Write all entries
	for i := range entries {
		w.seq++
		entries[i].Seq = w.seq
		entries[i].TxID = txID
		if err := w.writeEntry(entries[i]); err != nil {
			return err
		}
	}

	// Write commit
	w.seq++
	commit := WALEntry{Seq: w.seq, Op: OpCommit, TxID: txID, Timestamp: nowUnix()}
	if err := w.writeEntry(commit); err != nil {
		return err
	}

	if w.syncMode {
		if err := w.file.Sync(); err != nil {
			return fmt.Errorf("sync wal batch: %w", err)
		}
	}
	return nil
}

func (w *WAL) writeEntry(entry WALEntry) error {
	payload, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal wal entry: %w", err)
	}
	frame, err := EncodeFrame(payload)
	if err != nil {
		return fmt.Errorf("frame wal entry: %w", err)
	}
	if _, err := w.file.Write(frame); err != nil {
		return fmt.Errorf("write wal entry: %w", err)
	}
	return nil
}

// ReadAll reads every entry from the WAL file.
// Returns entries and a list of bad block offsets.
func (w *WAL) ReadAll() ([]WALEntry, []int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	data, err := os.ReadFile(w.path)
	if err != nil {
		return nil, nil, fmt.Errorf("read wal: %w", err)
	}

	var entries []WALEntry
	var badOffsets []int64
	offset := 0
	fileOffset := int64(0)

	for offset < len(data) {
		payload, consumed, err := DecodeFrame(data[offset:])
		if err != nil {
			badOffsets = append(badOffsets, fileOffset)
			break // stop at first corruption
		}
		var entry WALEntry
		if err := json.Unmarshal(payload, &entry); err != nil {
			badOffsets = append(badOffsets, fileOffset)
			offset += consumed
			fileOffset += int64(consumed)
			continue
		}
		entries = append(entries, entry)
		offset += consumed
		fileOffset += int64(consumed)
	}

	return entries, badOffsets, nil
}

// Truncate clears the WAL file (used after a successful snapshot).
func (w *WAL) Truncate() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.file.Truncate(0); err != nil {
		return fmt.Errorf("truncate wal: %w", err)
	}
	if _, err := w.file.Seek(0, 0); err != nil {
		return fmt.Errorf("seek wal: %w", err)
	}
	if w.syncMode {
		if err := w.file.Sync(); err != nil {
			return fmt.Errorf("sync wal truncate: %w", err)
		}
	}
	return nil
}

// Path returns the WAL file path.
func (w *WAL) Path() string { return w.path }

// Seq returns the current sequence number.
func (w *WAL) Seq() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seq
}

// Close flushes and closes the WAL file.
func (w *WAL) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.syncMode {
		_ = w.file.Sync()
	}
	return w.file.Close()
}

// Size returns the current WAL file size in bytes.
func (w *WAL) Size() (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	info, err := os.Stat(w.path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
