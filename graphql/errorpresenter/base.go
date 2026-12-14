package errorpresenter

import (
	"context"
	"database/sql"
	stderrors "errors"
	"log/slog"

	"github.com/nrfta/toolkit-go/usererror"

	"github.com/99designs/gqlgen/graphql"
	"github.com/neighborly/go-errors"
	"github.com/nrfta/go-log"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// codeNames are the presenter names of go-errors' built-in codes. A code
// without a name is sent as written.
var codeNames = map[errors.ErrorCode]string{
	errors.InternalError:        "INTERNAL_ERROR",
	errors.NotFound:             "NOT_FOUND",
	errors.InvalidArgument:      "INVALID_ARGUMENT",
	errors.Unauthenticated:      "UNAUTHENTICATED",
	errors.PermissionDenied:     "PERMISSION_DENIED",
	errors.UnprocessableContent: "UNPROCESSABLE_CONTENT",
	errors.Unknown:              "UNKNOWN",
}

// codeName is the name the presenter sends for a go-errors code.
func codeName(code errors.ErrorCode) string {
	if name, ok := codeNames[code]; ok {
		return name
	}
	return string(code)
}

// resolverError is the error a resolver returned: the one inside gqlgen's
// *gqlerror.Error, which is nil for an error gqlgen raised itself. wrapped
// reports whether e came in gqlgen's wrapper. The search stops at a user
// error, so a *gqlerror.Error in its Cause is never used.
func resolverError(e error) (err error, wrapped bool) {
	for x := e; x != nil; x = stderrors.Unwrap(x) {
		switch t := x.(type) {
		case *gqlerror.Error:
			return t.Unwrap(), true
		case usererror.Locator, usererror.Provider:
			// A user error decides; its Cause is never inspected.
			return e, false
		}
	}
	return e, false
}

// normalize maps sql.ErrNoRows to NOT_FOUND, for both the user error and the
// base response.
func normalize(err error) error {
	if err == sql.ErrNoRows {
		return errors.WithDisplayMessage(
			errors.NotFound.Wrap(err, "record not found"),
			"Record Not Found",
		)
	}
	return err
}

// presentBase is go-gqlgen-helpers' ConfigureErrorPresenterFunc: the response
// for an error that is not a user error. e is what gqlgen passed; err is the
// normalized resolver error, nil when gqlgen raised e itself.
func presentBase(ctx context.Context, e, err error, wrapped bool, report ReporterFunc) *gqlerror.Error {
	resp := graphql.DefaultErrorPresenter(ctx, e)
	if err == nil {
		return resp
	}

	// go-gqlgen-helpers unwrapped an internal error once. For an error without
	// gqlgen's wrapper, that unwrap only removed the wrapper the default
	// presenter added, so the resolver's error is kept whole.
	custom := err
	if wrapped {
		custom = codedError(err)
	}
	reportInternal(ctx, custom, report)

	resp.Message = errors.DisplayMessage(custom)
	resp.Extensions = map[string]any{"code": codeName(errors.Code(custom))}
	return resp
}

// codedError returns the error whose go-errors code and display message the
// base presenter sends for an error gqlgen wrapped: an internal error is
// unwrapped once, for gqlgen's entity resolver, which wraps the original
// error.
func codedError(err error) error {
	if errors.Code(err) != errors.InternalError {
		return err
	}

	if unwrapped := stderrors.Unwrap(err); unwrapped != nil {
		return unwrapped
	}
	return err
}

// reportInternal reports and logs an internal error; other errors are
// expected and neither reported nor logged.
func reportInternal(ctx context.Context, err error, report ReporterFunc) {
	if errors.Code(err) != errors.InternalError {
		return
	}
	if report != nil {
		report(ctx, err)
	}

	stack := errors.StackTrace(err)
	log.RequestLogger(ctx).Errorf("%s: %+v%+v", errors.InternalError, err.Error(), stack)
	slog.ErrorContext(
		ctx,
		"Internal Error Occurred",
		slog.Group(
			"error",
			slog.String("message", err.Error()),
			slog.Any("stackTrace", stack),
		),
	)
}

// Recover returns a gqlgen recover func that turns a panic into an error: the
// panicked error itself, or an internal error describing the value.
func Recover() graphql.RecoverFunc {
	return func(_ context.Context, value any) error {
		if err, ok := value.(error); ok {
			return err
		}
		return errors.Newf("%+v", value)
	}
}
