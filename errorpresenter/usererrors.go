package errorpresenter

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/neighborly/go-errors"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/nrfta/toolkit-go/usererror"
)

const (
	// BasicUserErrorType is the __typename of an entry without details.
	BasicUserErrorType = "BasicUserError"

	// typedCode is the top-level code of a usererror type that sets none.
	typedCode = "INVALID_ARGUMENT"
)

// reservedKeys are the entry keys a Details value can't set.
var reservedKeys = []string{"__typename", "field", "code", "message"}

// converted is a user error ready to send.
type converted struct {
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
		entries[i] = en.render(root)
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
// error.
func convert(err error) converted {
	node, ok := usererror.Find(err)
	if !ok {
		code := CodeName(errors.Code(err))
		message := errors.DisplayMessage(err)
		return converted{
			code:    code,
			message: message,
			entries: []entry{{typename: BasicUserErrorType, code: code, message: message}},
		}
	}

	var c converted
	switch n := node.(type) {
	case usererror.Locator:
		c = convert(n.Unwrap())
		prefix := n.UserErrorPath()
		for i := range c.entries {
			c.entries[i].path = prefix.Field(c.entries[i].path...)
		}
	case usererror.Provider:
		errs := n.UserErrors()
		c = converted{code: typedCode, message: displayMessage(n, errs)}
		for _, ue := range errs {
			c.entries = append(c.entries, fromError(ue))
		}
	case *usererror.List:
		c = converted{code: typedCode, message: n.DisplayMessage()}
		for _, ue := range n.Errs {
			c.entries = append(c.entries, fromError(ue))
		}
	case *usererror.Error:
		c = converted{code: typedCode, message: n.Message, entries: []entry{fromError(n)}}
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
		details:  e.Details,
	}
	if en.code == "" {
		en.code = usererror.DefaultCode
	}
	if e.Details != nil {
		en.typename = e.Details.UserErrorType()
	}
	return en
}

// displayMessage is a Provider's own DisplayMessage, or its errors' messages
// joined with "; ".
func displayMessage(p usererror.Provider, errs []*usererror.Error) string {
	if dm, ok := p.(interface{ DisplayMessage() string }); ok {
		return dm.DisplayMessage()
	}
	messages := make([]string, len(errs))
	for i, e := range errs {
		messages[i] = e.Message
	}
	return strings.Join(messages, "; ")
}

// render builds the wire entry. Details keys come first, so the entry's own
// keys win over any that collide.
func (en entry) render(root usererror.Path) map[string]any {
	out := map[string]any{}
	if en.details != nil {
		if raw, err := json.Marshal(en.details); err == nil {
			_ = json.Unmarshal(raw, &out)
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
