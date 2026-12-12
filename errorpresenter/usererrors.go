package errorpresenter

import (
	"context"
	"database/sql"
	"encoding/json"
	stderrors "errors"
	"log/slog"
	"reflect"

	"github.com/99designs/gqlgen/graphql"
	"github.com/neighborly/go-errors"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/nrfta/toolkit-go/usererror"
)

const (
	// BasicUserErrorType is the __typename of an entry without details.
	BasicUserErrorType = "BasicUserError"

	// defaultTopLevelCode is the top-level code of a usererror type whose
	// error doesn't set one with usererror.Coder.
	defaultTopLevelCode = "INVALID_ARGUMENT"
)

// reservedKeys are the entry keys a Details value can't set.
var reservedKeys = []string{"__typename", "field", "code", "message"}

// IsReservedKey reports whether key is one of an entry's own keys, which a
// usererror.Details value can't set.
func IsReservedKey(key string) bool {
	for _, k := range reservedKeys {
		if k == key {
			return true
		}
	}
	return false
}

// userErrorResponse is a user error's top-level code and message and its
// entries, before rendering.
type userErrorResponse struct {
	code    string
	message string
	entries []entry
}

type entry struct {
	typename string
	path     usererror.Path
	code     string
	message  string
	details  usererror.Details
}

// presentUserError returns the response for a user error, or nil when e is
// not one and the base presenter decides.
func presentUserError(ctx context.Context, e error) *gqlerror.Error {
	err := e
	var gqlErr *gqlerror.Error
	if stderrors.As(e, &gqlErr) {
		if inner := gqlErr.Unwrap(); inner != nil {
			err = inner
		}
	}

	// The base presenter sends a raw sql.ErrNoRows as NOT_FOUND; do the same.
	if err == sql.ErrNoRows {
		err = codedError(err)
	}

	if !usererror.IsUserFacing(err) {
		return nil
	}
	if _, typed := usererror.Find(err); !typed && !isRootMutationField(ctx) {
		return nil
	}

	c := convert(err)
	root := inputRoot(ctx)

	entries := make([]map[string]any, len(c.entries))
	for i, en := range c.entries {
		entries[i] = en.render(ctx, root)
	}

	resp := graphql.DefaultErrorPresenter(ctx, e)
	resp.Message = c.message
	resp.Extensions = map[string]any{
		"code":       c.code,
		"userError":  true,
		"userErrors": entries,
	}
	return resp
}

// convert turns a user-facing error into a code, a message and entries. The
// node usererror.Find returns decides; without one, err is a plain go-errors
// error. The switch handles each type Find returns, so keep the two in step.
func convert(err error) userErrorResponse {
	node, ok := usererror.Find(err)
	if !ok {
		code := CodeName(errors.Code(err))
		message := errors.DisplayMessage(err)
		return userErrorResponse{
			code:    code,
			message: message,
			entries: []entry{{typename: BasicUserErrorType, code: code, message: message}},
		}
	}

	var c userErrorResponse
	switch n := node.(type) {
	case usererror.Locator:
		c = convert(n.Unwrap())
		prefix := n.UserErrorPath()
		for i := range c.entries {
			c.entries[i].path = prefix.Field(c.entries[i].path...)
		}
	case usererror.Provider:
		errs := n.UserErrors()
		c = userErrorResponse{code: defaultTopLevelCode, message: displayMessage(n, errs)}
		for _, ue := range errs {
			c.entries = append(c.entries, fromError(ue))
		}
	case *usererror.List:
		c = userErrorResponse{code: defaultTopLevelCode, message: n.DisplayMessage()}
		for _, ue := range n.Errs {
			c.entries = append(c.entries, fromError(ue))
		}
	case *usererror.Error:
		c = userErrorResponse{code: defaultTopLevelCode, message: n.Message, entries: []entry{fromError(n)}}
	}

	if coder, ok := node.(usererror.Coder); ok {
		if code := coder.UserErrorCode(); code != "" {
			c.code = code
		}
	}
	return c
}

func fromError(e *usererror.Error) entry {
	en := entry{
		typename: BasicUserErrorType,
		path:     e.Path,
		code:     e.Code,
		message:  e.Message,
		details:  nonNil(e.Details),
	}
	if en.code == "" {
		en.code = usererror.DefaultCode
	}
	if en.details != nil {
		en.typename = en.details.UserErrorType()
	}
	return en
}

// nonNil returns d, or nil when d is a nil pointer, which would panic on a
// value-receiver UserErrorType.
func nonNil(d usererror.Details) usererror.Details {
	if d == nil {
		return nil
	}
	if v := reflect.ValueOf(d); v.Kind() == reflect.Pointer && v.IsNil() {
		return nil
	}
	return d
}

// displayMessage is a Provider's own DisplayMessage, or its errors' messages
// joined.
func displayMessage(p usererror.Provider, errs []*usererror.Error) string {
	if dm, ok := p.(interface{ DisplayMessage() string }); ok {
		return dm.DisplayMessage()
	}
	return usererror.JoinMessages(errs)
}

// render builds the wire entry. Details keys come first, so the entry's own
// keys win over any that collide. Details that can't be encoded as a JSON
// object are left out and logged; the entry is still sent.
func (en entry) render(ctx context.Context, root usererror.Path) map[string]any {
	out := map[string]any{}
	if en.details != nil {
		if err := encodeDetails(en.details, out); err != nil {
			slog.WarnContext(ctx, "User error details not sent",
				slog.String("type", en.typename), slog.String("error", err.Error()))
			out = map[string]any{}
		}
		for _, key := range reservedKeys {
			delete(out, key)
		}
	}

	var field any
	if path := root.Field(en.path...); len(path) > 0 {
		field = []string(path)
	}

	out["__typename"] = en.typename
	out["field"] = field
	out["code"] = en.code
	out["message"] = en.message
	return out
}

// encodeDetails writes d's JSON fields into out.
func encodeDetails(d usererror.Details, out map[string]any) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &out)
}

// isRootMutationField reports whether ctx is a root field of a mutation. A
// root field's Object is Mutation; a nested field's is its parent type. Its
// parent is the placeholder gqlgen installs for the root object, which has
// Object Mutation but no field, so it is checked by having a field.
func isRootMutationField(ctx context.Context) bool {
	fc := graphql.GetFieldContext(ctx)
	return fc != nil && fc.Object == "Mutation" && fc.Field.Field != nil
}

// inputRoot is ["input"] when the failing field declares an input argument.
func inputRoot(ctx context.Context) usererror.Path {
	fc := graphql.GetFieldContext(ctx)
	if fc == nil || fc.Field.Field == nil || fc.Field.Definition == nil {
		return nil
	}
	if fc.Field.Definition.Arguments.ForName("input") != nil {
		return usererror.Field("input")
	}
	return nil
}
