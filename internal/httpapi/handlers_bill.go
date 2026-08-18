package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleGenerateBill(w http.ResponseWriter, r *http.Request) {
	var req GenerateBillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.ShipName == "" || req.VoyageNumber == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "ship_name and voyage_number required", "")
		return
	}
	result, err := s.deps.BillingSvc.GenerateBill(req.ShipName, req.VoyageNumber,
		req.ShipOperatorID, req.Period, req.GeneratedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListBills(w http.ResponseWriter, r *http.Request) {
	pageSize, cursor := parsePageParams(r)
	status := r.URL.Query().Get("status")
	period := r.URL.Query().Get("period")
	opID := r.URL.Query().Get("ship_operator_id")

	var result any
	var nextCursor string
	var hasMore bool
	var err error

	if status != "" {
		result, nextCursor, hasMore, err = s.deps.BillingSvc.ListByStatus(status, pageSize, cursor)
	} else if period != "" {
		result, nextCursor, hasMore, err = s.deps.BillingSvc.ListByPeriod(period, pageSize, cursor)
	} else if opID != "" {
		result, nextCursor, hasMore, err = s.deps.BillingSvc.ListByShipOperator(opID, pageSize, cursor)
	} else {
		result, nextCursor, hasMore, err = s.deps.BillingSvc.ListByStatus("", pageSize, cursor)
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

func (s *Server) handleGetBill(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.BillingSvc.GetByID(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSubmitBill(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req SubmitBillRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	result, err := s.deps.BillingSvc.SubmitForReview(id, req.SubmittedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleConfirmBill(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req ConfirmBillRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	result, err := s.deps.BillingSvc.ConfirmBill(id, req.ConfirmedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleDisputeBill(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req DisputeBillRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	result, err := s.deps.LedgerSvc.DisputeBill(id, req.DisputedBy, req.Reason)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleReverseBill(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req ReverseBillRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	result, err := s.deps.BillingSvc.ReverseBill(id, req.ReversedBy, req.Reason)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
