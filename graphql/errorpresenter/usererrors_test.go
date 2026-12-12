package errorpresenter_test

import (
	"context"
	"database/sql"
	stderrors "errors"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/neighborly/go-errors"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/nrfta/toolkit-go/graphql/errorpresenter"
	"github.com/nrfta/toolkit-go/usererror"
)

type submissionDetails struct {
	LineGroupID     string     `json:"lineGroupId,omitempty"`
	RestrictedUntil *time.Time `json:"restrictedUntil,omitempty"`
	Code            string     `json:"code,omitempty"` // collides; must be dropped
}

func (submissionDetails) UserErrorType() string { return "SubmitOrderUserError" }

type submissionError struct{ errs []*usererror.Error }

func (e *submissionError) Error() string                  { return "order o1 failed submission: lg1" }
func (e *submissionError) UserErrors() []*usererror.Error { return e.errs }
func (e *submissionError) DisplayMessage() string         { return "The order can't be submitted yet." }
func (e *submissionError) UserErrorCode() string          { return e.errs[0].Code }

type bareProvider struct{ errs []*usererror.Error }

func (e *bareProvider) Error() string                  { return "bare" }
func (e *bareProvider) UserErrors() []*usererror.Error { return e.errs }

// unencodable can't be JSON-encoded.
type unencodable struct {
	Ch chan int `json:"ch"`
}

func (unencodable) UserErrorType() string { return "SubmitOrderUserError" }

// nullDetails encodes as JSON null.
type nullDetails struct{}

func (nullDetails) UserErrorType() string        { return "SubmitOrderUserError" }
func (nullDetails) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

// codedAction is a Locator that also sets the top-level code.
type codedAction struct{ actionError }

func (codedAction) UserErrorCode() string { return "ACTION_REJECTED" }

type actionError struct {
	index  int
	action string
	err    error
}

func (e *actionError) Error() string { return "action: " + e.err.Error() }
func (e *actionError) Unwrap() error { return e.err }
func (e *actionError) UserErrorPath() usererror.Path {
	p := usererror.Field("actions").Index(e.index)
	if e.action != "" {
		p = p.Field(e.action)
	}
	return p
}

