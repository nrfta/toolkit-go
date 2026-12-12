package usererror_test

import (
	stderrors "errors"
	"fmt"

	"github.com/neighborly/go-errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/nrfta/toolkit-go/usererror"
)

type submissionDetails struct {
	LineGroupID string `json:"lineGroupId,omitempty"`
}

func (submissionDetails) UserErrorType() string { return "SubmitOrderUserError" }

// provider stands in for a domain error that keeps its own log form.
type provider struct{ errs []*usererror.Error }

func (p *provider) Error() string                  { return "order o1 failed: lg1" }
func (p *provider) UserErrors() []*usererror.Error { return p.errs }
func (p *provider) DisplayMessage() string         { return "Fix the order." }
func (p *provider) UserErrorCode() string          { return "SERVICE_CHANGE_RESTRICTED" }

// locator stands in for a wrapper that says where its error happened.
type locator struct {
	path usererror.Path
	err  error
}

func (l *locator) Error() string                 { return "action: " + l.err.Error() }
func (l *locator) Unwrap() error                 { return l.err }
func (l *locator) UserErrorPath() usererror.Path { return l.path }

var _ usererror.Provider = (*provider)(nil)
var _ usererror.Coder = (*provider)(nil)
var _ usererror.Locator = (*locator)(nil)
var _ usererror.Details = submissionDetails{}
var _ usererror.Provider = (*usererror.Error)(nil)
var _ usererror.Provider = (*usererror.List)(nil)

var _ = Describe("Path", func() {
	It("builds a path from field names", func() {
		Expect(usererror.Field("input", "sku")).To(Equal(usererror.Path{"input", "sku"}))
	})

	It("appends list indexes and fields", func() {
		p := usererror.Field("actions").Index(2).Field("updateItemQuantity", "quantity")
		Expect(p).To(Equal(usererror.Path{"actions", "2", "updateItemQuantity", "quantity"}))
	})

	It("never changes the path it extends", func() {
		base := make(usererror.Path, 1, 8)
		base[0] = "actions"
		a := base.Index(1)
		b := base.Index(2)
		Expect(a).To(Equal(usererror.Path{"actions", "1"}))
		Expect(b).To(Equal(usererror.Path{"actions", "2"}))
		Expect(base).To(Equal(usererror.Path{"actions"}))
	})
})

var _ = Describe("Error", func() {
	It("provides itself as its one user error", func() {
		err := &usererror.Error{Message: "Bad."}
		Expect(err.UserErrors()).To(Equal([]*usererror.Error{err}))
	})

	It("shows its message and keeps its cause for errors.Is and errors.As", func() {
		cause := errors.NotFound.New("variant v1 not found")
		err := &usererror.Error{Code: "UNKNOWN_VARIANT", Message: "Pick a variant.", Cause: cause}

		Expect(err.Error()).To(Equal("Pick a variant."))
		Expect(err.DisplayMessage()).To(Equal("Pick a variant."))
		Expect(stderrors.Is(err, cause)).To(BeTrue())
		Expect(stderrors.Unwrap(err)).To(Equal(cause))
	})
})

var _ = Describe("List", func() {
	It("is nil when empty", func() {
		var list usererror.List
		Expect(list.ErrOrNil()).To(BeNil())
	})

	It("joins its messages with a semicolon", func() {
		var list usererror.List
		list.Append(&usererror.Error{Message: "Name is required."})
		list.Append(&usererror.Error{Message: "SKU is taken."})

		err := list.ErrOrNil()
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(Equal("Name is required.; SKU is taken."))
		Expect(list.DisplayMessage()).To(Equal("Name is required.; SKU is taken."))
	})

	It("lets errors.As and errors.Is reach each error", func() {
		cause := stderrors.New("cause")
		var list usererror.List
		list.Append(&usererror.Error{Message: "first"})
		list.Append(&usererror.Error{Message: "second", Cause: cause})

		var target *usererror.Error
		Expect(stderrors.As(list.ErrOrNil(), &target)).To(BeTrue())
		Expect(target.Message).To(Equal("first"))
		Expect(stderrors.Is(list.ErrOrNil(), cause)).To(BeTrue())
	})
})

