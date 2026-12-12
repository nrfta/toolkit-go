package errorpresenter_test

import (
	"context"
	"sync"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// fieldCtx returns a context for a field of object, named name, whose
// definition declares the given arguments. A nil parent makes it a root
// field: like gqlgen's generated code, it first installs a placeholder field
// context for the root object, with no field.
func fieldCtx(parent context.Context, object, name string, args ...string) context.Context {
	def := &ast.FieldDefinition{Name: name}
	for _, a := range args {
		def.Arguments = append(def.Arguments, &ast.ArgumentDefinition{Name: a})
	}
	if parent == nil {
		parent = graphql.WithFieldContext(context.Background(), &graphql.FieldContext{Object: object})
	}
	return graphql.WithFieldContext(parent, &graphql.FieldContext{
		Object: object,
		Field: graphql.CollectedField{
			Field: &ast.Field{
				Alias:      name,
				Name:       name,
				Definition: def,
				Position:   &ast.Position{Line: 2, Column: 3},
			},
		},
	})
}

// likeGqlgen wraps a presenter so it receives errors as gqlgen passes them:
// a resolver error gets the field's location, then is wrapped on its path.
func likeGqlgen(present graphql.ErrorPresenterFunc) graphql.ErrorPresenterFunc {
	return func(ctx context.Context, err error) *gqlerror.Error {
		return present(ctx, graphql.ErrorOnPath(ctx, graphql.AddFieldLocationToError(ctx, err)))
	}
}

// reporter records what the presenter reports.
type reporter struct {
	mu   sync.Mutex
	errs []error
}

func (r *reporter) report(_ context.Context, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errs = append(r.errs, err)
}

func (r *reporter) reported() []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]error(nil), r.errs...)
}