var _ = Describe("New, for user errors", func() {
	var (
		rep      *reporter
		observed []*gqlerror.Error
		present  graphql.ErrorPresenterFunc
		mutation context.Context // a root mutation field taking input
		byID     context.Context // a root mutation field taking id
		query    context.Context // a root query field taking input
		nested   context.Context // a payload field under a root mutation
	)

	BeforeEach(func() {
		rep = &reporter{}
		observed = nil
		present = likeGqlgen(errorpresenter.New(rep.report, errorpresenter.WithObserver(
			func(_ context.Context, _ error, resp *gqlerror.Error) { observed = append(observed, resp) },
		)))
		mutation = fieldCtx(nil, "Mutation", "addOrderItem", "input")
		byID = fieldCtx(nil, "Mutation", "submitOrder", "id")
		query = fieldCtx(nil, "Query", "products", "input")
		nested = fieldCtx(fieldCtx(nil, "Mutation", "addOrderItem", "input"), "AddOrderItemPayload", "order")
	})

	userErrors := func(resp *gqlerror.Error) []map[string]any {
		entries, ok := resp.Extensions["userErrors"].([]map[string]any)
		Expect(ok).To(BeTrue(), "userErrors is %#v", resp.Extensions["userErrors"])
		return entries
	}

	Describe("an Error", func() {
		It("sends one BasicUserError under the input root", func() {
			resp := present(mutation, &usererror.Error{
				Code: "SKU_TAKEN", Message: "SKU is taken.", Path: usererror.Field("sku"),
			})

			Expect(resp.Message).To(Equal("SKU is taken."))
			Expect(resp.Path.String()).To(Equal("addOrderItem"))
			Expect(resp.Locations).To(ConsistOf(gqlerror.Location{Line: 2, Column: 3}))
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
			Expect(resp.Extensions["userError"]).To(BeTrue())
			Expect(userErrors(resp)).To(Equal([]map[string]any{{
				"__typename": "BasicUserError",
				"field":      []string{"input", "sku"},
				"code":       "SKU_TAKEN",
				"message":    "SKU is taken.",
			}}))
		})

		It("uses the default code when none is set", func() {
			resp := present(mutation, &usererror.Error{Message: "Bad."})
			Expect(userErrors(resp)[0]["code"]).To(Equal(usererror.DefaultCode))
		})

		It("sends a null field when nothing locates it", func() {
			resp := present(byID, &usererror.Error{Message: "Bad."})
			Expect(userErrors(resp)[0]).To(HaveKeyWithValue("field", BeNil()))
		})

		It("uses no input root for a field without an input argument", func() {
			resp := present(byID, &usererror.Error{Message: "Bad.", Path: usererror.Field("note")})
			Expect(userErrors(resp)[0]["field"]).To(Equal([]string{"note"}))
		})

		It("is converted in a query too", func() {
			resp := present(query, &usererror.Error{Message: "Bad.", Path: usererror.Field("q")})
			Expect(userErrors(resp)[0]["field"]).To(Equal([]string{"input", "q"}))
		})

		It("is found under a go-errors wrap, and is not reported", func() {
			resp := present(mutation, errors.Wrap(&usererror.Error{Message: "Bad."}, "adding"))
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
			Expect(resp.Message).To(Equal("Bad."))
			Expect(rep.reported()).To(BeEmpty())
		})

		It("never shows its cause", func() {
			resp := present(mutation, &usererror.Error{Message: "Bad.", Cause: errors.New("db down")})
			Expect(resp.Message).To(Equal("Bad."))
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
			Expect(rep.reported()).To(BeEmpty())
		})
	})

	Describe("a List", func() {
		It("sends one entry per error and joins messages with a semicolon", func() {
			var list usererror.List
			list.Append(&usererror.Error{Message: "Name is required.", Path: usererror.Field("name")})
			list.Append(&usererror.Error{Code: "SKU_TAKEN", Message: "SKU is taken.", Path: usererror.Field("sku")})

			resp := present(mutation, list.ErrOrNil())
			Expect(resp.Message).To(Equal("Name is required.; SKU is taken."))
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
			entries := userErrors(resp)
			Expect(entries).To(HaveLen(2))
			Expect(entries[0]["field"]).To(Equal([]string{"input", "name"}))
			Expect(entries[1]["code"]).To(Equal("SKU_TAKEN"))
		})
	})

	Describe("a Provider", func() {
		restricted := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)

		It("sends its errors with their details, its own message and its code", func() {
			resp := present(byID, &submissionError{errs: []*usererror.Error{{
				Code:    "SERVICE_CHANGE_RESTRICTED",
				Message: "This plan can't be downgraded until March 1, 2027.",
				Details: submissionDetails{LineGroupID: "lg1", RestrictedUntil: &restricted, Code: "X"},
			}}})

			Expect(resp.Message).To(Equal("The order can't be submitted yet."))
			Expect(resp.Extensions["code"]).To(Equal("SERVICE_CHANGE_RESTRICTED"))
			Expect(userErrors(resp)).To(Equal([]map[string]any{{
				"__typename":      "SubmitOrderUserError",
				"field":           nil,
				"code":            "SERVICE_CHANGE_RESTRICTED",
				"message":         "This plan can't be downgraded until March 1, 2027.",
				"lineGroupId":     "lg1",
				"restrictedUntil": "2027-03-01T00:00:00Z",
			}}))
		})

		It("joins its errors' messages when it has no display message", func() {
			resp := present(mutation, &bareProvider{errs: []*usererror.Error{{Message: "A."}, {Message: "B."}}})
			Expect(resp.Message).To(Equal("A.; B."))
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
		})
	})

	Describe("a Locator", func() {
		applyCtx := func() context.Context { return fieldCtx(nil, "Mutation", "applyOrderChanges", "input") }

		It("puts its path in front of a field error's path", func() {
			resp := present(applyCtx(), &actionError{index: 2, action: "updateItemQuantity", err: &usererror.Error{
				Code: "QUANTITY_TOO_LOW", Message: "Quantity must be at least 1.", Path: usererror.Field("quantity"),
			}})
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
			Expect(resp.Message).To(Equal("Quantity must be at least 1."))
			Expect(userErrors(resp)[0]["field"]).To(Equal(
				[]string{"input", "actions", "2", "updateItemQuantity", "quantity"}))
		})

		It("locates a go-errors error, with that error's code and message", func() {
			inner := errors.WithDisplayMessage(errors.NotFound.New("item i1"), "That item is gone.")
			resp := present(applyCtx(), &actionError{index: 2, action: "updateItemQuantity", err: inner})

			Expect(resp.Extensions["code"]).To(Equal("NOT_FOUND"))
			Expect(resp.Message).To(Equal("That item is gone."))
			Expect(userErrors(resp)).To(Equal([]map[string]any{{
				"__typename": "BasicUserError",
				"field":      []string{"input", "actions", "2", "updateItemQuantity"},
				"code":       "NOT_FOUND",
				"message":    "That item is gone.",
			}}))
		})

		It("is found in an errors.Join, as a failed rollback adds one", func() {
			located := &actionError{index: 2, action: "updateItemQuantity", err: &usererror.Error{
				Code: "QUANTITY_TOO_LOW", Message: "Quantity must be at least 1.", Path: usererror.Field("quantity"),
			}}
			resp := present(applyCtx(), stderrors.Join(located, stderrors.New("rollback failed")))
			Expect(resp.Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
			Expect(resp.Message).To(Equal("Quantity must be at least 1."))
			Expect(userErrors(resp)[0]["field"]).To(Equal(
				[]string{"input", "actions", "2", "updateItemQuantity", "quantity"}))
			Expect(rep.errs).To(BeEmpty())
		})

		It("sends what the single mutation sends", func() {
			inner := errors.ErrorCode("LOCATION_NOT_ASSIGNED").New("x")
			single := present(mutation, inner)
			batched := present(applyCtx(), &actionError{index: 0, action: "addItem", err: inner})
			Expect(batched.Extensions["code"]).To(Equal(single.Extensions["code"]))
			Expect(batched.Message).To(Equal(single.Message))
		})

		It("passes an internal error to the base presenter", func() {
			internal := errors.New("db down")
			resp := present(applyCtx(), &actionError{index: 1, err: internal})
			Expect(resp.Extensions).To(Equal(map[string]any{"code": "INTERNAL_ERROR"}))
			Expect(rep.reported()).To(HaveLen(1))
			Expect(observed).To(BeEmpty())
		})

		It("lets its own Coder set the top-level code", func() {
			resp := present(applyCtx(), &codedAction{actionError{index: 0, err: errors.NotFound.New("x")}})
			Expect(resp.Extensions["code"]).To(Equal("ACTION_REJECTED"))
			Expect(userErrors(resp)[0]["code"]).To(Equal("NOT_FOUND"))
		})

		It("is converted in a query too, like every usererror type", func() {
			resp := present(query, &actionError{index: 1, err: errors.NotFound.New("x")})
			Expect(resp.Extensions["code"]).To(Equal("NOT_FOUND"))
			Expect(userErrors(resp)[0]["field"]).To(Equal([]string{"input", "actions", "1"}))
		})

		It("passes a permission error to the base presenter", func() {
			resp := present(applyCtx(), &actionError{index: 1, err: errors.PermissionDenied.New("x")})
			Expect(resp.Extensions).To(Equal(map[string]any{"code": "PERMISSION_DENIED"}))
		})
	})

	Describe("a plain go-errors error", func() {
		It("on a root mutation field, sends one BasicUserError at the input root", func() {
			resp := present(mutation, errors.WithDisplayMessage(
				errors.ErrorCode("LOCATION_NOT_ASSIGNED").New("location l1"),
				"Pick one of the account's locations.",
			))
			Expect(resp.Message).To(Equal("Pick one of the account's locations."))
			Expect(resp.Extensions["code"]).To(Equal("LOCATION_NOT_ASSIGNED"))
			Expect(userErrors(resp)).To(Equal([]map[string]any{{
				"__typename": "BasicUserError",
				"field":      []string{"input"},
				"code":       "LOCATION_NOT_ASSIGNED",
				"message":    "Pick one of the account's locations.",
			}}))
		})

		It("on a mutation without an input argument, sends a null field", func() {
			resp := present(byID, errors.NotFound.New("order o1"))
			Expect(resp.Extensions["code"]).To(Equal("NOT_FOUND"))
			Expect(userErrors(resp)[0]).To(HaveKeyWithValue("field", BeNil()))
		})

		It("treats sql.ErrNoRows as NOT_FOUND, as the base presenter does", func() {
			resp := present(mutation, sql.ErrNoRows)
			Expect(resp.Extensions["code"]).To(Equal("NOT_FOUND"))
			Expect(resp.Message).To(Equal("Record Not Found"))
			Expect(userErrors(resp)[0]["code"]).To(Equal("NOT_FOUND"))
			Expect(rep.reported()).To(BeEmpty())
		})

		It("keeps the base response on a query", func() {
			resp := present(query, errors.NotFound.New("x"))
			Expect(resp.Extensions).To(Equal(map[string]any{"code": "NOT_FOUND"}))
		})

		It("keeps the base response on a nested payload field", func() {
			resp := present(nested, errors.NotFound.New("x"))
			Expect(resp.Extensions).To(Equal(map[string]any{"code": "NOT_FOUND"}))
			Expect(resp.Path.String()).To(Equal("addOrderItem.order"))
		})

		DescribeTable("keeps the base response for codes the user can't fix",
			func(err error, code string) {
				resp := present(mutation, err)
				Expect(resp.Extensions).To(Equal(map[string]any{"code": code}))
			},
			Entry("internal", errors.New("x"), "INTERNAL_ERROR"),
			Entry("unauthenticated", errors.Unauthenticated.New("x"), "UNAUTHENTICATED"),
			Entry("permission denied", errors.PermissionDenied.New("x"), "PERMISSION_DENIED"),
			Entry("unknown", errors.Unknown.New("x"), "UNKNOWN"),
		)
	})

	Describe("details that can't be sent", func() {
		It("treats a nil details pointer as no details", func() {
			var details *submissionDetails
			resp := present(mutation, &usererror.Error{Message: "Bad.", Details: details})
			Expect(userErrors(resp)[0]["__typename"]).To(Equal("BasicUserError"))
		})

		It("sends the entry without details it can't encode", func() {
			resp := present(mutation, &usererror.Error{Code: "A", Message: "Bad.", Details: unencodable{}})
			Expect(userErrors(resp)).To(Equal([]map[string]any{{
				"__typename": "SubmitOrderUserError",
				"field":      []string{"input"},
				"code":       "A",
				"message":    "Bad.",
			}}))
		})
	})

	It("sends the entry when its details encode as null", func() {
		resp := present(mutation, &usererror.Error{Code: "A", Message: "Bad.", Details: nullDetails{}})
		Expect(userErrors(resp)).To(Equal([]map[string]any{{
			"__typename": "SubmitOrderUserError",
			"field":      []string{"input"},
			"code":       "A",
			"message":    "Bad.",
		}}))
	})

	Describe("an error passed without gqlgen's wrapping", func() {
		It("never looks for gqlgen's error inside a user error's Cause", func() {
			inner := &usererror.Error{Message: "Inner."}
			outer := &usererror.Error{Message: "Outer.", Cause: gqlerror.WrapPath(nil, inner)}
			resp := errorpresenter.New(rep.report)(mutation, outer)
			Expect(resp.Message).To(Equal("Outer."))
		})

		It("is converted the same way", func() {
			raw := errorpresenter.New(rep.report)
			resp := raw(mutation, errors.NotFound.New("x"))
			Expect(resp.Extensions["code"]).To(Equal("NOT_FOUND"))
			Expect(userErrors(resp)[0]["field"]).To(Equal([]string{"input"}))

			resp = raw(mutation, &usererror.Error{Message: "Bad.", Path: usererror.Field("sku")})
			Expect(userErrors(resp)[0]["field"]).To(Equal([]string{"input", "sku"}))
		})
	})

	Describe("observers", func() {
		It("are called for user errors only", func() {
			present(mutation, &usererror.Error{Message: "Bad."})
			present(mutation, errors.New("db down"))
			Expect(observed).To(HaveLen(1))
			Expect(observed[0].Extensions["code"]).To(Equal("INVALID_ARGUMENT"))
		})
	})
})
