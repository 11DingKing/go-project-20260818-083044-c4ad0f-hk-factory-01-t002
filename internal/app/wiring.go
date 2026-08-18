package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"portops/internal/account"
	"portops/internal/audit"
	"portops/internal/billing"
	"portops/internal/clock"
	"portops/internal/config"
	"portops/internal/daemon"
	"portops/internal/domain"
	"portops/internal/httpapi"
	"portops/internal/idgen"
	"portops/internal/ingest"
	"portops/internal/journal"
	"portops/internal/ledger"
	"portops/internal/logging"
	"portops/internal/settlement"
	"portops/internal/storage"
	"portops/internal/subscr"
	"portops/internal/tariff"
)

// Container holds all wired services and their dependencies.
type Container struct {
	Engine        *storage.Engine
	AuditStore    *audit.Store
	Chart         *account.Chart
	JournalStore  *journal.Store
	JournalSvc    *journal.Service
	SettlementSvc *settlement.Service
	IngestSvc     *ingest.Service
	TariffSvc     *tariff.Service
	BillingSvc    *billing.Service
	LedgerSvc     *ledger.Service
	AuditSvc      *audit.Service
	Broker        *subscr.Broker
	BatchRunner   *billing.BatchRunner
	ReversalSvc   *billing.ReversalService
	Daemon        *daemon.Daemon
	StreamHandler http.Handler
}

// Wire creates all services and wires them together.
func Wire(cfg *config.Config, clk clock.Clock, logger *logging.Logger) (*Container, error) {
	// Open storage engine (self-built WAL + snapshot store)
	engine, err := storage.Open(cfg.Storage.DataDir, cfg.Storage.WALSync, clk)
	if err != nil {
		return nil, fmt.Errorf("open storage: %w", err)
	}

	// Open audit store (SQLite)
	auditPath := cfg.Storage.DataDir + "/audit.db"
	auditStore, err := audit.NewStore(auditPath)
	if err != nil {
		engine.Close()
		return nil, fmt.Errorf("open audit store: %w", err)
	}

	// Chart of accounts for the double-entry journal.
	chart := account.NewChart()

	// Journal store (SQLite) — multi-step writes use explicit BeginTx.
	journalPath := cfg.Storage.DataDir + "/journal.db"
	journalStore, err := journal.NewStore(journalPath)
	if err != nil {
		engine.Close()
		auditStore.Close()
		return nil, fmt.Errorf("open journal store: %w", err)
	}

	// ID generator
	ig := idgen.New("portops-01")

	// Create services
	ingestSvc := ingest.NewService(engine, ig, clk, logger,
		cfg.Ingest.DeliveryDir, cfg.Ingest.QuarantineDir)

	tariffRepo := tariff.NewRepository(engine)
	tariffSvc := tariff.NewService(tariffRepo, ig, clk, logger)

	pricer := billing.NewPricer()
	billRepo := billing.NewRepository(engine)
	billingSvc := billing.NewService(billRepo, tariffSvc, pricer, clk, ig, logger)

	ledgerRepo := ledger.NewRepository(engine)
	ledgerSvc := ledger.NewService(ledgerRepo, ig, clk, logger)

	auditSvc := audit.NewService(auditStore, ig, clk, logger)
	journalSvc := journal.NewService(journalStore, chart, ig, clk, logger)

	broker := subscr.NewBroker(cfg.Subscription.BufferSize, clk, logger)
	streamHandler := subscr.NewStreamHandler(broker)

	// Wire cross-service dependencies
	billingSvc.SetMeasurementReader(ingestSvc.MeasRepo())
	billingSvc.SetArrivalReader(ingestSvc.ArrivalRepo())
	// Confirming a bill posts a receivable entry; reversing posts a counter-entry.
	// This is the cross-package billing -> journal chain (best-effort).
	billingSvc.SetJournalPoster(journalPosterAdapter{svc: journalSvc})
	ledgerSvc.SetBillReader(billingSvc)
	ledgerSvc.SetBillWriter(billWriterAdapter{billingSvc})

	// Settlement reconciliation: reads confirmed bills and posted journal totals.
	settlementSvc := settlement.NewService(engine, ig, clk, logger)
	settlementSvc.SetBillReader(settlementBillReaderAdapter{svc: billingSvc})
	settlementSvc.SetTotaller(journalSvc) // journal.Service implements PeriodTotals

	batchRunner := billing.NewBatchRunner(billingSvc, clk, logger)
	reversalSvc := billing.NewReversalService(billRepo, pricer, ig, clk, logger)

	// Daemon
	dmn := daemon.New(cfg, engine, clk, logger)
	dmn.SetScanner(ingestSvc)
	dmn.SetTimeoutChecker(reversalSvc)

	return &Container{
		Engine:        engine,
		AuditStore:    auditStore,
		Chart:         chart,
		JournalStore:  journalStore,
		JournalSvc:    journalSvc,
		SettlementSvc: settlementSvc,
		IngestSvc:     ingestSvc,
		TariffSvc:     tariffSvc,
		BillingSvc:    billingSvc,
		LedgerSvc:     ledgerSvc,
		AuditSvc:      auditSvc,
		Broker:        broker,
		BatchRunner:   batchRunner,
		ReversalSvc:   reversalSvc,
		Daemon:        dmn,
		StreamHandler: streamHandler,
	}, nil
}

