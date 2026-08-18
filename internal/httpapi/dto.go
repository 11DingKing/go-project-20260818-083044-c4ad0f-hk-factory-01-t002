package httpapi

import (
	"encoding/json"
	"net/http"
	"time"
)

// --- Request DTOs ---

type RegisterArrivalRequest struct {
	ShipName        string  `json:"ship_name"`
	VoyageNumber    string  `json:"voyage_number"`
	ShipOperatorID  string  `json:"ship_operator_id"`
	IMO             string  `json:"imo,omitempty"`
	ArrivalTime     string  `json:"arrival_time"`
	DeclaredNightOT bool    `json:"declared_night_overtime"`
	NightOTStart    *string `json:"night_ot_start,omitempty"`
	NightOTEnd      *string `json:"night_ot_end,omitempty"`
	RegisteredBy    string  `json:"registered_by"`
}

type SubmitMeasurementRequest struct {
	SlipNumber      string `json:"slip_number"`
	ShipName        string `json:"ship_name"`
	VoyageNumber    string `json:"voyage_number"`
	TerminalOpID    string `json:"terminal_operator_id"`
	BerthID         string `json:"berth_id,omitempty"`
	MeasurementType string `json:"measurement_type"`
	ContainerCount  int    `json:"container_count"`
	TEU             int    `json:"teu,omitempty"`
	EventTime       string `json:"event_time"`
	IsNightOvertime bool   `json:"is_night_overtime"`
	UnitPrice       string `json:"unit_price,omitempty"`
	SubmittedBy     string `json:"submitted_by,omitempty"`
}

type AmendMeasurementRequest struct {
	ContainerCount int    `json:"container_count"`
	TEU            int    `json:"teu"`
	UnitPrice      string `json:"unit_price"`
	AmendedBy      string `json:"amended_by"`
}

type CreateTariffRequest struct {
	RateType      string `json:"rate_type"`
	UnitPrice     string `json:"unit_price"`
	Currency      string `json:"currency"`
	EffectiveFrom string `json:"effective_from"`
	MaintainedBy  string `json:"maintained_by"`
}

type GenerateBillRequest struct {
	ShipName       string `json:"ship_name"`
	VoyageNumber   string `json:"voyage_number"`
	ShipOperatorID string `json:"ship_operator_id"`
	Period         string `json:"period"`
	GeneratedBy    string `json:"generated_by"`
}

type BatchBillingRequest struct {
	Period      string `json:"period"`
	GeneratedBy string `json:"generated_by"`
}

type SubmitBillRequest struct {
	SubmittedBy string `json:"submitted_by"`
}

type ConfirmBillRequest struct {
	ConfirmedBy string `json:"confirmed_by"`
}

type DisputeBillRequest struct {
	DisputedBy string `json:"disputed_by"`
	Reason     string `json:"reason"`
}

type ReverseBillRequest struct {
	ReversedBy string `json:"reversed_by"`
	Reason     string `json:"reason"`
}

type AdjudicateRequest struct {
	AdjudicatedBy string `json:"adjudicated_by"`
	Note          string `json:"note"`
	Result        string `json:"result"`
}

// --- Response DTOs ---

type ErrorResponse struct {
	Error   ErrorDetail `json:"error"`
	TraceID string      `json:"trace_id,omitempty"`
}

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

type HealthResponse struct {
	Status string `json:"status"`
	Time   string `json:"time"`
}

type PaginatedResponse struct {
	Items      []any  `json:"items"`
	Total      int    `json:"total"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func parseTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339, s)
}

func writeError(w http.ResponseWriter, status int, code, msg, field string) {
	writeJSON(w, status, ErrorResponse{
		Error: ErrorDetail{Code: code, Message: msg, Field: field},
	})
}

func parsePageParams(r *http.Request) (int, string) {
	pageSize := 20
	cursor := ""
	if ps := r.URL.Query().Get("page_size"); ps != "" {
		if n := parseIntSafe(ps); n > 0 {
			pageSize = n
		}
	}
	cursor = r.URL.Query().Get("cursor")
	return pageSize, cursor
}

func parseIntSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
