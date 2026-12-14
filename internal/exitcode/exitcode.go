package exitcode

import (
	"errors"
	"fmt"
)

const (
	OK              = 0
	Internal        = 1
	InvalidArgument = 2
	ConfigInvalid   = 3
	UpstreamFailed  = 4
	NotFound        = 5
	Conflict        = 6
)

// AppError represents a structured CLI error with semantic exit code and machine code.
type AppError struct {
	Code     string         `json:"code"`
	ExitCode int            `json:"-"`
	Message  string         `json:"message"`
	Details  map[string]any `json:"details,omitempty"`
	Cause    error          `json:"-"`
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func New(exitCode int, code, message string) *AppError {
	return &AppError{
		Code:     code,
		ExitCode: exitCode,
		Message:  message,
	}
}

func Wrap(exitCode int, code, message string, cause error) *AppError {
	return &AppError{
		Code:     code,
		ExitCode: exitCode,
		Message:  message,
		Cause:    cause,
	}
}

func (e *AppError) WithDetail(key string, val any) *AppError {
	if e.Details == nil {
		e.Details = make(map[string]any)
	}
	e.Details[key] = val
	return e
}

func InvalidArg(msg string) *AppError {
	return New(InvalidArgument, "INVALID_ARGUMENT", msg)
}

func Validation(msg string) *AppError {
	return New(InvalidArgument, "VALIDATION_FAILED", msg)
}

func ConfigErr(code, msg string, cause error) *AppError {
	return Wrap(ConfigInvalid, code, msg, cause)
}

func NotFoundErr(code, msg string) *AppError {
	return New(NotFound, code, msg)
}

func ConflictErr(code, msg string) *AppError {
	return New(Conflict, code, msg)
}

func UpstreamErr(code, msg string, cause error) *AppError {
	return Wrap(UpstreamFailed, code, msg, cause)
}

func InternalErr(msg string, cause error) *AppError {
	return Wrap(Internal, "INTERNAL_ERROR", msg, cause)
}

// FromError extracts an *AppError or wraps an arbitrary error as Internal.
func FromError(err error) *AppError {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return InternalErr(err.Error(), err)
}
