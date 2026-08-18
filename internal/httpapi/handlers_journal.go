package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// PostJournalRequest posts (or replays) a journal entry for a confirmed bill.
type PostJournalRequest struct {
	BillID   string `json:"bill_id"`
	PostedBy string `json:"posted_by"`
}

// ReverseJournalRequest reverses the entry posted for a bill.
type ReverseJournalRequest struct {
	BillID     string `json:"bill_id"`
	Reason     string `json:"reason"`
	ReversedBy string `json:"reversed_by"`
}

func (s *Server) handleJournalPost(w http.ResponseWriter, r *http.Request) {
	var req PostJournalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.BillID == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "bill_id required", "")
		return
	}
	result, err := s.deps.JournalSvc.PostForBill(req.BillID, req.PostedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleJournalReverse(w http.ResponseWriter, r *http.Request) {
	var req ReverseJournalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.BillID == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "bill_id required", "")
		return
	}
	result, err := s.deps.JournalSvc.ReverseForBill(req.BillID, req.Reason, req.ReversedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleJournalList(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	pageSize, _ := parsePageParams(r)
	offset := parseIntSafe(r.URL.Query().Get("offset"))
	entries, total, err := s.deps.JournalSvc.ListEntries(period, pageSize, offset)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, PaginatedResponse{
		Items: toItems(entries),
		Total: total,
	})
}

func (s *Server) handleJournalGet(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.JournalSvc.GetEntry(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleJournalTotals(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	if period == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "period required", "")
		return
	}
	result, err := s.deps.JournalSvc.PeriodTotals(period)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
