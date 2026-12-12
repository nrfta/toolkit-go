// Package usererrortest checks a service's user errors against its GraphQL
// schema: the entries it sends, the usererror.Details types it declares, and
// its copy of the shared SDL.
package usererrortest

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/onsi/gomega/types"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/nrfta/toolkit-go/errorpresenter"
	"github.com/nrfta/toolkit-go/usererror"
)

const userErrorInterface = "UserError"

// CheckUserErrors checks every extensions.userErrors entry of resp against
// the schema type its __typename names: the type implements UserError, every
// key is a field of it, every non-null field is present and not null, and
// each value has its type's shape.
func CheckUserErrors(schema *ast.Schema, resp *gqlerror.Error) error {
	if resp == nil {
		return fmt.Errorf("no error response")
	}
	raw, ok := resp.Extensions["userErrors"]
	if !ok {
		return fmt.Errorf("response has no userErrors: %v", resp.Extensions)
	}

	// Round-trip through JSON so entries built in Go and entries read from a
	// response body are checked the same way.
	var entries []map[string]any
	encoded, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("userErrors can't be encoded: %w", err)
	}
	if err := json.Unmarshal(encoded, &entries); err != nil {
		return fmt.Errorf("userErrors is not a list of objects: %s", encoded)
	}

	var problems []string
	for i, entry := range entries {
		for _, p := range checkEntry(schema, entry) {
			problems = append(problems, fmt.Sprintf("userErrors[%d]: %s", i, p))
		}
	}
	return joined(problems)
}

func checkEntry(schema *ast.Schema, entry map[string]any) []string {
	name, _ := entry["__typename"].(string)
	if name == "" {
		return []string{"has no __typename"}
	}
	def := schema.Types[name]
	if def == nil {
		return []string{fmt.Sprintf("__typename %q is not declared", name)}
	}
	if def.Kind != ast.Object || !implements(def, userErrorInterface) {
		return []string{fmt.Sprintf("%q is not an object type implementing %s", name, userErrorInterface)}
	}

	var problems []string
	for _, key := range sortedKeys(entry) {
		if key == "__typename" {
			continue
		}
		field := def.Fields.ForName(key)
		if field == nil {
			problems = append(problems, fmt.Sprintf("%s has no field %q", name, key))
			continue
		}
		if p := checkValue(schema, field.Type, entry[key]); p != "" {
			problems = append(problems, fmt.Sprintf("%s.%s: %q %s", name, key, key, p))
		}
	}
	for _, field := range def.Fields {
		if !field.Type.NonNull {
			continue
		}
		if _, present := entry[field.Name]; !present {
			problems = append(problems, fmt.Sprintf("%s: non-null field %q is missing", name, field.Name))
		}
	}
	return problems
}

// checkValue checks a JSON-decoded value against a GraphQL type, returning a
// problem or "".
func checkValue(schema *ast.Schema, t *ast.Type, v any) string {
	if v == nil {
		if t.NonNull {
			return "is null but non-null"
		}
		return ""
	}
	if t.Elem != nil {
		list, ok := v.([]any)
		if !ok {
			return fmt.Sprintf("should be a list, got %T", v)
		}
		for i, el := range list {
			if p := checkValue(schema, t.Elem, el); p != "" {
				return fmt.Sprintf("element %d %s", i, p)
			}
		}
		return ""
	}

	switch t.NamedType {
	case "String", "ID":
		if _, ok := v.(string); !ok {
			return fmt.Sprintf("should be a string, got %T", v)
		}
	case "Int":
		n, ok := v.(float64)
		if !ok || n != math.Trunc(n) {
			return fmt.Sprintf("should be an integer, got %v", v)
		}
	case "Float":
		if _, ok := v.(float64); !ok {
			return fmt.Sprintf("should be a number, got %T", v)
		}
	case "Boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Sprintf("should be a boolean, got %T", v)
		}
	case "DateTime", "Time": // the names services give their time scalar
		s, ok := v.(string)
		if !ok {
			return fmt.Sprintf("should be an RFC 3339 string, got %T", v)
		}
		if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
			return fmt.Sprintf("should be RFC 3339, got %q", s)
		}
	default:
		if def := schema.Types[t.NamedType]; def != nil && def.Kind == ast.Enum {
			s, _ := v.(string)
			if def.EnumValues.ForName(s) == nil {
				return fmt.Sprintf("should be a %s value, got %v", t.NamedType, v)
			}
		}
	}
	return ""
}

// MatchUserErrorSchema passes a *gqlerror.Error whose userErrors entries all
// pass CheckUserErrors.
func MatchUserErrorSchema(schema *ast.Schema) types.GomegaMatcher {
	return &schemaMatcher{schema: schema}
}

type schemaMatcher struct {
	schema *ast.Schema
	err    error
}

func (m *schemaMatcher) Match(actual any) (bool, error) {
	resp, ok := actual.(*gqlerror.Error)
	if !ok {
		return false, fmt.Errorf("MatchUserErrorSchema expects a *gqlerror.Error, got %T", actual)
	}
	m.err = CheckUserErrors(m.schema, resp)
	return m.err == nil, nil
}

