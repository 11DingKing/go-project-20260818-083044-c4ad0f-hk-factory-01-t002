package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

func (s *Server) buildRouter() *chi.Mux {
	r := chi.NewRouter()

	// Global middleware
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(RecoveryMiddleware(s.logger))
	r.Use(LoggingMiddleware(s.logger))
	r.Use(CORSMiddleware)
	r.Use(ContentTypeMiddleware)

	// Health check
	r.Get("/healthz", s.handleHealth)

	// API v1 routes
	r.Route("/api/v1", func(r chi.Router) {
		// Arrivals
		r.Post("/arrivals", s.handleRegisterArrival)
		r.Get("/arrivals", s.handleListArrivals)
		r.Get("/arrivals/{id}", s.handleGetArrival)
		r.Post("/arrivals/{id}/confirm", s.handleConfirmArrival)

		// Measurements
		r.Post("/measurements", s.handleSubmitMeasurement)
		r.Get("/measurements", s.handleListMeasurements)
		r.Get("/measurements/{id}", s.handleGetMeasurement)
		r.Post("/measurements/{id}/amend", s.handleAmendMeasurement)

		// Tariffs
		r.Post("/tariffs", s.handleCreateTariff)
		r.Get("/tariffs", s.handleListTariffs)
		r.Get("/tariffs/{id}", s.handleGetTariff)
		r.Post("/tariffs/{id}/activate", s.handleActivateTariff)

		// Bills
		r.Post("/bills/generate", s.handleGenerateBill)
		r.Get("/bills", s.handleListBills)
		r.Get("/bills/{id}", s.handleGetBill)
		r.Post("/bills/{id}/submit", s.handleSubmitBill)
		r.Post("/bills/{id}/confirm", s.handleConfirmBill)
		r.Post("/bills/{id}/dispute", s.handleDisputeBill)
		r.Post("/bills/{id}/reverse", s.handleReverseBill)

		// Batch billing
		r.Post("/billing/batch", s.handleBatchBilling)

		// Reconciliations
		r.Get("/reconciliations", s.handleListRecons)
		r.Get("/reconciliations/{id}", s.handleGetRecon)
		r.Post("/reconciliations/{id}/adjudicate", s.handleAdjudicate)

		// Journal (double-entry ledger)
		r.Post("/journal/post", s.handleJournalPost)
		r.Post("/journal/reverse", s.handleJournalReverse)
		r.Get("/journal/entries", s.handleJournalList)
		r.Get("/journal/entries/{id}", s.handleJournalGet)
		r.Get("/journal/totals", s.handleJournalTotals)

		// Settlement cycles
		r.Post("/settlement/cycles", s.handleSettlementOpen)
		r.Get("/settlement/cycles", s.handleSettlementList)
		r.Get("/settlement/cycles/{id}", s.handleSettlementGet)
		r.Post("/settlement/cycles/{id}/reconcile", s.handleSettlementReconcile)
		r.Post("/settlement/cycles/{id}/close", s.handleSettlementClose)

		// Subscription
		r.Get("/subscribe", s.handleSubscribe)

		// Audit
		r.Get("/audit", s.handleQueryAudit)
	})

	return r
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, HealthResponse{
		Status: "ok",
		Time:   "",
	})
}
