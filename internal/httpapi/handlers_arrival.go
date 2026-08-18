package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleRegisterArrival(w http.ResponseWriter, r *http.Request) {
	var req RegisterArrivalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}

	if req.ShipName == "" || req.VoyageNumber == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "ship_name and voyage_number required", "")
		return
	}

	arrivalTime, err := parseTime(req.ArrivalTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid arrival_time format", "arrival_time")
		return
	}

	var nightStart, nightEnd *time.Time
	if req.NightOTStart != nil {
		t, err := parseTime(*req.NightOTStart)
		if err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid night_ot_start format", "night_ot_start")
			return
		}
		nightStart = &t
	}
	if req.NightOTEnd != nil {
		t, err := parseTime(*req.NightOTEnd)
		if err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid night_ot_end format", "night_ot_end")
			return
		}
		nightEnd = &t
	}

	result, err := s.deps.IngestSvc.RegisterArrival(
		req.ShipName, req.VoyageNumber, req.ShipOperatorID, req.IMO,
		arrivalTime, req.DeclaredNightOT, nightStart, nightEnd, req.RegisteredBy,
	)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListArrivals(w http.ResponseWriter, r *http.Request) {
	pageSize, cursor := parsePageParams(r)
	shipOpID := r.URL.Query().Get("ship_operator_id")

	result, nextCursor, hasMore, err := s.deps.IngestSvc.ListArrivals(shipOpID, pageSize, cursor)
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

func (s *Server) handleGetArrival(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.IngestSvc.GetArrival(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleConfirmArrival(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.IngestSvc.ConfirmArrival(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// toItems converts any slice-like to []any for JSON serialization.
func toItems(v any) []any {
	if v == nil {
		return []any{}
	}
	if items, ok := v.([]any); ok {
		return items
	}
	// Try reflection-free approach: marshal/unmarshal
	data, err := json.Marshal(v)
	if err != nil {
		return []any{}
	}
	var arr []any
	if json.Unmarshal(data, &arr) == nil {
		return arr
	}
	return []any{v}
}
