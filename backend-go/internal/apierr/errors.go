package apierr

import (
	"errors"
	"fmt"
)

var ErrNotFound = errors.New("not found")
var ErrUnauthorized = errors.New("unauthorized")
var ErrNotMigrated = errors.New("not migrated")
var ErrNotConfigured = errors.New("not configured")

type Error struct {
	Code   string
	Msg    string
	Status int
	Err    error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Msg, e.Err)
	}
	return e.Msg
}
func (e *Error) Unwrap() error                { return e.Err }
func New(status int, code, msg string) *Error { return &Error{Code: code, Msg: msg, Status: status} }
