package domain

import "fmt"

// Sentinel errors that can be checked with errors.Is across packages.

type DomainError struct {
	Code    string
	Field   string
	Message string
	Cause   error
}

func (e *DomainError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *DomainError) Unwrap() error { return e.Cause }

func (e *DomainError) Is(target error) bool {
	other, ok := target.(*DomainError)
	if !ok {
		return false
	}
	return e.Code == other.Code
}

// Common error sentinels (used with errors.Is / errors.As).
var (
	ErrValidation         = &DomainError{Code: "VALIDATION_ERROR", Message: "validation failed"}
	ErrIllegalTransition  = &DomainError{Code: "ILLEGAL_TRANSITION", Message: "illegal state transition"}
	ErrNotFound           = &DomainError{Code: "NOT_FOUND", Message: "entity not found"}
	ErrAlreadyExists      = &DomainError{Code: "ALREADY_EXISTS", Message: "entity already exists"}
	ErrDuplicateSlip      = &DomainError{Code: "DUPLICATE_SLIP", Message: "duplicate measurement slip"}
	ErrNightOTNotDeclared = &DomainError{Code: "NIGHT_OT_NOT_DECLARED", Message: "night overtime not declared on arrival"}
	ErrTariffNotActive    = &DomainError{Code: "TARIFF_NOT_ACTIVE", Message: "tariff version is not active"}
	ErrBillNotConfirmed   = &DomainError{Code: "BILL_NOT_CONFIRMED", Message: "bill is not confirmed"}
	ErrBillNotDisputed    = &DomainError{Code: "BILL_NOT_DISPUTED", Message: "bill is not disputed"}
	ErrDisputeTimeout     = &DomainError{Code: "DISPUTE_TIMEOUT", Message: "dispute window has expired"}
	ErrPermissionDenied   = &DomainError{Code: "PERMISSION_DENIED", Message: "permission denied"}
)

func ErrValidation_(field, msg string) *DomainError {
	return &DomainError{Code: "VALIDATION_ERROR", Field: field, Message: msg}
}

// NewValidationError creates a wrapped validation error.
func NewValidationError(field, msg string, cause error) *DomainError {
	return &DomainError{Code: "VALIDATION_ERROR", Field: field, Message: msg, Cause: cause}
}

// ValidationErr creates a validation error with field and message.
func ValidationErr(field, msg string) *DomainError {
	return &DomainError{Code: "VALIDATION_ERROR", Field: field, Message: msg}
}
