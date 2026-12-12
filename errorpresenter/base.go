package errorpresenter

import (
	"context"
	"database/sql"
	stderrors "errors"
	"log/slog"
	"runtime"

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

// CodeName is the name the presenter sends for a go-errors code.
func CodeName(code errors.ErrorCode) string {
	if name, ok := codeNames[code]; ok {
		return name
	}
	return string(code)
}

// presentBase is go-gqlgen-helpers' ConfigureErrorPresenterFunc: the response
// for an error that is not a user error.
func presentBase(ctx context.Context, e error, report ReporterFunc) *gqlerror.Error {
	if _, ok := e.(*runtime.TypeAssertionError); ok {
		return graphql.DefaultErrorPresenter(ctx, e)
	}

	resp := graphql.DefaultErrorPresenter(ctx, e)

	var custom error
	var gqlErr *gqlerror.Error
	if stderrors.As(e, &gqlErr) {
		custom = codedError(gqlErr.Unwrap())
	} else {
		custom = codedError(resp)
	}
	if custom == nil {
		return resp
	}
	reportInternal(ctx, custom, report)

	resp.Message = errors.DisplayMessage(custom)
	resp.Extensions = map[string]any{"code": CodeName(errors.Code(custom))}
	return resp
}

// codedError returns the error whose go-errors code and display message the
// base presenter sends: sql.ErrNoRows becomes NOT_FOUND, and an internal
// error gqlgen wrapped is unwrapped once.
func codedError(err error) error {
	if err == sql.ErrNoRows {
		return errors.WithDisplayMessage(
			errors.NotFound.Wrap(err, "record not found"),
			"Record Not Found",
		)
	}

	if errors.Code(err) != errors.InternalError {
		return err
	}

	// gqlgen's entity resolver wraps the original error.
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
