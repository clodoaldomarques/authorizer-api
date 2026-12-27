package domain

import "errors"

// Sentinel errors shared by the domain, the use case and the inbound adapter.
// The HTTP handler only maps these sentinels to the response contract; internal
// details are never exposed to the caller.
var (
	ErrValidation                = errors.New("validation error")
	ErrDuplicate                 = errors.New("duplicate authorization")
	ErrInsufficientBalance       = errors.New("insufficient balance")
	ErrCardNotFound              = errors.New("card not found")
	ErrDependencyTimeout         = errors.New("dependency timeout")
	ErrDependencyUnavailable     = errors.New("dependency unavailable")
	ErrInvalidDependencyResponse = errors.New("invalid dependency response")
	ErrInternal                  = errors.New("internal server error")
)

// ValidationError identifies the first invalid or missing request field.
type ValidationError struct {
	Field string
}

func (e *ValidationError) Error() string {
	return "validation failed: " + e.Field
}

func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

func validationError(field string) error {
	return &ValidationError{Field: field}
}
