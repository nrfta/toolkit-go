package errorpresenter_test

import (
	"bytes"
	"context"
	"database/sql"
	stderrors "errors"
	"log/slog"
	"runtime"

	"github.com/99designs/gqlgen/graphql"
	"github.com/neighborly/go-errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/nrfta/toolkit-go/graphql/errorpresenter"
)

// These specs pin what go-gqlgen-helpers' ConfigureErrorPresenterFunc did,
// for errors that are not user errors.
var _ = Describe("New, for errors that are not user errors", func() {
	var (
		rep     *reporter
		present graphql.ErrorPresenterFunc
	)

	BeforeEach(func() {
		rep = &reporter{}
		present = likeGqlgen(errorpresenter.New(rep.report))
	})

	DescribeTable("sends the code's presenter name and display message",
		func(err error, code, message string) {
			ctx := fieldCtx(nil, "Query", "order", "id")
			resp := present(ctx, err)
			Expect(resp.Extensions).To(Equal(map[string]any{"code": code}))
			Expect(resp.Message).To(Equal(message))
		},
		Entry("internal", errors.New("db down"), "INTERNAL_ERROR", "Internal Error"),
		Entry("plain Go error", stderrors.New("boom"), "INTERNAL_ERROR", "Internal Error"),
		Entry("not found", errors.NotFound.New("order o1"), "NOT_FOUND", "Not Found"),
		Entry("with a display message",
			errors.WithDisplayMessage(errors.NotFound.New("order o1"), "No such order."),
			"NOT_FOUND", "No such order."),
		Entry("unauthenticated", errors.Unauthenticated.New("x"), "UNAUTHENTICATED", "Unauthenticated"),
		Entry("permission denied", errors.PermissionDenied.New("x"), "PERMISSION_DENIED", "Permission Denied"),
		Entry("unknown", errors.Unknown.New("x"), "UNKNOWN", "Unknown"),
		Entry("sql.ErrNoRows", sql.ErrNoRows, "NOT_FOUND", "Record Not Found"),
	)

	It("keeps the field's path and location", func() {
		ctx := fieldCtx(nil, "Query", "order", "id")
		resp := present(ctx, errors.New("db down"))
		Expect(resp.Path.String()).To(Equal("order"))
		Expect(resp.Locations).To(ConsistOf(gqlerror.Location{Line: 2, Column: 3}))
	})

	It("reports internal errors only", func() {
		ctx := fieldCtx(nil, "Query", "order", "id")
		internal := errors.New("db down")
		present(ctx, internal)
		present(ctx, errors.NotFound.New("order o1"))
		present(ctx, errors.PermissionDenied.New("x"))

		Expect(rep.reported()).To(HaveLen(1))
		Expect(rep.reported()[0]).To(MatchError(internal.Error()))
	})

	It("handles an error passed without gqlgen's wrapping", func() {
		ctx := fieldCtx(nil, "Query", "order", "id")
		resp := errorpresenter.New(rep.report)(ctx, errors.NotFound.New("order o1"))
		Expect(resp.Extensions).To(Equal(map[string]any{"code": "NOT_FOUND"}))
	})
})

var _ = Describe("New, passing errors through", func() {
	It("leaves a failed type assertion to gqlgen's default presenter", func() {
		assertionErr := func() (err error) {
			defer func() { err = recover().(*runtime.TypeAssertionError) }()
			var v any = 1
			_ = v.(string)
			return nil
		}()
		ctx := fieldCtx(nil, "Query", "order")
		resp := errorpresenter.New(nil)(ctx, assertionErr)
		Expect(resp.Extensions).To(BeNil())
		Expect(resp.Message).To(Equal(assertionErr.Error()))
	})
})

var _ = Describe("New, for an error passed without gqlgen's wrapping", func() {
	var rep *reporter
	BeforeEach(func() { rep = &reporter{} })

	It("keeps an internal error with a cause whole", func() {
		err := errors.WithDisplayMessage(errors.InternalError.Wrap(stderrors.New("db down"), "query failed"), "Please retry.")
		resp := errorpresenter.New(rep.report)(fieldCtx(nil, "Query", "order"), err)
		Expect(resp.Message).To(Equal("Please retry."))
		Expect(resp.Extensions).To(Equal(map[string]any{"code": "INTERNAL_ERROR"}))
		Expect(rep.reported()).To(ConsistOf(err))
	})

	It("sends sql.ErrNoRows as NOT_FOUND", func() {
		resp := errorpresenter.New(rep.report)(fieldCtx(nil, "Query", "order"), sql.ErrNoRows)
		Expect(resp.Message).To(Equal("Record Not Found"))
		Expect(resp.Extensions).To(Equal(map[string]any{"code": "NOT_FOUND"}))
		Expect(rep.reported()).To(BeEmpty())
	})
})

var _ = Describe("New, logging", func() {
	var logs *bytes.Buffer

	BeforeEach(func() {
		logs = &bytes.Buffer{}
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
		DeferCleanup(func() { slog.SetDefault(previous) })
	})

	It("logs internal errors", func() {
		likeGqlgen(errorpresenter.New(nil))(fieldCtx(nil, "Query", "order"), errors.New("db down"))
		Expect(logs.String()).To(ContainSubstring("Internal Error Occurred"))
		Expect(logs.String()).To(ContainSubstring("db down"))
	})

	It("does not log other errors", func() {
		present := likeGqlgen(errorpresenter.New(nil))
		present(fieldCtx(nil, "Query", "order"), errors.NotFound.New("x"))
		present(fieldCtx(nil, "Mutation", "addOrderItem", "input"), errors.NotFound.New("x"))
		Expect(logs.String()).To(BeEmpty())
	})

	It("needs no request logger in the context", func() {
		Expect(func() {
			errorpresenter.New(nil)(context.Background(), errors.New("db down"))
		}).NotTo(Panic())
	})
})

var _ = DescribeTable("CodeName",
	func(code errors.ErrorCode, name string) {
		Expect(errorpresenter.CodeName(code)).To(Equal(name))
	},
	Entry("internal", errors.InternalError, "INTERNAL_ERROR"),
	Entry("not found", errors.NotFound, "NOT_FOUND"),
	Entry("invalid argument", errors.InvalidArgument, "INVALID_ARGUMENT"),
	Entry("unauthenticated", errors.Unauthenticated, "UNAUTHENTICATED"),
	Entry("permission denied", errors.PermissionDenied, "PERMISSION_DENIED"),
	Entry("unprocessable content", errors.UnprocessableContent, "UNPROCESSABLE_CONTENT"),
	Entry("unknown", errors.Unknown, "UNKNOWN"),
	Entry("a domain code, as written", errors.ErrorCode("LOCATION_NOT_ASSIGNED"), "LOCATION_NOT_ASSIGNED"),
)

var _ = Describe("Recover", func() {
	It("turns a panic value into an internal error", func() {
		err := errorpresenter.Recover()(fieldCtx(nil, "Query", "order"), "kaboom")
		Expect(errors.Code(err)).To(Equal(errors.InternalError))
		Expect(err.Error()).To(ContainSubstring("kaboom"))
	})

	It("keeps a panicked error", func() {
		original := errors.NotFound.New("x")
		Expect(errorpresenter.Recover()(fieldCtx(nil, "Query", "order"), original)).To(Equal(original))
	})
})
