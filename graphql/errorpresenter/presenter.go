// Package errorpresenter is the gqlgen error presenter shared by Go APIs. It
// sends errors that are not user errors as go-gqlgen-helpers' presenter did,
// and turns user errors (see package usererror) into a response whose
// extensions carry code, userError: true and userErrors.
package errorpresenter

import (
	"context"
	"runtime"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// ReporterFunc reports an internal error, e.g. to APM.
type ReporterFunc func(ctx context.Context, err error)

// ObserverFunc is called for every user error response, with the error the
// resolver returned and the response sent.
type ObserverFunc func(ctx context.Context, err error, resp *gqlerror.Error)

// Option configures New.
type Option func(*config)

type config struct {
	observers []ObserverFunc
}

// WithObserver adds functions called, in order, for every user error
// response. User errors are neither logged nor reported, so this is where a
// service counts or logs them.
func WithObserver(fns ...ObserverFunc) Option {
	return func(c *config) { c.observers = append(c.observers, fns...) }
}

// New returns the error presenter. report is called for internal errors.
func New(report ReporterFunc, opts ...Option) graphql.ErrorPresenterFunc {
	var cfg config
	for _, opt := range opts {
		opt(&cfg)
	}

	return func(ctx context.Context, e error) *gqlerror.Error {
		if _, ok := e.(*runtime.TypeAssertionError); ok {
			return graphql.DefaultErrorPresenter(ctx, e)
		}

		err, wrapped := resolverError(e)
		err = normalize(err)
		if resp := presentUserError(ctx, e, err); resp != nil {
			for _, observe := range cfg.observers {
				observe(ctx, e, resp)
			}
			return resp
		}
		return presentBase(ctx, e, err, wrapped, report)
	}
}
