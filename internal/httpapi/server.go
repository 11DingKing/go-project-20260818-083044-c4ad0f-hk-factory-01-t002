package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"portops/internal/config"
	"portops/internal/logging"
)

// Server holds all services and the HTTP server.
type Server struct {
	cfg        *config.Config
	logger     *logging.Logger
	router     *chi.Mux
	httpServer *http.Server
	deps       *Deps
}

// Deps holds the service dependencies injected into the HTTP layer.
type Deps struct {
	IngestSvc     IngestService
	TariffSvc     TariffService
	BillingSvc    BillingService
	LedgerSvc     LedgerService
	AuditSvc      AuditService
	JournalSvc    JournalService
	SettlementSvc SettlementService
	Broker        BrokerService
	BatchRunner   BatchService
	StreamHandler http.Handler
}

// Interfaces for dependency injection (keeps httpapi decoupled from implementations)
type IngestService interface {
	RegisterArrival(shipName, voyage, shipOpID, imo string, arrivalTime time.Time,
		declaredNightOT bool, nightOTStart, nightOTEnd *time.Time,
		registeredBy string) (any, error)
	ConfirmArrival(id string) (any, error)
	SubmitMeasurement(m any) (any, error)
	AmendMeasurement(id, amendedBy string, containerCount, teu int, unitPrice string) (any, error)
	ListArrivals(shipOpID string, limit int, cursor string) (any, string, bool, error)
	GetArrival(id string) (any, error)
	ListMeasurements(limit int, cursor string) (any, string, bool, error)
	GetMeasurement(id string) (any, error)
}

type TariffService interface {
	Create(rateType, unitPrice, currency, effectiveFrom, maintainedBy string) (any, error)
	Activate(id, actorID string) (any, error)
	GetByID(id string) (any, error)
	ListAll() (any, error)
}

type BillingService interface {
	GenerateBill(shipName, voyage, shipOpID, period, generatedBy string) (any, error)
	GetByID(id string) (any, error)
	ListByShipOperator(opID string, limit int, cursor string) (any, string, bool, error)
	ListByStatus(status string, limit int, cursor string) (any, string, bool, error)
	ListByPeriod(period string, limit int, cursor string) (any, string, bool, error)
	SubmitForReview(billID, submittedBy string) (any, error)
	ConfirmBill(billID, confirmedBy string) (any, error)
	ReverseBill(billID, reversedBy, reason string) (any, error)
}

type LedgerService interface {
	DisputeBill(billID, disputedBy, reason string) (any, error)
	AdjudicateDispute(reconID, adjudicatedBy, note, result string) (any, error)
	GetReconByID(id string) (any, error)
	ListReconsByStatus(status string, limit int, cursor string) (any, string, bool, error)
	ListAllRecons(limit int, cursor string) (any, string, bool, error)
}

type AuditService interface {
	Query(actorID, entityType, entityID, action string,
		fromTime, toTime time.Time, limit, offset int) (any, int, error)
}

// JournalService exposes the double-entry ledger over HTTP.
type JournalService interface {
	PostForBill(billID, postedBy string) (any, error)
	ReverseForBill(billID, reason, reversedBy string) (any, error)
	GetEntry(id string) (any, error)
	ListEntries(period string, limit, offset int) (any, int, error)
	PeriodTotals(period string) (any, error)
}

// SettlementService exposes settlement-cycle reconciliation over HTTP.
type SettlementService interface {
	Open(period, currency, openedBy string) (any, error)
	Reconcile(cycleID, reconciledBy string) (any, error)
	Close(cycleID, closedBy string) (any, error)
	Get(cycleID string) (any, error)
	List(status string, limit int, cursor string) (any, string, bool, error)
}

type BrokerService interface {
	LatestOffset() int64
	SubscriberCount() int
}

type BatchService interface {
	Run(period, generatedBy string) (any, error)
	IsRunning() bool
}

func NewServer(cfg *config.Config, deps *Deps, logger *logging.Logger) *Server {
	s := &Server{
		cfg:    cfg,
		logger: logger,
		deps:   deps,
	}
	s.router = s.buildRouter()
	s.httpServer = &http.Server{
		Addr:         "",
		Handler:      s.router,
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
		IdleTimeout:  cfg.HTTP.IdleTimeout,
	}
	return s
}

// ListenAddr returns the listen address.
func (s *Server) ListenAddr() string {
	return ":" + itoa(s.cfg.HTTP.Port)
}

// Start begins listening for HTTP requests.
func (s *Server) Start() error {
	s.httpServer.Addr = s.ListenAddr()
	s.logger.Info().Str("addr", s.httpServer.Addr).Msg("HTTP server starting")
	return s.httpServer.ListenAndServe()
}

// Shutdown gracefully shuts down the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info().Msg("HTTP server shutting down")
	return s.httpServer.Shutdown(ctx)
}

// Handler returns the root HTTP handler (for testing).
func (s *Server) Handler() http.Handler {
	return s.router
}

// StartWithListener starts the server on a specific listener (for testing).
func (s *Server) StartWithListener(addr string) error {
	s.httpServer.Addr = addr
	return s.httpServer.ListenAndServe()
}

// ServeHTTP implements http.Handler directly.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// ErrServerClosed is returned when the server is shut down.
var ErrServerClosed = errors.New("server closed")

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	buf := make([]byte, 0, 10)
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	if neg {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}
