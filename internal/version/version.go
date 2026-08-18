package version

import (
	"fmt"
	"sync"
)

// SchemaVersion identifies the layout of a record on disk.
type SchemaVersion int

const (
	V1 SchemaVersion = 1
	V2 SchemaVersion = 2
	V3 SchemaVersion = 3
)

// Current is the latest schema version.
const Current SchemaVersion = V3

// MigrationFunc transforms a record payload from one version to the next.
// It must be pure and reversible where possible.
type MigrationFunc func([]byte) ([]byte, error)

// ReverseFunc reverses a migration (for rollback).
type ReverseFunc func([]byte) ([]byte, error)

// Migration describes a single schema step.
type Migration struct {
	From SchemaVersion
	To   SchemaVersion
	Up   MigrationFunc
	Down ReverseFunc
}

// Registry holds all registered migrations.
type Registry struct {
	mu         sync.RWMutex
	migrations map[SchemaVersion]*Migration // keyed by From
}

func NewRegistry() *Registry {
	return &Registry{migrations: make(map[SchemaVersion]*Migration)}
}

// Register adds a migration to the registry. Panics on duplicate from-versions.
func (r *Registry) Register(m *Migration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.migrations[m.From]; exists {
		panic(fmt.Sprintf("duplicate migration from version %d", m.From))
	}
	r.migrations[m.From] = m
}

// MigrateUp upgrades data from src to target. Returns error if path missing.
func (r *Registry) MigrateUp(data []byte, src, target SchemaVersion) ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if src > target {
		return nil, fmt.Errorf("migrate up: src %d > target %d", src, target)
	}
	current := src
	result := data
	for current < target {
		m, ok := r.migrations[current]
		if !ok {
			return nil, fmt.Errorf("no migration from version %d", current)
		}
		out, err := m.Up(result)
		if err != nil {
			return nil, fmt.Errorf("migrate %d→%d: %w", current, m.To, err)
		}
		result = out
		current = m.To
	}
	return result, nil
}

// MigrateDown downgrades data from src to target (rollback).
func (r *Registry) MigrateDown(data []byte, src, target SchemaVersion) ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if src < target {
		return nil, fmt.Errorf("migrate down: src %d < target %d", src, target)
	}
	// Find reverse path
	current := src
	result := data
	for current > target {
		// find migration where To == current
		var found *Migration
		for _, m := range r.migrations {
			if m.To == current {
				found = m
				break
			}
		}
		if found == nil || found.Down == nil {
			return nil, fmt.Errorf("no reverse migration to version %d", current)
		}
		out, err := found.Down(result)
		if err != nil {
			return nil, fmt.Errorf("rollback %d→%d: %w", current, found.From, err)
		}
		result = out
		current = found.From
	}
	return result, nil
}

// IsCurrent reports whether the given version matches Current.
func IsCurrent(v SchemaVersion) bool { return v == Current }

// NeedsMigration reports whether a migration is needed.
func NeedsMigration(v SchemaVersion) bool { return v < Current }