func (m *schemaMatcher) FailureMessage(any) string {
	return "Expected userErrors to match the schema:\n" + m.err.Error()
}

func (m *schemaMatcher) NegatedFailureMessage(any) string {
	return "Expected userErrors not to match the schema"
}

// CheckDetails checks a service's Details types against its schema. Each
// type it names must be declared and implement UserError, and its JSON keys
// must be fields of that type and not reserved. Every type implementing
// UserError, other than BasicUserError, must have a Details in the list.
func CheckDetails(schema *ast.Schema, details ...usererror.Details) error {
	var problems []string
	named := map[string]bool{}

	for _, d := range details {
		name := d.UserErrorType()
		named[name] = true
		def := schema.Types[name]
		if def == nil {
			problems = append(problems, fmt.Sprintf("%T names %q, which is not declared", d, name))
			continue
		}
		if def.Kind != ast.Object || !implements(def, userErrorInterface) {
			problems = append(problems, fmt.Sprintf("%T names %q, which does not implement %s", d, name, userErrorInterface))
			continue
		}
		for _, key := range jsonKeys(reflect.TypeOf(d)) {
			if errorpresenter.IsReservedKey(key) {
				problems = append(problems, fmt.Sprintf("%T has reserved key %q", d, key))
				continue
			}
			if def.Fields.ForName(key) == nil {
				problems = append(problems, fmt.Sprintf("%T key %q is not a field of %s", d, key, name))
			}
		}
	}

	for _, def := range schema.PossibleTypes[userErrorInterface] {
		if def.Name == errorpresenter.BasicUserErrorType || named[def.Name] {
			continue
		}
		problems = append(problems, fmt.Sprintf("%q implements %s but no Details names it", def.Name, userErrorInterface))
	}
	return joined(problems)
}

// jsonKeys are the keys encoding/json writes for a struct type, whatever its
// values.
func jsonKeys(t reflect.Type) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var keys []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" && tag == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			keys = append(keys, jsonKeys(f.Type)...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		keys = append(keys, name)
	}
	return keys
}

// CheckSharedSDL checks that the schema's UserError and BasicUserError match
// errorpresenter.SDL (kind, interfaces, directives such as @shareable, and
// field types), so a service's copy can't drift.
func CheckSharedSDL(schema *ast.Schema) error {
	doc, err := parser.ParseSchema(&ast.Source{Name: "user_errors.graphqls", Input: errorpresenter.SDL})
	if err != nil {
		return fmt.Errorf("parsing the shared SDL: %w", err)
	}

	var problems []string
	for _, want := range doc.Definitions {
		got := schema.Types[want.Name]
		if got == nil {
			problems = append(problems, fmt.Sprintf("%s is not declared", want.Name))
			continue
		}
		if got.Kind != want.Kind {
			problems = append(problems, fmt.Sprintf("%s is a %s, want %s", want.Name, got.Kind, want.Kind))
		}
		for _, iface := range want.Interfaces {
			if !implements(got, iface) {
				problems = append(problems, fmt.Sprintf("%s does not implement %s", want.Name, iface))
			}
		}
		for _, dir := range want.Directives {
			if got.Directives.ForName(dir.Name) == nil {
				problems = append(problems, fmt.Sprintf("%s is missing @%s", want.Name, dir.Name))
			}
		}
		if g, w := fieldSignatures(got), fieldSignatures(want); g != w {
			problems = append(problems, fmt.Sprintf("%s fields are {%s}, want {%s}", want.Name, g, w))
		}
	}
	return joined(problems)
}

func fieldSignatures(def *ast.Definition) string {
	var sigs []string
	for _, f := range def.Fields {
		if strings.HasPrefix(f.Name, "__") {
			continue
		}
		sigs = append(sigs, f.Name+": "+f.Type.String())
	}
	sort.Strings(sigs)
	return strings.Join(sigs, ", ")
}

// Recorder checks every user error response it observes. Install its
// Observer with errorpresenter.WithObserver, and fail a spec when Failures
// is not empty.
type Recorder struct {
	schema   *ast.Schema
	mu       sync.Mutex
	failures []error
}

// NewRecorder returns a Recorder checking against schema.
func NewRecorder(schema *ast.Schema) *Recorder {
	return &Recorder{schema: schema}
}

// Observer is the function to pass to errorpresenter.WithObserver.
func (r *Recorder) Observer() errorpresenter.ObserverFunc {
	return func(_ context.Context, err error, resp *gqlerror.Error) {
		if problem := CheckUserErrors(r.schema, resp); problem != nil {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.failures = append(r.failures, fmt.Errorf("for %v: %w", err, problem))
		}
	}
}

// Failures returns the mismatches seen since the last Reset.
func (r *Recorder) Failures() []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]error(nil), r.failures...)
}

// Reset forgets the failures seen so far.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = nil
}

func implements(def *ast.Definition, iface string) bool {
	for _, name := range def.Interfaces {
		if name == iface {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func joined(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(problems, "\n"))
}