// billWriterAdapter adapts billing.Service to ledger.BillWriter.
type billWriterAdapter struct{ svc *billing.Service }

func (a billWriterAdapter) SaveBill(b *domain.Bill) error {
	return a.svc.SaveBill(b)
}

// HTTPDeps creates the HTTP API dependency injection struct.
func (c *Container) HTTPDeps() *httpapi.Deps {
	return &httpapi.Deps{
		IngestSvc:     &ingestAdapter{svc: c.IngestSvc},
		TariffSvc:     &tariffAdapter{svc: c.TariffSvc},
		BillingSvc:    &billingAdapter{svc: c.BillingSvc},
		LedgerSvc:     &ledgerAdapter{svc: c.LedgerSvc},
		AuditSvc:      &auditAdapter{svc: c.AuditSvc},
		JournalSvc:    &journalAdapter{svc: c.JournalSvc, bills: c.BillingSvc},
		SettlementSvc: &settlementAdapter{svc: c.SettlementSvc},
		Broker:        &brokerAdapter{broker: c.Broker},
		BatchRunner:   &batchAdapter{runner: c.BatchRunner, ingest: c.IngestSvc, billing: c.BillingSvc},
		StreamHandler: c.StreamHandler,
	}
}

// Close shuts down all resources.
func (c *Container) Close() {
	c.Broker.Close()
	c.AuditStore.Close()
	c.JournalStore.Close()
	c.Engine.Close()
}

// --- Adapters ---

type ingestAdapter struct{ svc *ingest.Service }

func (a *ingestAdapter) RegisterArrival(shipName, voyage, shipOpID, imo string,
	arrivalTime time.Time, declaredNightOT bool,
	nightOTStart, nightOTEnd *time.Time, registeredBy string) (any, error) {
	return a.svc.RegisterArrival(shipName, voyage, shipOpID, imo, arrivalTime,
		declaredNightOT, nightOTStart, nightOTEnd, registeredBy)
}

func (a *ingestAdapter) ConfirmArrival(id string) (any, error) {
	return a.svc.ConfirmArrival(id)
}

