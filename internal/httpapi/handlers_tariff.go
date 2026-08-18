package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleCreateTariff(w http.ResponseWriter, r *http.Request) {
	var req CreateTariffRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body", "")
		return
	}
	if req.RateType == "" || req.UnitPrice == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "rate_type and unit_price required", "")
		return
	}
	result, err := s.deps.TariffSvc.Create(req.RateType, req.UnitPrice, req.Currency,
		req.EffectiveFrom, req.MaintainedBy)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListTariffs(w http.ResponseWriter, r *http.Request) {
	result, err := s.deps.TariffSvc.ListAll()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, PaginatedResponse{
		Items: toItems(result),
		Total: len(toItems(result)),
	})
}

func (s *Server) handleGetTariff(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	result, err := s.deps.TariffSvc.GetByID(id)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleActivateTariff(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "id required", "")
		return
	}
	var req struct {
		ActorID string `json:"actor_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ActorID == "" {
		req.ActorID = "tariff_office"
	}
	result, err := s.deps.TariffSvc.Activate(id, req.ActorID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
