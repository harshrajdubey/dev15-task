package service

import "errors"

var (
	ErrNoDay    = errors.New("no day loaded")
	ErrNotFound = errors.New("day not found")
	ErrBadInput = errors.New("bad input")
)

// OrderError is a seq that is not the next one we are waiting for.
type OrderError struct {
	Expected int
}

func (e *OrderError) Error() string { return "out of order" }
