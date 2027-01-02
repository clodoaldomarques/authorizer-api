package domain

import "errors"

// Sentinel errors shared by the domain, the use case and the inbound adapter.
// The HTTP handler only maps these sentinels to the response contract; internal
// details are never exposed to the caller.
var (
	ErrDuplicate                 = errors.New("duplicate authorization")
	ErrInsufficientBalance       = errors.New("insufficient balance")
	ErrDependencyTimeout         = errors.New("dependency timeout")
	ErrDependencyUnavailable     = errors.New("dependency unavailable")
	ErrInvalidDependencyResponse = errors.New("invalid dependency response")
	ErrInternal                  = errors.New("internal server error")
)