func (a *ingestAdapter) SubmitMeasurement(m any) (any, error) {
	req, ok := m.(httpapi.SubmitMeasurementRequest)
	if !ok {
		return nil, fmt.Errorf("invalid measurement request type")
	}
	eventTime, err := time.Parse(time.RFC3339, req.EventTime)
	if err != nil {
		return nil, fmt.Errorf("invalid event_time: %w", err)
	}
	measurement := &domain.OperationMeasurement{
		SlipNumber:      req.SlipNumber,
		ShipName:        req.ShipName,
		VoyageNumber:    req.VoyageNumber,
		TerminalOpID:    req.TerminalOpID,
		BerthID:         req.BerthID,
		MeasurementType: domain.MeasurementType(req.MeasurementType),
		ContainerCount:  req.ContainerCount,
		TEU:             req.TEU,
		EventTime:       eventTime,
		IsNightOvertime: req.IsNightOvertime,
		UnitPrice:       req.UnitPrice,
		SubmittedBy:     req.SubmittedBy,
	}
	return a.svc.SubmitMeasurement(measurement)
}

func (a *ingestAdapter) AmendMeasurement(id, amendedBy string, containerCount, teu int, unitPrice string) (any, error) {
	return a.svc.AmendMeasurement(id, amendedBy, containerCount, teu, unitPrice)
}

func (a *ingestAdapter) ListArrivals(shipOpID string, limit int, cursor string) (any, string, bool, error) {
	if shipOpID != "" {
		return a.svc.ArrivalRepo().ListByShipOperator(shipOpID, limit, cursor)
	}
	return a.svc.ArrivalRepo().ListAll(limit, cursor)
}

func (a *ingestAdapter) GetArrival(id string) (any, error) {
	return a.svc.ArrivalRepo().GetByID(id)
}

func (a *ingestAdapter) ListMeasurements(limit int, cursor string) (any, string, bool, error) {
	return a.svc.MeasRepo().ListAll(limit, cursor)
}

func (a *ingestAdapter) GetMeasurement(id string) (any, error) {
	return a.svc.MeasRepo().GetByID(id)
}

type tariffAdapter struct{ svc *tariff.Service }

func (a *tariffAdapter) Create(rateType, unitPrice, currency, effectiveFrom, maintainedBy string) (any, error) {
	ef, err := time.Parse(time.RFC3339, effectiveFrom)
	if err != nil {
		return nil, fmt.Errorf("invalid effective_from: %w", err)
	}
	return a.svc.Create(domain.RateType(rateType), unitPrice, currency, ef, maintainedBy)
}

func (a *tariffAdapter) Activate(id, actorID string) (any, error) {
	return a.svc.Activate(id, actorID)
}

func (a *tariffAdapter) GetByID(id string) (any, error) {
	return a.svc.GetByID(id)
}

func (a *tariffAdapter) ListAll() (any, error) {
	return a.svc.ListAll()
}

type billingAdapter struct{ svc *billing.Service }

func (a *billingAdapter) GenerateBill(shipName, voyage, shipOpID, period, generatedBy string) (any, error) {
	return a.svc.GenerateBill(shipName, voyage, shipOpID, period, generatedBy)
}

func (a *billingAdapter) GetByID(id string) (any, error) {
	return a.svc.GetByID(id)
}

func (a *billingAdapter) ListByShipOperator(opID string, limit int, cursor string) (any, string, bool, error) {
	return a.svc.ListByShipOperator(opID, limit, cursor)
}

func (a *billingAdapter) ListByStatus(status string, limit int, cursor string) (any, string, bool, error) {
	return a.svc.ListByStatus(domain.BillStatus(status), limit, cursor)
}

func (a *billingAdapter) ListByPeriod(period string, limit int, cursor string) (any, string, bool, error) {
	return a.svc.ListByPeriod(period, limit, cursor)
}

func (a *billingAdapter) SubmitForReview(billID, submittedBy string) (any, error) {
	return a.svc.SubmitForReview(billID, submittedBy)
}

func (a *billingAdapter) ConfirmBill(billID, confirmedBy string) (any, error) {
	return a.svc.ConfirmBill(billID, confirmedBy)
}

func (a *billingAdapter) ReverseBill(billID, reversedBy, reason string) (any, error) {
	return a.svc.ReverseBill(billID, reversedBy, reason)
}

