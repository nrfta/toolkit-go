package usererrortest_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/nrfta/toolkit-go/graphql/errorpresenter"
	"github.com/nrfta/toolkit-go/graphql/errorpresenter/usererrortest"
	"github.com/nrfta/toolkit-go/usererror"
)

const serviceSDL = `
directive @shareable on OBJECT | FIELD_DEFINITION
scalar DateTime
type Query { ok: Boolean }

type SubmitOrderUserError implements UserError {
  field: [String!]
  code: String!
  message: String!
  lineGroupId: ID
  restrictedUntil: DateTime
  attempts: Int
}
`

type submissionDetails struct {
	LineGroupID     string     `json:"lineGroupId,omitempty"`
	RestrictedUntil *time.Time `json:"restrictedUntil,omitempty"`
	Attempts        int        `json:"attempts,omitempty"`
	internal        string
	Skipped         string `json:"-"`
}

func (submissionDetails) UserErrorType() string { return "SubmitOrderUserError" }

type undeclaredDetails struct{}

func (undeclaredDetails) UserErrorType() string { return "NoSuchUserError" }

type misnamedDetails struct {
	LineGroup string `json:"lineGroup"`
}

func (misnamedDetails) UserErrorType() string { return "SubmitOrderUserError" }

type reservedDetails struct {
	Code string `json:"code"`
}

func (reservedDetails) UserErrorType() string { return "SubmitOrderUserError" }

func loadSchema(extra string, withShared bool) *ast.Schema {
	sources := []*ast.Source{{Name: "service.graphqls", Input: serviceSDL + extra}}
	if withShared {
		sources = append(sources, &ast.Source{Name: "user_errors.graphqls", Input: errorpresenter.SDL})
	}
	schema, err := gqlparser.LoadSchema(sources...)
	Expect(err).NotTo(HaveOccurred())
	return schema
}

func response(entries ...map[string]any) *gqlerror.Error {
	return &gqlerror.Error{Message: "x", Extensions: map[string]any{
		"code": "INVALID_ARGUMENT", "userError": true, "userErrors": entries,
	}}
}

var _ = Describe("MatchUserErrorSchema", func() {
	var schema *ast.Schema

	BeforeEach(func() { schema = loadSchema("", true) })

	It("passes entries that match their types", func() {
		Expect(response(
			map[string]any{"__typename": "BasicUserError", "field": []string{"input", "sku"}, "code": "A", "message": "a"},
			map[string]any{"__typename": "BasicUserError", "field": nil, "code": "A", "message": "a"},
			map[string]any{
				"__typename": "SubmitOrderUserError", "field": nil, "code": "B", "message": "b",
				"lineGroupId": "lg1", "restrictedUntil": "2027-03-01T00:00:00Z", "attempts": 2,
			},
		)).To(usererrortest.MatchUserErrorSchema(schema))
	})

	It("passes entries read back from JSON", func() {
		Expect(response(map[string]any{
			"__typename": "SubmitOrderUserError", "field": []any{"input"}, "code": "B", "message": "b",
			"attempts": float64(2),
		})).To(usererrortest.MatchUserErrorSchema(schema))
	})

	DescribeTable("fails",
		func(entry map[string]any, reason string) {
			Expect(usererrortest.CheckUserErrors(schema, response(entry))).To(MatchError(ContainSubstring(reason)))
		},
		Entry("without __typename",
			map[string]any{"field": nil, "code": "A", "message": "a"}, "__typename"),
		Entry("for an undeclared type",
			map[string]any{"__typename": "Nope", "field": nil, "code": "A", "message": "a"}, `"Nope"`),
		Entry("for a type that isn't a UserError",
			map[string]any{"__typename": "Query", "field": nil, "code": "A", "message": "a"}, "UserError"),
		Entry("for an undeclared key",
			map[string]any{"__typename": "BasicUserError", "field": nil, "code": "A", "message": "a", "lineGroupId": "x"},
			`"lineGroupId"`),
		Entry("for a missing non-null field",
			map[string]any{"__typename": "BasicUserError", "field": nil, "message": "a"}, `"code"`),
		Entry("for a null non-null field",
			map[string]any{"__typename": "BasicUserError", "field": nil, "code": nil, "message": "a"}, `"code"`),
		Entry("for a string field set to a list",
			map[string]any{"__typename": "BasicUserError", "field": "input.sku", "code": "A", "message": "a"}, `"field"`),
		Entry("for a bad date-time",
			map[string]any{"__typename": "SubmitOrderUserError", "field": nil, "code": "A", "message": "a",
				"restrictedUntil": "March 1"}, `"restrictedUntil"`),
		Entry("for a non-integer Int",
			map[string]any{"__typename": "SubmitOrderUserError", "field": nil, "code": "A", "message": "a",
				"attempts": 1.5}, `"attempts"`),
	)

	It("fails an empty userErrors list", func() {
		resp := &gqlerror.Error{Message: "x", Extensions: map[string]any{"code": "A", "userErrors": []map[string]any{}}}
		Expect(usererrortest.CheckUserErrors(schema, resp)).To(MatchError(ContainSubstring("empty")))
	})

	It("fails a response without userErrors", func() {
		resp := &gqlerror.Error{Message: "x", Extensions: map[string]any{"code": "NOT_FOUND"}}
		Expect(usererrortest.CheckUserErrors(schema, resp)).To(MatchError(ContainSubstring("userErrors")))
	})
})

