package audit

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
)

func setupAuditTest(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir + "/audit-test.db")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	clk := clock.Real()
	ig := idgen.New("test")
	logger := logging.New("error", "json")
	return NewService(store, ig, clk, logger)
}

func TestAudit_Record(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	rec, err := svc.Record(ctx, "user-1", domain.RoleSettlement,
		domain.ActionConfirm, "bill", "bill-001", "", `{"status":"confirmed"}`, "trace-1")
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	if rec.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if rec.ActorID != "user-1" {
		t.Fatalf("expected actor_id user-1, got %s", rec.ActorID)
	}
	if rec.Action != domain.ActionConfirm {
		t.Fatalf("expected action confirm, got %s", rec.Action)
	}
}

func TestAudit_QueryByEntity(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		_, err := svc.Record(ctx, fmt.Sprintf("user-%d", i), domain.RoleTerminalOp,
			domain.ActionSubmit, "measurement", fmt.Sprintf("meas-%d", i), "", "", "")
		if err != nil {
			t.Fatalf("Record %d: %v", i, err)
		}
	}

	records, total, err := svc.QueryByEntity("measurement", "meas-2", 10, 0)
	if err != nil {
		t.Fatalf("QueryByEntity: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 record, got %d", total)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if records[0].EntityID != "meas-2" {
		t.Fatalf("expected entity_id meas-2, got %s", records[0].EntityID)
	}
}

func TestAudit_QueryByActor(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		_, _ = svc.Record(ctx, "operator-1", domain.RoleShipOperator,
			domain.ActionRegister, "arrival", fmt.Sprintf("arr-%d", i), "", "", "")
	}
	for i := 0; i < 2; i++ {
		_, _ = svc.Record(ctx, "operator-2", domain.RoleShipOperator,
			domain.ActionRegister, "arrival", fmt.Sprintf("arr-%d", i+3), "", "", "")
	}

	records, total, err := svc.QueryByActor("operator-1", 10, 0)
	if err != nil {
		t.Fatalf("QueryByActor: %v", err)
	}
	if total != 3 {
		t.Fatalf("expected 3 records for operator-1, got %d", total)
	}
	if len(records) != 3 {
		t.Fatalf("expected 3 records, got %d", len(records))
	}
}

func TestAudit_QueryWithTimeRange(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	now := time.Now()
	_, _ = svc.Record(ctx, "user-1", domain.RoleSettlement,
		domain.ActionGenerate, "bill", "bill-1", "", "", "")

	// Query from 1 hour ago to 1 hour from now
	records, total, err := svc.Query("", "", "", "",
		now.Add(-1*time.Hour), now.Add(1*time.Hour), 10, 0)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 record in time range, got %d", total)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
}

func TestAudit_QueryWithPagination(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	for i := 0; i < 25; i++ {
		_, _ = svc.Record(ctx, "user-1", domain.RoleSettlement,
			domain.ActionGenerate, "bill", fmt.Sprintf("bill-%d", i), "", "", "")
	}

	// Page 1: 10 items, offset 0
	records, total, err := svc.Query("", "", "", "", time.Time{}, time.Time{}, 10, 0)
	if err != nil {
		t.Fatalf("Query page 1: %v", err)
	}
	if total != 25 {
		t.Fatalf("expected total 25, got %d", total)
	}
	if len(records) != 10 {
		t.Fatalf("expected 10 records on page 1, got %d", len(records))
	}

	// Page 2: 10 items, offset 10
	records, _, err = svc.Query("", "", "", "", time.Time{}, time.Time{}, 10, 10)
	if err != nil {
		t.Fatalf("Query page 2: %v", err)
	}
	if len(records) != 10 {
		t.Fatalf("expected 10 records on page 2, got %d", len(records))
	}

	// Page 3: 5 items, offset 20
	records, _, err = svc.Query("", "", "", "", time.Time{}, time.Time{}, 10, 20)
	if err != nil {
		t.Fatalf("Query page 3: %v", err)
	}
	if len(records) != 5 {
		t.Fatalf("expected 5 records on page 3, got %d", len(records))
	}
}

func TestAudit_RecordChange(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	rec, err := svc.RecordChange(ctx, "user-1", domain.RoleSettlement,
		domain.ActionConfirm, "bill", "bill-1",
		`{"status":"pending_review"}`, `{"status":"confirmed"}`)
	if err != nil {
		t.Fatalf("RecordChange: %v", err)
	}

	if rec.Before != `{"status":"pending_review"}` {
		t.Fatalf("unexpected before: %s", rec.Before)
	}
	if rec.After != `{"status":"confirmed"}` {
		t.Fatalf("unexpected after: %s", rec.After)
	}
}

func TestAudit_RecordSimple(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	rec, err := svc.RecordSimple(ctx, "system", domain.RoleSystem,
		domain.ActionSnapshot, "snapshot", "snap-1")
	if err != nil {
		t.Fatalf("RecordSimple: %v", err)
	}

	if rec.ActorRole != domain.RoleSystem {
		t.Fatalf("expected role system, got %s", rec.ActorRole)
	}
	if rec.Before != "" || rec.After != "" {
		t.Fatal("expected empty before/after for simple record")
	}
}

func TestAudit_ConcurrentInserts(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	errCh := make(chan error, 10)

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := svc.Record(ctx, fmt.Sprintf("user-%d", n), domain.RoleTerminalOp,
				domain.ActionSubmit, "measurement", fmt.Sprintf("meas-%d", n), "", "", "")
			if err != nil {
				errCh <- err
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent insert error: %v", err)
		}
	}

	records, total, _ := svc.Query("", "", "", "", time.Time{}, time.Time{}, 100, 0)
	if total != 10 {
		t.Fatalf("expected 10 records, got %d", total)
	}
	if len(records) != 10 {
		t.Fatalf("expected 10 records returned, got %d", len(records))
	}
}

func TestAudit_QueryByAction(t *testing.T) {
	svc := setupAuditTest(t)
	ctx := context.Background()

	_, _ = svc.Record(ctx, "u1", domain.RoleSettlement, domain.ActionGenerate, "bill", "b1", "", "", "")
	_, _ = svc.Record(ctx, "u2", domain.RoleSettlement, domain.ActionConfirm, "bill", "b2", "", "", "")
	_, _ = svc.Record(ctx, "u3", domain.RoleSettlement, domain.ActionGenerate, "bill", "b3", "", "", "")

	records, total, err := svc.Query("", "", "", "generate", time.Time{}, time.Time{}, 10, 0)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if total != 2 {
		t.Fatalf("expected 2 generate actions, got %d", total)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
}
