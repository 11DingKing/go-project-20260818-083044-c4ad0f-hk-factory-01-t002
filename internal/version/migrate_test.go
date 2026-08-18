package version

import (
	"encoding/json"
	"testing"
)

func TestMigrateTariff_V1ToV3(t *testing.T) {
	// Start with v1 data (no currency, no discount_rules)
	v1Data := []byte(`{"id":"tariff-1","version_number":1,"unit_price":"10.00","schema_version":1}`)

	registry := DefaultRegistry()

	result, err := registry.MigrateUp(v1Data, V1, Current)
	if err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}

	var migrated map[string]any
	if err := json.Unmarshal(result, &migrated); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// Should have currency added
	if migrated["currency"] != "CNY" {
		t.Fatalf("expected currency CNY, got %v", migrated["currency"])
	}

	// Should have discount_rules added
	if _, ok := migrated["discount_rules"]; !ok {
		t.Fatal("expected discount_rules to be added")
	}

	// Should be at current version
	if int(migrated["schema_version"].(float64)) != int(Current) {
		t.Fatalf("expected schema version %d, got %v", Current, migrated["schema_version"])
	}
}

func TestMigrateTariff_V1ToV2(t *testing.T) {
	v1Data := []byte(`{"id":"t1","schema_version":1}`)
	registry := DefaultRegistry()

	result, err := registry.MigrateUp(v1Data, V1, V2)
	if err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}

	var migrated map[string]any
	json.Unmarshal(result, &migrated)

	if migrated["currency"] != "CNY" {
		t.Fatalf("expected currency CNY, got %v", migrated["currency"])
	}
}

func TestMigrateTariff_Rollback(t *testing.T) {
	// Migrate up then down
	v1Data := []byte(`{"id":"t1","schema_version":1,"unit_price":"5.00"}`)
	registry := DefaultRegistry()

	// Migrate to current
	v3Data, err := registry.MigrateUp(v1Data, V1, Current)
	if err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}

	// Rollback to V1
	rolledBack, err := registry.MigrateDown(v3Data, Current, V1)
	if err != nil {
		t.Fatalf("MigrateDown: %v", err)
	}

	var result map[string]any
	json.Unmarshal(rolledBack, &result)

	// Currency should be removed
	if _, ok := result["currency"]; ok {
		t.Fatal("currency should have been removed on rollback")
	}
	if int(result["schema_version"].(float64)) != 1 {
		t.Fatalf("expected schema version 1 after rollback, got %v", result["schema_version"])
	}
}

func TestMigrateBill_V1ToV2(t *testing.T) {
	v1Data := []byte(`{"id":"bill-1","schema_version":1}`)
	registry := BillRegistry()

	result, err := registry.MigrateUp(v1Data, V1, V2)
	if err != nil {
		t.Fatalf("MigrateUp: %v", err)
	}

	var migrated map[string]any
	json.Unmarshal(result, &migrated)

	if _, ok := migrated["tariff_snapshot"]; !ok {
		t.Fatal("expected tariff_snapshot to be added")
	}
	if _, ok := migrated["night_overtime_declared"]; !ok {
		t.Fatal("expected night_overtime_declared to be added")
	}
}

func TestIsCurrent(t *testing.T) {
	if !IsCurrent(Current) {
		t.Fatal("Current should be current")
	}
	if IsCurrent(V1) {
		t.Fatal("V1 should not be current")
	}
}

func TestNeedsMigration(t *testing.T) {
	if NeedsMigration(Current) {
		t.Fatal("Current should not need migration")
	}
	if !NeedsMigration(V1) {
		t.Fatal("V1 should need migration")
	}
}

func TestMigrate_AlreadyAtTarget(t *testing.T) {
	data := []byte(`{"schema_version":3}`)
	registry := DefaultRegistry()

	result, err := registry.MigrateUp(data, Current, Current)
	if err != nil {
		t.Fatalf("MigrateUp same version: %v", err)
	}
	if string(result) != string(data) {
		t.Fatal("expected data unchanged when already at target")
	}
}

func TestMigrate_InvalidSourceVersion(t *testing.T) {
	registry := DefaultRegistry()

	// Try to migrate from a version higher than target
	_, err := registry.MigrateUp([]byte(`{}`), Current, V1)
	if err == nil {
		t.Fatal("expected error for src > target")
	}
}

func TestMigrate_NoMigrationPath(t *testing.T) {
	registry := NewRegistry()

	// No migrations registered for this version
	_, err := registry.MigrateUp([]byte(`{}`), SchemaVersion(99), Current)
	if err == nil {
		t.Fatal("expected error for no migration path")
	}
}

func TestMigrate_DuplicateRegistration(t *testing.T) {
	registry := NewRegistry()
	registry.Register(&Migration{From: V1, To: V2, Up: func(b []byte) ([]byte, error) { return b, nil }})

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic on duplicate registration")
		}
	}()

	registry.Register(&Migration{From: V1, To: V2, Up: func(b []byte) ([]byte, error) { return b, nil }})
}
