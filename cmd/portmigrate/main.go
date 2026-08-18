package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"portops/internal/version"
)

// portmigrate is a CLI tool for schema version inspection and migration.
// It can list registered migrations, migrate data files, and verify versions.
func main() {
	dataDir := flag.String("data-dir", "./data", "data directory")
	verFlag := flag.Bool("version", false, "print current schema version")
	listFlag := flag.Bool("list", false, "list registered migrations")
	migrateFlag := flag.String("migrate", "", "migrate a JSON file (path) to current version")
	checkFlag := flag.Bool("check", false, "check data directory for migration needs")
	flag.Parse()

	if *verFlag {
		fmt.Printf("Current schema version: %d\n", version.Current)
		return
	}

	if *listFlag {
		listMigrations()
		return
	}

	if *migrateFlag != "" {
		migrateFile(*migrateFlag)
		return
	}

	if *checkFlag {
		checkDataDir(*dataDir)
		return
	}

	flag.Usage()
	os.Exit(1)
}

func listMigrations() {
	registry := version.DefaultRegistry()
	fmt.Println("Tariff migrations:")
	fmt.Println("  V1 → V2: Add currency field")
	fmt.Println("  V2 → V3: Add discount_rules array")
	fmt.Printf("  Current version: %d\n", version.Current)

	billReg := version.BillRegistry()
	fmt.Println("\nBill migrations:")
	fmt.Println("  V1 → V2: Add tariff_snapshot and night_overtime_declared")
	fmt.Printf("  Current version: %d\n", version.Current)

	_ = registry
	_ = billReg
}

func migrateFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read file: %v\n", err)
		os.Exit(1)
	}

	// Detect version from data
	var meta struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		fmt.Fprintf(os.Stderr, "parse JSON: %v\n", err)
		os.Exit(1)
	}

	fromVersion := meta.SchemaVersion
	if fromVersion == 0 {
		fromVersion = 1
	}

	if fromVersion >= int(version.Current) {
		fmt.Printf("File is already at version %d (current: %d)\n", fromVersion, version.Current)
		return
	}

	registry := version.DefaultRegistry()
	migrated, err := registry.MigrateUp(data, version.SchemaVersion(fromVersion), version.Current)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migration failed: %v\n", err)
		os.Exit(1)
	}

	// Write migrated data back
	outPath := path + ".migrated"
	if err := os.WriteFile(outPath, migrated, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write migrated file: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Migrated %s: v%d → v%d\n", path, fromVersion, version.Current)
	fmt.Printf("Output written to: %s\n", outPath)
}

func checkDataDir(dataDir string) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read data dir: %v\n", err)
		os.Exit(1)
	}

	needsMigration := 0
	totalFiles := 0

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		path := filepath.Join(dataDir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		var meta struct {
			SchemaVersion int `json:"schema_version"`
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}

		totalFiles++
		if version.NeedsMigration(version.SchemaVersion(meta.SchemaVersion)) {
			needsMigration++
			fmt.Printf("  %s: v%d (needs migration to v%d)\n",
				entry.Name(), meta.SchemaVersion, version.Current)
		}
	}

	if totalFiles == 0 {
		fmt.Println("No JSON data files found.")
		return
	}

	fmt.Printf("\nTotal files: %d, Needs migration: %d\n", totalFiles, needsMigration)
	if needsMigration == 0 {
		fmt.Println("All files are at the current schema version.")
	}
}
