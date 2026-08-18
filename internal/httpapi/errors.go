package httpapi

import (
	"errors"
	"net/http"

	"portops/internal/domain"
	"portops/internal/journal"
	"portops/internal/settlement"
	"portops/internal/storage"
)

// mapError translates domain/storage errors to HTTP status codes.
func mapError(err error) (int, string, string) {
	if err == nil {
		return http.StatusOK, "", ""
	}

	// Check for storage errors
	var notFoundErr *storage.ErrKeyNotFound
	if errors.As(err, &notFoundErr) {
		return http.StatusNotFound, "NOT_FOUND", notFoundErr.Error()
	}

	var colNotFoundErr *storage.ErrCollectionNotFound
	if errors.As(err, &colNotFoundErr) {
		return http.StatusNotFound, "NOT_FOUND", colNotFoundErr.Error()
	}

	var badBlockErr *storage.ErrBadBlock
	if errors.As(err, &badBlockErr) {
		return http.StatusUnprocessableEntity, "BAD_BLOCK", badBlockErr.Error()
	}

	// Check for domain errors
	var domErr *domain.DomainError
	if errors.As(err, &domErr) {
		switch domErr.Code {
		case "VALIDATION_ERROR":
			return http.StatusBadRequest, domErr.Code, domErr.Message
		case "ILLEGAL_TRANSITION":
			return http.StatusConflict, domErr.Code, domErr.Message
		case "NOT_FOUND":
			return http.StatusNotFound, domErr.Code, domErr.Message
		case "ALREADY_EXISTS", "DUPLICATE_SLIP":
			return http.StatusConflict, domErr.Code, domErr.Message
		case "NIGHT_OT_NOT_DECLARED":
			return http.StatusBadRequest, domErr.Code, domErr.Message
		case "TARIFF_NOT_ACTIVE":
			return http.StatusConflict, domErr.Code, domErr.Message
		case "BILL_NOT_CONFIRMED", "BILL_NOT_DISPUTED":
			return http.StatusConflict, domErr.Code, domErr.Message
		case "DISPUTE_TIMEOUT":
			return http.StatusConflict, domErr.Code, domErr.Message
		case "PERMISSION_DENIED":
			return http.StatusForbidden, domErr.Code, domErr.Message
		default:
			return http.StatusBadRequest, domErr.Code, domErr.Message
		}
	}

	// Journal (double-entry ledger) errors — wrapped with %w, matched via errors.Is.
	if errors.Is(err, journal.ErrEntryNotFound) {
		return http.StatusNotFound, "NOT_FOUND", err.Error()
	}
	if errors.Is(err, journal.ErrAlreadyPosted) || errors.Is(err, journal.ErrAlreadyReversed) {
		return http.StatusConflict, "ALREADY_EXISTS", err.Error()
	}
	if errors.Is(err, journal.ErrUnbalanced) || errors.Is(err, journal.ErrAccountMissing) {
		return http.StatusBadRequest, "VALIDATION_ERROR", err.Error()
	}

	// Settlement cycle errors.
	if errors.Is(err, settlement.ErrCycleNotFound) {
		return http.StatusNotFound, "NOT_FOUND", err.Error()
	}
	if errors.Is(err, settlement.ErrReconciliationMismatch) {
		return http.StatusConflict, "RECONCILIATION_MISMATCH", err.Error()
	}
	if errors.Is(err, settlement.ErrIllegalCycleTransition) {
		return http.StatusConflict, "ILLEGAL_TRANSITION", err.Error()
	}

	// Generic errors
	if errors.Is(err, domain.ErrNotFound) {
		return http.StatusNotFound, "NOT_FOUND", err.Error()
	}
	if errors.Is(err, domain.ErrIllegalTransition) {
		return http.StatusConflict, "ILLEGAL_TRANSITION", err.Error()
	}
	if errors.Is(err, domain.ErrDuplicateSlip) {
		return http.StatusConflict, "DUPLICATE_SLIP", err.Error()
	}

	return http.StatusInternalServerError, "INTERNAL_ERROR", err.Error()
}

// writeDomainError writes a domain error as an HTTP response.
func writeDomainError(w http.ResponseWriter, err error) {
	status, code, msg := mapError(err)
	writeError(w, status, code, msg, "")
}