type ledgerAdapter struct{ svc *ledger.Service }

func (a *ledgerAdapter) DisputeBill(billID, disputedBy, reason string) (any, error) {
	return a.svc.DisputeBill(billID, disputedBy, reason)
}

func (a *ledgerAdapter) AdjudicateDispute(reconID, adjudicatedBy, note, result string) (any, error) {
	return a.svc.AdjudicateDispute(reconID, adjudicatedBy, note, result)
}

func (a *ledgerAdapter) GetReconByID(id string) (any, error) {
	return a.svc.GetReconByID(id)
}

func (a *ledgerAdapter) ListReconsByStatus(status string, limit int, cursor string) (any, string, bool, error) {
	return a.svc.ListReconsByStatus(domain.ReconStatus(status), limit, cursor)
}

func (a *ledgerAdapter) ListAllRecons(limit int, cursor string) (any, string, bool, error) {
	return a.svc.ListAllRecons(limit, cursor)
}

type auditAdapter struct{ svc *audit.Service }

func (a *auditAdapter) Query(actorID, entityType, entityID, action string,
	fromTime, toTime time.Time, limit, offset int) (any, int, error) {
	return a.svc.Query(actorID, entityType, entityID, action, fromTime, toTime, limit, offset)
}

// journalAdapter bridges the HTTP layer to the journal service. The "post"
// action looks a bill up via billing and maps its line items to revenue
// accounts before posting — a real cross-package billing -> journal path.
type journalAdapter struct {
	svc   *journal.Service
	bills *billing.Service
}

func (a *journalAdapter) PostForBill(billID, postedBy string) (any, error) {
	bill, err := a.bills.GetByID(billID)
	if err != nil {
		return nil, fmt.Errorf("get bill: %w", err)
	}
	snap := billToSnapshot(bill)
	return a.svc.PostForBill(context.Background(), snap, postedBy)
}

func (a *journalAdapter) ReverseForBill(billID, reason, reversedBy string) (any, error) {
	entry, err := a.svc.GetEntryForBill(context.Background(), billID)
	if err != nil {
		return nil, err
	}
	return a.svc.ReverseEntry(context.Background(), entry.ID, reason, reversedBy)
}

func (a *journalAdapter) GetEntry(id string) (any, error) {
	return a.svc.GetEntry(context.Background(), id)
}

func (a *journalAdapter) ListEntries(period string, limit, offset int) (any, int, error) {
	return a.svc.ListEntries(context.Background(), journal.ListOpts{
		Period: period, Limit: limit, Offset: offset,
	})
}

func (a *journalAdapter) PeriodTotals(period string) (any, error) {
	return a.svc.PeriodTotals(context.Background(), period)
}

// settlementAdapter bridges the HTTP layer to the settlement service.
type settlementAdapter struct{ svc *settlement.Service }

func (a *settlementAdapter) Open(period, currency, openedBy string) (any, error) {
	return a.svc.Open(period, currency, openedBy)
}

func (a *settlementAdapter) Reconcile(cycleID, reconciledBy string) (any, error) {
	return a.svc.Reconcile(context.Background(), cycleID, reconciledBy)
}

func (a *settlementAdapter) Close(cycleID, closedBy string) (any, error) {
	return a.svc.Close(cycleID, closedBy)
}

func (a *settlementAdapter) Get(cycleID string) (any, error) {
	return a.svc.Get(cycleID)
}

func (a *settlementAdapter) List(status string, limit int, cursor string) (any, string, bool, error) {
	return a.svc.List(status, limit, cursor)
}

// journalPosterAdapter adapts the journal service to billing.JournalPoster.
// It maps a domain bill to a journal snapshot (one debit to AR, one credit
// per revenue line) so the journal stays decoupled from the billing domain.
type journalPosterAdapter struct{ svc *journal.Service }

