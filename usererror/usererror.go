// Package usererror describes failures a user can fix. Domain code returns
// these errors; a presenter (see package errorpresenter) decides how they are
// sent to the client. The package has no GraphQL dependency.
package usererror

import (
	stderrors "errors"
	"strconv"
	"strings"

	"github.com/neighborly/go-errors"
)

// DefaultCode is the code of an Error that sets none.
const DefaultCode = "INVALID_VALUE"

// Path locates a failure in the input, as input field names and list indexes.
// It is not a GraphQL response path: the presenter puts it under the
// operation's input argument.
type Path []string

// Field returns a path of field names.
func Field(names ...string) Path {
	return append(Path(nil), names...)
}

// Field returns a copy of p followed by names.
func (p Path) Field(names ...string) Path {
	out := make(Path, 0, len(p)+len(names))
	out = append(out, p...)
	return append(out, names...)
}

// Index returns a copy of p followed by the list index i.
func (p Path) Index(i int) Path {
	return p.Field(strconv.Itoa(i))
}

// Details is extra data an Error carries. Its JSON-encoded fields are sent
// beside field, code and message. UserErrorType names the GraphQL type that
// declares them, which implements UserError.
type Details interface {
	UserErrorType() string
}

// Error is a failure the user can fix.
type Error struct {
	// Code is the machine-readable reason, in SCREAMING_SNAKE_CASE. Empty
	// means DefaultCode.
	Code string
	// Message is shown to the user. It must not contain ids.
	Message string
	// Path names the input at fault. Nil when no single input is at fault.
	Path Path
	// Cause is kept for logs, errors.Is and errors.As. It is never shown, and
	// presenters never inspect it.
	Cause error
	// Details is extra data sent with the error. Nil means a BasicUserError.
	Details Details
}

func (e *Error) Error() string          { return e.Message }
func (e *Error) Unwrap() error          { return e.Cause }
func (e *Error) DisplayMessage() string { return e.Message }

// List is several Errors from one operation.
type List struct {
	Errs []*Error
}

// Append adds e to the list.
func (l *List) Append(e *Error) {
	l.Errs = append(l.Errs, e)
}

// ErrOrNil returns the list as an error, or nil when it is empty.
func (l *List) ErrOrNil() error {
	if l == nil || len(l.Errs) == 0 {
		return nil
	}
	return l
}

// Error joins the messages with "; ".
func (l *List) Error() string { return JoinMessages(l.Errs) }

// JoinMessages joins errors' messages with "; ", the one way several user
// errors are shown as one message.
func JoinMessages(errs []*Error) string {
	messages := make([]string, len(errs))
	for i, e := range errs {
		messages[i] = e.Message
	}
	return strings.Join(messages, "; ")
}

// DisplayMessage is the same as Error.
func (l *List) DisplayMessage() string { return l.Error() }

// Unwrap returns each Error, so errors.Is and errors.As reach them.
func (l *List) Unwrap() []error {
	errs := make([]error, len(l.Errs))
	for i, e := range l.Errs {
		errs[i] = e
	}
	return errs
}

// Provider is a domain error that reports itself as user errors, keeping its
// own Error() for logs. Its DisplayMessage(), when it has one, is the
// top-level message.
type Provider interface {
	error
	UserErrors() []*Error
}

// Locator says where in the input its wrapped error happened. A presenter
// converts the wrapped error and puts UserErrorPath in front of each
// entry's path.
type Locator interface {
	error
	UserErrorPath() Path
	Unwrap() error
}

// Coder overrides the top-level code a presenter sends. Any user error may
// implement it.
type Coder interface {
	UserErrorCode() string
}

// Find walks err's chain from the outside in, one Unwrap at a time, and
// returns the first Locator, Provider, *List or *Error. It never looks inside
// an Error's Cause, and does not search multi-errors other than List.
//
// A go-errors wrap does not hide a user error: go-errors gives every wrap
// of an uncoded error InternalError, so it cannot mark a wrap as deliberately
// internal.
func Find(err error) (error, bool) {
	for e := err; e != nil; e = stderrors.Unwrap(e) {
		// Keep in step with errorpresenter's convert, which handles each.
		switch e.(type) {
		case Locator, Provider, *List, *Error:
			return e, true
		}
	}
	return nil, false
}

// userFacingCodes are the go-errors built-in codes a user can fix. Codes
// go-errors doesn't define are a service's domain codes, and are user-facing.
var userFacingCodes = map[errors.ErrorCode]bool{
	errors.NotFound:             true,
	errors.InvalidArgument:      true,
	errors.UnprocessableContent: true,
	errors.InternalError:        false,
	errors.Unauthenticated:      false,
	errors.PermissionDenied:     false,
	errors.Unknown:              false,
}

// IsUserFacing reports whether err is one the user can fix: its chain holds a
// usererror type (for a Locator, one whose wrapped error is user-facing), or
// its go-errors code is NotFound, InvalidArgument, UnprocessableContent or a
// code go-errors doesn't define.
func IsUserFacing(err error) bool {
	if err == nil {
		return false
	}
	if found, ok := Find(err); ok {
		if loc, isLocator := found.(Locator); isLocator {
			return IsUserFacing(loc.Unwrap())
		}
		return true
	}
	return IsUserFacingCode(errors.Code(err))
}

// IsUserFacingCode reports whether a go-errors code is one the user can fix.
func IsUserFacingCode(code errors.ErrorCode) bool {
	if facing, builtIn := userFacingCodes[code]; builtIn {
		return facing
	}
	return true
}