var _ = Describe("CheckDetails", func() {
	It("passes when every details type is declared with its keys, and every type has details", func() {
		schema := loadSchema("", true)
		Expect(usererrortest.CheckDetails(schema, submissionDetails{})).To(Succeed())
	})

	It("fails an undeclared type", func() {
		schema := loadSchema("", true)
		Expect(usererrortest.CheckDetails(schema, submissionDetails{}, undeclaredDetails{})).
			To(MatchError(ContainSubstring(`"NoSuchUserError"`)))
	})

	It("fails a key the type doesn't declare", func() {
		schema := loadSchema("", true)
		Expect(usererrortest.CheckDetails(schema, misnamedDetails{})).
			To(MatchError(ContainSubstring(`"lineGroup"`)))
	})

	It("fails a reserved key", func() {
		schema := loadSchema("", true)
		Expect(usererrortest.CheckDetails(schema, reservedDetails{})).
			To(MatchError(ContainSubstring(`reserved key "code"`)))
	})

	It("fails a declared type without details", func() {
		schema := loadSchema(`
type OtherUserError implements UserError { field: [String!] code: String! message: String! }`, true)
		Expect(usererrortest.CheckDetails(schema, submissionDetails{})).
			To(MatchError(ContainSubstring(`"OtherUserError"`)))
	})
})

var _ = Describe("CheckSharedSDL", func() {
	It("passes a schema that includes the shared file", func() {
		Expect(usererrortest.CheckSharedSDL(loadSchema("", true))).To(Succeed())
	})

	It("fails a copy that drifted", func() {
		drifted := `
interface UserError { field: [String] code: String! message: String! }
type BasicUserError implements UserError @shareable { field: [String] code: String! message: String! }`
		Expect(usererrortest.CheckSharedSDL(loadSchema(drifted, false))).
			To(MatchError(ContainSubstring("BasicUserError")))
	})

	It("fails a copy without @shareable", func() {
		unshared := `
interface UserError { field: [String!] code: String! message: String! }
type BasicUserError implements UserError { field: [String!] code: String! message: String! }`
		Expect(usererrortest.CheckSharedSDL(loadSchema(unshared, false))).
			To(MatchError(ContainSubstring("@shareable")))
	})

	It("fails a schema without the types", func() {
		schema, err := gqlparser.LoadSchema(&ast.Source{Input: "type Query { ok: Boolean }"})
		Expect(err).NotTo(HaveOccurred())
		Expect(usererrortest.CheckSharedSDL(schema)).To(MatchError(ContainSubstring("UserError")))
	})
})

var _ = Describe("Recorder", func() {
	It("keeps a failure for each mismatched response it observes", func() {
		rec := usererrortest.NewRecorder(loadSchema("", true))
		observe := rec.Observer()

		observe(context.Background(), nil, response(
			map[string]any{"__typename": "BasicUserError", "field": nil, "code": "A", "message": "a"}))
		Expect(rec.Failures()).To(BeEmpty())

		observe(context.Background(), nil, response(
			map[string]any{"__typename": "BasicUserError", "field": nil, "message": "a"}))
		Expect(rec.Failures()).To(HaveLen(1))

		rec.Reset()
		Expect(rec.Failures()).To(BeEmpty())
	})

	It("checks what the presenter sends", func() {
		rec := usererrortest.NewRecorder(loadSchema("", true))
		present := errorpresenter.New(nil, errorpresenter.WithObserver(rec.Observer()))
		resp := present(context.Background(), &usererror.Error{Message: "Bad.", Details: submissionDetails{LineGroupID: "lg1"}})
		Expect(resp.Extensions).To(HaveKey("userErrors"))
		Expect(rec.Failures()).To(BeEmpty())
	})
})