func (a journalPosterAdapter) PostForBill(ctx context.Context, bill *domain.Bill) error {
	snap := billToSnapshot(bill)
	_, err := a.svc.PostForBill(ctx, snap, postedByOf(bill))
	return err
}

func (a journalPosterAdapter) ReverseForBill(ctx context.Context, bill *domain.Bill, reason string) error {
	entry, err := a.svc.GetEntryForBill(ctx, bill.ID)
	if err != nil {
		return err
	}
	_, err = a.svc.ReverseEntry(ctx, entry.ID, reason, postedByOf(bill))
	return err
}

// settlementBillReaderAdapter adapts billing.Service to settlement.BillReader,
// paging through a period's bills and keeping only confirmed ones.
type settlementBillReaderAdapter struct{ svc *billing.Service }

func (a settlementBillReaderAdapter) ListConfirmedByPeriod(period string) ([]settlement.ConfirmedBill, error) {
	var out []settlement.ConfirmedBill
	cursor := ""
	for {
		bills, next, more, err := a.svc.ListByPeriod(period, 100, cursor)
		if err != nil {
			return nil, fmt.Errorf("list bills by period: %w", err)
		}
		for _, b := range bills {
			if b.Status != domain.BillConfirmed {
				continue
			}
			out = append(out, settlement.ConfirmedBill{
				BillID:         b.ID,
				BillNumber:     b.BillNumber,
				ShipOperatorID: b.ShipOperatorID,
				Period:         b.BillingPeriod,
				TotalAmount:    b.TotalAmount,
				Currency:       b.Currency,
			})
		}
		if !more {
			break
		}
		cursor = next
	}
	return out, nil
}

func postedByOf(bill *domain.Bill) string {
	if bill.ReviewedBy != "" {
		return bill.ReviewedBy
	}
	if bill.GeneratedBy != "" {
		return bill.GeneratedBy
	}
	return "system"
}

// billToSnapshot maps a domain bill to a journal snapshot. Each line item is
// credited to the revenue account for its rate type; the bill total is debited
// to accounts receivable.
func billToSnapshot(bill *domain.Bill) journal.BillSnapshot {
	snap := journal.BillSnapshot{
		BillID:         bill.ID,
		BillNumber:     bill.BillNumber,
		ShipOperatorID: bill.ShipOperatorID,
		BillingPeriod:  bill.BillingPeriod,
		TotalAmount:    bill.TotalAmount,
		Currency:       bill.Currency,
	}
	for _, li := range bill.LineItems {
		snap.Lines = append(snap.Lines, journal.BillLineSnapshot{
			AccountCode: account.RateTypeToRevenue(rateTypeOf(li)),
			Amount:      li.LineTotal,
			Description: li.SlipNumber,
		})
	}
	return snap
}

func rateTypeOf(li domain.BillLineItem) string {
	if li.IsNightOvertime {
		return "night_overtime"
	}
	switch li.MeasurementType {
	case domain.MeasurementLoading:
		return "loading"
	case domain.MeasurementUnloading:
		return "unloading"
	case domain.MeasurementStorage:
		return "storage"
	default:
		return "loading"
	}
}

type brokerAdapter struct{ broker *subscr.Broker }

func (b *brokerAdapter) LatestOffset() int64  { return b.broker.LatestOffset() }
func (b *brokerAdapter) SubscriberCount() int { return b.broker.SubscriberCount() }

type batchAdapter struct {
	runner  *billing.BatchRunner
	ingest  *ingest.Service
	billing *billing.Service
}

func (b *batchAdapter) Run(period, generatedBy string) (any, error) {
	return b.runner.Run(period, b.ingest.MeasRepo(), generatedBy)
}

func (b *batchAdapter) IsRunning() bool { return b.runner.IsRunning() }

// PublishEvent publishes a domain event to the broker (for use by services).
func PublishEvent(ctx context.Context, broker *subscr.Broker, eventType domain.EventType,
	entityType, entityID string, payload any) {
	broker.Publish(eventType, entityType, entityID, payload)
}
