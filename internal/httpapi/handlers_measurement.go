package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleSubmitMeasurement(w http.ResponseWriter, r *http.Request) {
	var req SubmitMeasurementRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.SlipNumber == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "slip_number required", "")
		return
	}
	result, err := s.deps.IngestSvc.SubmitMeasurement(req)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListMeasurements(w http.ResponseWriter, r *http.Request) {
	pageSize, cursor := parsePageParams(r)
	result, nextCursor, hasMore, err := s.deps.IngestSvc.ListMeasurements(pageSize, cursor)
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

func (s *Server) handleGetMeasurement(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.IngestSvc.GetMeasurement(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAmendMeasurement(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	var req AmendMeasurementRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	result, err := s.deps.IngestSvc.AmendMeasurement(id, req.AmendedBy, req.ContainerCount, req.TEU, req.UnitPrice)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
