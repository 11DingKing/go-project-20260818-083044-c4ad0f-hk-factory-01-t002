package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleListRecons(w http.ResponseWriter, r *http.Request) {
	pageSize, cursor := parsePageParams(r)
	status := r.URL.Query().Get("status")

	var result any
	var nextCursor string
	var hasMore bool
	var err error

	if status != "" {
		result, nextCursor, hasMore, err = s.deps.LedgerSvc.ListReconsByStatus(status, pageSize, cursor)
	} else {
		result, nextCursor, hasMore, err = s.deps.LedgerSvc.ListAllRecons(pageSize, cursor)
	}

	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, PaginatedResponse{
		Items:      toItems(result),
		NextCursor: nextCursor,
		HasMore:    hasMore,
	})
}

func (s *Server) handleGetRecon(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.LedgerSvc.GetReconByID(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAdjudicate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req AdjudicateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	result, err := s.deps.LedgerSvc.AdjudicateDispute(id, req.AdjudicatedBy, req.Note, req.Result)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	if s.deps.StreamHandler == nil {
		writeError(w, http.StatusServiceUnavailable, "SUBSCRIPTION_UNAVAILABLE",
			"subscription streaming not configured", "")
		return
	}
	s.deps.StreamHandler.ServeHTTP(w, r)
}

func (s *Server) handleQueryAudit(w http.ResponseWriter, r *http.Request) {
	actorID := r.URL.Query().Get("actor_id")
	entityType := r.URL.Query().Get("entity_type")
	entityID := r.URL.Query().Get("entity_id")
	action := r.URL.Query().Get("action")
	pageSize, _ := parsePageParams(r)
	offset := parseIntSafe(r.URL.Query().Get("offset"))
	if pageSize <= 0 {
		pageSize = 20
	}

	fromStr := r.URL.Query().Get("from_time")
	toStr := r.URL.Query().Get("to_time")
	var fromTime, toTime time.Time
	if fromStr != "" {
		if t, err := time.Parse(time.RFC3339, fromStr); err == nil {
			fromTime = t
		}
	}
	if toStr != "" {
		if t, err := time.Parse(time.RFC3339, toStr); err == nil {
			toTime = t
		}
	}

	records, total, err := s.deps.AuditSvc.Query(actorID, entityType, entityID, action,
		fromTime, toTime, pageSize, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, PaginatedResponse{
		Items: toItems(records),
		Total: total,
	})
}

func (s *Server) handleBatchBilling(w http.ResponseWriter, r *http.Request) {
	var req BatchBillingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.Period == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "period required", "")
		return
	}
	if s.deps.BatchRunner.IsRunning() {
		writeError(w, http.StatusConflict, "BATCH_RUNNING",
			"batch billing already in progress", "")
		return
	}
	result, err := s.deps.BatchRunner.Run(req.Period, req.GeneratedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