var _ = Describe("Find", func() {
	It("finds nothing in a plain go-errors error", func() {
		_, ok := usererror.Find(errors.NotFound.New("nope"))
		Expect(ok).To(BeFalse())
	})

	It("finds an Error under a go-errors wrap", func() {
		inner := &usererror.Error{Message: "Pick a variant."}
		found, ok := usererror.Find(errors.Wrap(inner, "adding item"))
		Expect(ok).To(BeTrue())
		Expect(found).To(BeIdenticalTo(inner))
	})

	It("finds an Error under fmt.Errorf", func() {
		inner := &usererror.Error{Message: "Pick a variant."}
		found, ok := usererror.Find(fmt.Errorf("adding item: %w", inner))
		Expect(ok).To(BeTrue())
		Expect(found).To(BeIdenticalTo(inner))
	})

	It("returns the outermost user error", func() {
		inner := &usererror.Error{Message: "Quantity must be positive."}
		outer := &locator{path: usererror.Field("actions").Index(0), err: inner}
		found, ok := usererror.Find(errors.Wrap(outer, "applying"))
		Expect(ok).To(BeTrue())
		Expect(found).To(BeIdenticalTo(outer))
	})

	It("never looks inside an Error's cause", func() {
		buried := &usererror.Error{Message: "buried"}
		outer := &usererror.Error{Message: "outer", Cause: buried}
		found, _ := usererror.Find(outer)
		Expect(found).To(BeIdenticalTo(outer))
	})

	It("finds an Error in an errors.Join branch", func() {
		inner := &usererror.Error{Message: "Pick a variant."}
		joined := stderrors.Join(fmt.Errorf("adding item: %w", inner), stderrors.New("rollback failed"))
		found, ok := usererror.Find(fmt.Errorf("applying: %w", joined))
		Expect(ok).To(BeTrue())
		Expect(found).To(BeIdenticalTo(inner))
	})

	It("returns the first branch's user error, as errors.As does", func() {
		first := &usererror.Error{Message: "first"}
		second := &usererror.Error{Message: "second"}
		found, ok := usererror.Find(stderrors.Join(stderrors.New("plain"), first, second))
		Expect(ok).To(BeTrue())
		Expect(found).To(BeIdenticalTo(first))
	})

	It("finds nothing in a join without a user error", func() {
		_, ok := usererror.Find(stderrors.Join(stderrors.New("a"), errors.NotFound.New("b")))
		Expect(ok).To(BeFalse())
	})

	It("finds a List and a Provider", func() {
		var list usererror.List
		list.Append(&usererror.Error{Message: "a"})
		found, ok := usererror.Find(list.ErrOrNil())
		Expect(ok).To(BeTrue())
		Expect(found).To(BeAssignableToTypeOf(&usererror.List{}))

		p := &provider{}
		found, ok = usererror.Find(p)
		Expect(ok).To(BeTrue())
		Expect(found).To(BeIdenticalTo(p))
	})
})

var _ = Describe("IsUserFacing", func() {
	DescribeTable("go-errors codes",
		func(err error, want bool) {
			Expect(usererror.IsUserFacing(err)).To(Equal(want))
		},
		Entry("NotFound", errors.NotFound.New("x"), true),
		Entry("InvalidArgument", errors.InvalidArgument.New("x"), true),
		Entry("UnprocessableContent", errors.UnprocessableContent.New("x"), true),
		Entry("a domain code", errors.ErrorCode("LOCATION_NOT_ASSIGNED").New("x"), true),
		Entry("InternalError", errors.InternalError.New("x"), false),
		Entry("Unauthenticated", errors.Unauthenticated.New("x"), false),
		Entry("PermissionDenied", errors.PermissionDenied.New("x"), false),
		Entry("Unknown", errors.Unknown.New("x"), false),
		Entry("a plain Go error", stderrors.New("x"), false),
		Entry("nil", nil, false),
	)

	It("treats every usererror type as user-facing", func() {
		Expect(usererror.IsUserFacing(&usererror.Error{Message: "x"})).To(BeTrue())
		Expect(usererror.IsUserFacing(&provider{})).To(BeTrue())

		var list usererror.List
		list.Append(&usererror.Error{Message: "x"})
		Expect(usererror.IsUserFacing(list.ErrOrNil())).To(BeTrue())
	})

	It("keeps an Error user-facing when its cause is internal", func() {
		err := &usererror.Error{Message: "x", Cause: errors.InternalError.New("db down")}
		Expect(usererror.IsUserFacing(err)).To(BeTrue())
	})

	It("keeps an Error user-facing under a go-errors wrap", func() {
		Expect(usererror.IsUserFacing(errors.Wrap(&usererror.Error{Message: "x"}, "ctx"))).To(BeTrue())
	})

	It("follows a Locator to its wrapped error", func() {
		Expect(usererror.IsUserFacing(&locator{err: errors.NotFound.New("x")})).To(BeTrue())
		Expect(usererror.IsUserFacing(&locator{err: &usererror.Error{Message: "x"}})).To(BeTrue())
		Expect(usererror.IsUserFacing(&locator{err: errors.InternalError.New("x")})).To(BeFalse())
		Expect(usererror.IsUserFacing(&locator{err: errors.PermissionDenied.New("x")})).To(BeFalse())
	})
})

var _ = DescribeTable("IsUserFacingCode",
	func(code errors.ErrorCode, want bool) {
		Expect(usererror.IsUserFacingCode(code)).To(Equal(want))
	},
	Entry("NotFound", errors.NotFound, true),
	Entry("InvalidArgument", errors.InvalidArgument, true),
	Entry("UnprocessableContent", errors.UnprocessableContent, true),
	Entry("a domain code", errors.ErrorCode("SKU_TAKEN"), true),
	Entry("InternalError", errors.InternalError, false),
	Entry("Unauthenticated", errors.Unauthenticated, false),
	Entry("PermissionDenied", errors.PermissionDenied, false),
	Entry("Unknown", errors.Unknown, false),
)
