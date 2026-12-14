package errorpresenter

import _ "embed"

// SDL declares the UserError interface and BasicUserError. A service that
// installs the presenter copies user_errors.graphqls into its schema, and
// declares a type implementing UserError for each usererror.Details it sends.
// The file uses Federation's @shareable, which the service must import.
//
//go:embed user_errors.graphqls
var SDL string
