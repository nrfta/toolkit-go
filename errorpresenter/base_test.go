package errorpresenter_test

import (
	"database/sql"
	stderrors "errors"

	"github.com/99designs/gqlgen/graphql"
	"github.com/neighborly/go-errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/nrfta/toolkit-go/errorpresenter"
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
