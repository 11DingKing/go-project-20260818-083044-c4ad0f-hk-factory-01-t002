package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// OpenCycleRequest opens a settlement cycle for a period.
type OpenCycleRequest struct {
	Period   string `json:"period"`
	Currency string `json:"currency"`
	OpenedBy string `json:"opened_by"`
}

// ReconcileCycleRequest triggers reconciliation for a cycle.
type ReconcileCycleRequest struct {
	ReconciledBy string `json:"reconciled_by"`
}

// CloseCycleRequest finalises a reconciled cycle.
type CloseCycleRequest struct {
	ClosedBy string `json:"closed_by"`
}

func (s *Server) handleSettlementOpen(w http.ResponseWriter, r *http.Request) {
	var req OpenCycleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.Period == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "period required", "")
		return
	}
	if req.Currency == "" {
		req.Currency = "CNY"
	}
	result, err := s.deps.SettlementSvc.Open(req.Period, req.Currency, req.OpenedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleSettlementList(w http.ResponseWriter, r *http.Request) {
	pageSize, cursor := parsePageParams(r)
	status := r.URL.Query().Get("status")
	result, nextCursor, hasMore, err := s.deps.SettlementSvc.List(status, pageSize, cursor)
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

func (s *Server) handleSettlementGet(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.SettlementSvc.Get(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSettlementReconcile(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	var req ReconcileCycleRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	result, err := s.deps.SettlementSvc.Reconcile(id, req.ReconciledBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSettlementClose(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	var req CloseCycleRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	result, err := s.deps.SettlementSvc.Close(id, req.ClosedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
