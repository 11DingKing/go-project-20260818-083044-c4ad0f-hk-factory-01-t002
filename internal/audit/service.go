package audit

import (
	"context"
	"fmt"
	"sync"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
)

// Service records and queries audit entries.
// Who did what, when, to which entity — every change is traceable.
type Service struct {
	store  *Store
	idgen  *idgen.Generator
	clock  clock.Clock
	logger *logging.Logger
	mu     sync.Mutex
}

func NewService(store *Store, ig *idgen.Generator, clk clock.Clock, logger *logging.Logger) *Service {
	return &Service{
		store:  store,
		idgen:  ig,
		clock:  clk,
		logger: logger,
	}
}

// Record creates and persists an audit entry.
func (s *Service) Record(ctx context.Context, actorID string, role domain.ActorRole,
	action domain.ActionType, entityType, entityID string,
	before, after string, traceID string) (*domain.AuditRecord, error) {

	ar := &domain.AuditRecord{
		ID:         s.idgen.NewID("audit"),
		ActorID:    actorID,
		ActorRole:  role,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Before:     before,
		After:      after,
		TraceID:    traceID,
		Timestamp:  s.clock.Now(),
	}

	rec := &AuditRecord{
		ID:            ar.ID,
		ActorID:       ar.ActorID,
		ActorRole:     string(ar.ActorRole),
		Action:        string(ar.Action),
		EntityType:    ar.EntityType,
		EntityID:      ar.EntityID,
		Before:        ar.Before,
		After:         ar.After,
		TraceID:       ar.TraceID,
		CorrelationID: traceID,
		Timestamp:     ar.Timestamp.Unix(),
	}

	if err := s.store.Insert(rec); err != nil {
		return nil, fmt.Errorf("store audit record: %w", err)
	}

	s.logger.Debug().Str("audit_id", ar.ID).Str("action", string(action)).
		Str("entity", entityID).Msg("audit recorded")
	return ar, nil
}

// Query retrieves audit records with filters and pagination.
func (s *Service) Query(actorID, entityType, entityID, action string,
	fromTime, toTime time.Time, limit, offset int) ([]*domain.AuditRecord, int, error) {

	opts := QueryOpts{
		ActorID:    actorID,
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		Limit:      limit,
		Offset:     offset,
	}
	if !fromTime.IsZero() {
		opts.FromTime = fromTime.Unix()
	}
	if !toTime.IsZero() {
		opts.ToTime = toTime.Unix()
	}

	records, total, err := s.store.Query(opts)
	if err != nil {
		return nil, 0, fmt.Errorf("query audit: %w", err)
	}

	result := make([]*domain.AuditRecord, 0, len(records))
	for _, r := range records {
		ar := &domain.AuditRecord{
			ID:         r.ID,
			ActorID:    r.ActorID,
			ActorRole:  domain.ActorRole(r.ActorRole),
			Action:     domain.ActionType(r.Action),
			EntityType: r.EntityType,
			EntityID:   r.EntityID,
			Before:     r.Before,
			After:      r.After,
			TraceID:    r.TraceID,
			Timestamp:  time.Unix(r.Timestamp, 0),
		}
		result = append(result, ar)
	}

	return result, total, nil
}

// Close closes the audit store.
func (s *Service) Close() error {
	return s.store.Close()
}

// QueryByEntity retrieves all audit records for a specific entity.
func (s *Service) QueryByEntity(entityType, entityID string, limit, offset int) ([]*domain.AuditRecord, int, error) {
	return s.Query("", entityType, entityID, "", time.Time{}, time.Time{}, limit, offset)
}

// QueryByActor retrieves all audit records by a specific actor.
func (s *Service) QueryByActor(actorID string, limit, offset int) ([]*domain.AuditRecord, int, error) {
	return s.Query(actorID, "", "", "", time.Time{}, time.Time{}, limit, offset)
}

// RecordSimple is a convenience method for simple audit entries.
func (s *Service) RecordSimple(ctx context.Context, actorID string, role domain.ActorRole,
	action domain.ActionType, entityType, entityID string) (*domain.AuditRecord, error) {
	return s.Record(ctx, actorID, role, action, entityType, entityID, "", "", "")
}

// RecordChange records a before/after state change.
func (s *Service) RecordChange(ctx context.Context, actorID string, role domain.ActorRole,
	action domain.ActionType, entityType, entityID, beforeJSON, afterJSON string) (*domain.AuditRecord, error) {
	return s.Record(ctx, actorID, role, action, entityType, entityID, beforeJSON, afterJSON, "")
}
