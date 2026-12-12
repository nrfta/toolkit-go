# Underline's Go Toolkit

A collection of packages used across our Go projects. It provides common helpers and patterns so that code can be shared instead of duplicated.

## Requirements

- Go **1.24** or newer

## Installation

```bash
go get github.com/nrfta/toolkit-go
```

Add the module to your `go.mod` and import the packages you need.

**Dependencies:**
- [`github.com/sosodev/duration`](https://github.com/sosodev/duration) - ISO 8601 duration parsing (used by Date/NullableDate comparators)
- [`github.com/99designs/gqlgen`](https://github.com/99designs/gqlgen) and [`github.com/vektah/gqlparser/v2`](https://github.com/vektah/gqlparser) - the error presenter and its test checks (`graphql/errorpresenter`); `usererror` doesn't use them
- [`github.com/nrfta/go-log`](https://github.com/nrfta/go-log) - logging internal errors (`graphql/errorpresenter`)

## Packages

### `comparators`

Helpers for building GraphQL filter input types. The package includes structs such as `ID`, `Boolean`, `String`, `Date`, `NullableDate`, `Enum[T]` and more. Each type exposes chaining helpers (e.g. `EQ`, `NEQ`, `IN`, `NIN`) and an `IsSet` method to determine if any fields have been populated.

**Available Comparators:**
- **Basic Types**: `ID`, `Boolean`, `String`, `SimpleString`
- **Date/Time**: `Date`, `NullableDate` (with ISO 8601 duration support)
- **Nullable Types**: `NullableID`, `NullableString`, `NullableDate`
- **Generic**: `Enum[T]` for type-safe enum comparisons

To use them with [gqlgen](https://github.com/99designs/gqlgen), copy the definitions from [`comparators/schema.graphqls`](comparators/schema.graphqls) into your schema:

```graphql
# comparators.graphqls
input IDComparator @goModel(model: "github.com/nrfta/toolkit-go/comparators.ID") {
  eq: ID
  neq: ID
  in: [ID!]
  nin: [ID!]
}

input DateComparator @goModel(model: "github.com/nrfta/toolkit-go/comparators.Date") {
  eq: String
  neq: String
  in: [String!]
  nin: [String!]
  lt: String
  lte: String
  gt: String
  gte: String
}
```

Now you can bind `IDComparator`, `DateComparator`, or any other comparator directly in your resolver arguments.

#### Date Comparators with Duration Support

The `Date` and `NullableDate` comparators support both absolute dates and relative durations:

**Absolute Dates:**
```go
// RFC3339 format for timestamp columns
filter := new(comparators.Date).
    GTE("2024-01-01T00:00:00Z").
    LT("2025-01-01T00:00:00Z")

// Date-only format for date columns
filter := new(comparators.Date).EQ("2025-01-01")
```

**Relative Durations (ISO 8601):**
```go
// Find records from the last month
filter := new(comparators.Date).GTE("-P1M")

// Find records due in the next 2 weeks
filter := new(comparators.Date).LT("P2W")

// Combine absolute and relative dates
filter := new(comparators.Date).
    GTE("-P6M").                      // 6 months ago
    LT("2026-12-31T23:59:59Z")       // Absolute end date
```

**Time Helpers:**
```go
// Use time.Time directly with helper methods
now := time.Now()
startOfYear := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

filter := new(comparators.Date).
    GTETime(startOfYear).
    LTTime(now)
```

**Nullable Dates with NULL Constraint:**
```go
// Match dates >= 2024-01-01 OR NULL values
filter := new(comparators.NullableDate).
    GTE("2024-01-01T00:00:00Z").
    NULL(true)

// Match only NULL values
filter := new(comparators.NullableDate).NULL(true)

// Match only non-NULL values
filter := new(comparators.NullableDate).NULL(false)
```

**Supported Duration Units:**
- Years: `P1Y` (1 year from now), `-P1Y` (1 year ago)
- Months: `P6M`, `-P3M`
- Weeks: `P2W`, `-P1W`
- Days: `P30D`, `-P7D`
- Hours: `PT12H`, `-PT6H`
- Complex: `P1Y2M3DT4H5M6S`

### `duration`

ISO 8601 duration parsing utilities for converting relative time expressions to absolute timestamps. Used internally by `Date` and `NullableDate` comparators to support relative date filtering.

**Features:**
- Parse ISO 8601 durations: `P1Y`, `P6M`, `P2W`, `P30D`, `PT12H`
- Support negative durations: `-P1M`, `-P2W`
- Convert durations to absolute dates relative to a reference time
- Passthrough for absolute dates (RFC3339, date-only formats)

**Functions:**
- `ParseToAbsoluteTime(value, now)` - Parse duration to absolute time
- `ParseOrPassthrough(value, now)` - Parse duration or pass through absolute dates
- `IsDuration(value)` - Check if string is ISO 8601 duration format

**Example:**
```go
import "github.com/nrfta/toolkit-go/duration"

now := time.Now()

// Parse relative duration
result, isDuration, err := duration.ParseToAbsoluteTime("-P1M", now)
// result = now minus 1 month

// Passthrough absolute dates
result, err := duration.ParseOrPassthrough("2025-01-01T00:00:00Z", now)
// result = "2025-01-01T00:00:00Z" (unchanged)

// Check if value is a duration
if duration.IsDuration("P2W") {
    // It's a duration
}
```

**Supported Duration Components:**
- `Y` - Years
- `M` - Months (in date part)
- `W` - Weeks
- `D` - Days
- `T` - Time separator (required before time components)
- `H` - Hours (after T)
- `M` - Minutes (after T)
- `S` - Seconds (after T)

**Examples:**
- `P1Y` → 1 year from now
- `P6M` → 6 months from now
- `P2W` → 2 weeks (14 days) from now
- `PT12H` → 12 hours from now
- `-P1M` → 1 month ago
- `P1Y2M3DT4H5M6S` → Complex duration with all components

### `dataloader`

Utilities for constructing functions for the [`graph-gophers/dataloader`](https://github.com/graph-gophers/dataloader) library (import path `github.com/graph-gophers/dataloader/v7`). The generic helpers return functions compatible with the library's `Loader` type. Example:

```go
import dl "github.com/graph-gophers/dataloader/v7"

loader := dl.NewBatchedLoader(
    dataloader.BatchedLoaderFn(fetchUsers, userKeys, errNotFound),
)
```

To use these helpers with your own store implementation you can wrap the
fetching logic in small methods that construct `dataloader.Loader` instances:

```go
type Loaders struct {
    UserByID *dataloader.Loader[string, *user.User]
}

type loaderMethods struct{ store store.Store }

func (l loaderMethods) NewUserByID() *dataloader.Loader[string, *user.User] {
    return dataloader.NewBatchedLoader(
        dataloader.BatchedLoaderFn(
            func(ctx context.Context, ids []string) ([]*user.User, error) {
                return l.store.Users().GetAll(ctx, user.Filter{
                    ID: &comparators.ID{In: ids},
                })
            },
            func(u *user.User) []string { return []string{u.ID} },
            user.ErrNotFound,
        ),
    )
}

func NewLoaders(store store.Store) *Loaders {
    m := loaderMethods{store: store}
    return &Loaders{
        UserByID: m.NewUserByID(),
    }
}
```

This approach keeps the database fetching logic in your store package while
exposing dataloaders for efficient batched access.

### `dataloaders`

HTTP middleware for storing a loader collection in the request context. Provide
a constructor function that builds your dataloaders and pass it to
`dataloaders.Middleware`:

```go
func newLoaders(r *http.Request) *Loaders {
    return NewLoaders(store)
}

router := mux.NewRouter()
router.Use(dataloaders.Middleware(newLoaders))
```

Handlers can later retrieve the loaders with `dataloaders.For`:

```go
func usersHandler(w http.ResponseWriter, r *http.Request) {
    l := dataloaders.For[*Loaders](r.Context())
    user, err := l.UserByID.Load(r.Context(), id)()
    // ...
}
```

### `http/token_exchange`

A client for managing OAuth2 token exchange with automatic token refresh and caching. Handles machine-to-machine authentication using public/secret token pairs with automatic access token refresh via refresh tokens.

**Features:**
- Automatic token expiration tracking and refresh
- Thread-safe token caching with mutex protection
- Support for both API token and refresh token grant types
- Configurable auth endpoint URL
- Compatible with APM-wrapped HTTP clients for automatic trace propagation

**Example Usage:**

```go
import (
    "net/http"
    "github.com/nrfta/toolkit-go/http/token_exchange"
)

// Create a token exchange client
tokenGetter := token_exchange.NewClient(
    http.DefaultClient,
    "https://app.underline.com",  // Base API URL
    "your-public-token",           // Public token
    "your-secret-token",           // Secret token
)

// Get an access token (automatically handles refresh)
accessToken, err := tokenGetter.GetAccessToken()
if err != nil {
    // handle error
}

// Use with context
accessToken, err := tokenGetter.GetAccessTokenCtx(ctx)
```

**Integration with HTTP Clients:**

```go
import (
    "github.com/nrfta/toolkit-go/http/token_exchange"
    "go.elastic.co/apm/module/apmhttp/v2"
)

// Create token exchange client with APM-wrapped HTTP client
tokenGetter := token_exchange.NewClient(
    apmhttp.WrapClient(http.DefaultClient),
    config.Config.PlatformAPI.URL,
    config.Config.PlatformAPI.PublicToken,
    config.Config.PlatformAPI.SecretToken,
)

// Use with authorization interceptors or middleware
client := NewAPIClient(
    WithHTTPClient(apmhttp.WrapClient(http.DefaultClient)),
    WithAuthorizationHeader(tokenGetter),
)
```

The client automatically:
- Uses cached access tokens if they're valid for at least 30 more seconds
- Refreshes access tokens using refresh tokens when access tokens expire
- Falls back to API token grant when refresh tokens expire
- Works with APM-wrapped HTTP clients for distributed tracing

### `must`

Small validation helpers that return `github.com/neighborly/go-errors` errors. Examples include `BeUUID`, `BeXID`, `BeNonZero`, and range checks such as `BeBetween`.

```go
if err := must.BeUUID(id); err != nil {
    // handle invalid ID
}
```

### `repository`

Core repository pattern abstractions for building type-safe data access layers. Provides composable interfaces following the Interface Segregation Principle (ISP).

**Repository Interfaces:**
- `GetRepository[T]` - Read-only access by ID
- `FilterableGetRepository[T, F]` - Read with filtering and pagination
- `CreateRepository[T]` - Create operations
- `UpdateRepository[T]` - Update operations
- `DeleteRepository[T]` - Delete operations with soft/hard delete support
- `Repository[T]` - Full CRUD interface (composes all above)

**Delete Options:**
- `DeleteOption` - Functional options for delete operations
- `WithHardDelete(bool)` - Configure hard vs soft delete
- `ApplyDeleteOpts(...DeleteOption)` - Apply delete configuration

**Usage:**

```go
import "github.com/nrfta/toolkit-go/repository"

// Define domain repository interface
type UserRepository interface {
    repository.Repository[*User]
    repository.FilterableGetRepository[*User, UserFilter]
}

// Use in application code
user, err := repo.Get(ctx, "user-123")
users, err := repo.GetAll(ctx, UserFilter{Active: true})
err := repo.Delete(ctx, user, repository.WithHardDelete(true))
```

These interfaces are technology-agnostic and can be implemented using any data access technology. See `sqlboiler` package for a concrete SQLBoiler-based implementation.

### `sqlboiler`

SQLBoiler-specific implementations and utilities for building type-safe data access layers. Provides a generic repository implementation and query modifier helpers.

#### Generic Repository

`GenericRepository[D, F, M, S]` - A complete SQLBoiler-based implementation of the repository pattern with built-in filtering, pagination, and authorization support.

**Features:**
- Type-safe CRUD operations with domain ↔ model conversion
- Automatic filter-to-query conversion using comparators
- Cursor-based pagination with quota-fill algorithm
- Optional authorization filtering for multi-tenant applications
- Soft/hard delete support

**Example:**

```go
import (
    "github.com/nrfta/toolkit-go/repository"
    "github.com/nrfta/toolkit-go/sqlboiler"
)

// Define pagination schema
var userSchema = cursor.NewSchema[*models.User]().
    Field("created_at", "c", func(u *models.User) any { return u.CreatedAt }).
    FixedField("id", cursor.DESC, "i", func(u *models.User) any { return u.ID })

// Create repository
type UserRepository struct {
    *sqlboiler.GenericRepository[
        *user.User,           // Domain type
        user.Filterable,      // Filter interface
        *models.User,         // SQLBoiler model
        models.UserSlice,     // Model slice type
    ]
}

func NewUserRepository(exec boil.ContextExecutor) *UserRepository {
    return &UserRepository{
        GenericRepository: sqlboiler.NewGenericRepository[user.Filterable](
            exec,
            fromDomain,        // func(*user.User) (*models.User, error)
            toDomain,          // func(*models.User) (*user.User, error)
            convertFilter,     // func(any) (sqlboiler.QueryModder, error)
            models.Users,      // Query function
            userSchema,        // Pagination schema
            func(u *models.User) string { return u.ID }, // ID extractor
            func(ctx context.Context, u *models.User, hard bool) (int64, error) {
                return u.Delete(ctx, exec)
            },
            user.ErrNotFound,
        ),
    }
}

// Use the repository
users, err := repo.GetAll(ctx, user.Filter{Active: true})
connection, err := repo.GetAllPaginated(ctx, pageArgs, filters...)
```

#### Comparator Converters

Convert `comparators` to SQLBoiler query modifiers for building WHERE clauses:

**Basic Comparators:**
- `ModsForIDComparator()` - Convert ID comparators to WHERE clauses
- `ModsForStringComparator()` - Convert string comparators with ILIKE support
- `ModsForSimpleStringComparator()` - Basic string equality/in filters
- `ModsForBooleanComparator()` - Convert boolean comparators (Eq, Neq)
- `ModsForEnumComparator[T]()` - Generic enum comparator converter

**Date Comparators:**
- `ModsForDateComparator()` - Convert date comparators with ISO 8601 duration support
- `ModsForNullableDateComparator()` - Convert nullable date comparators with duration and NULL constraint support

**Nullable Comparators:**
- `ModsForNullableIDComparator()` - Convert nullable ID comparators with NULL constraint support
- `ModsForNullableStringComparator()` - Convert nullable string comparators with NULL constraint and ILIKE support

**Generic Helpers:**
- `Mods[T]()` - Convert filter slices to QueryMods using a converter function
- `QueryModder` - Interface for types that produce QueryMods
- `WhereInSet[T]()` - Convert typed slices to `[]any` for SQLBoiler IN clauses

**Examples:**

```go
import (
    "github.com/nrfta/toolkit-go/comparators"
    "github.com/nrfta/toolkit-go/sqlboiler"
)

// Apply ID filter
idFilter := comparators.ID{}.IN("id1", "id2")
mods := sqlboiler.ModsForIDComparator("users", "id", idFilter)

// Query with mods
users, err := models.Users(mods...).All(ctx, db)

// Date filter with absolute dates
dateFilter := new(comparators.Date).
    GTE("2024-01-01T00:00:00Z").
    LT("2025-01-01T00:00:00Z")
mods = sqlboiler.ModsForDateComparator("events", "created_at", dateFilter)
events, err := models.Events(mods...).All(ctx, db)

// Date filter with relative durations
dateFilter = new(comparators.Date).GTE("-P1M") // Last month
mods = sqlboiler.ModsForDateComparator("events", "created_at", dateFilter)
// Generates: WHERE events.created_at >= '2025-01-12T...' (calculated at query time)

// Nullable date filter with NULL constraint
nullableDateFilter := new(comparators.NullableDate).
    GTE("2024-01-01T00:00:00Z").
    NULL(true)
mods = sqlboiler.ModsForNullableDateComparator("tasks", "completed_at", nullableDateFilter)
// Generates: WHERE (tasks.completed_at >= '2024-01-01T00:00:00Z' OR tasks.completed_at IS NULL)

// Nullable date filter - only NULL values
nullableDateFilter = new(comparators.NullableDate).NULL(true)
mods = sqlboiler.ModsForNullableDateComparator("tasks", "completed_at", nullableDateFilter)
// Generates: WHERE tasks.completed_at IS NULL
```

Use the `Mods()` function with a custom converter to handle complex filter types:

```go
type UserFilter struct {
    ID   *comparators.ID
    Name *comparators.String
}

// Implement QueryModder for your filter
type userFilterModder struct {
    filter UserFilter
}

func (m userFilterModder) Mods() ([]qm.QueryMod, error) {
    var mods []qm.QueryMod
    mods = append(mods, sqlboiler.ModsForIDComparator("users", "id", m.filter.ID)...)
    mods = append(mods, sqlboiler.ModsForStringComparator("users", "name", m.filter.Name)...)
    return mods, nil
}

func convertUserFilter(f any) (sqlboiler.QueryModder, error) {
    filter := f.(UserFilter)
    return userFilterModder{filter: filter}, nil
}

// Convert multiple filters
mods, err := sqlboiler.Mods(filters, convertUserFilter)
```

### `usererror`

Describes failures a user can fix, with no GraphQL dependency. Domain code returns these errors; a presenter decides how they reach the client.

```go
// One failure on an input field.
return &usererror.Error{
    Code:    "SKU_TAKEN",        // SCREAMING_SNAKE; empty means INVALID_VALUE
    Message: "SKU is taken.",    // shown to the user; no ids
    Path:    usererror.Field("sku"),
    Cause:   err,                // logs and errors.As only; never shown
}

// Several at once.
var errs usererror.List
errs.Append(&usererror.Error{Message: "Name is required.", Path: usererror.Field("name")})
return errs.ErrOrNil()
```

- **Extra data:** attach a `Details` value. Its JSON fields are sent beside `field`, `code` and `message`, and `UserErrorType()` names the GraphQL type that declares them.

  ```go
  type SubmissionDetails struct {
      LineGroupID string `json:"lineGroupId,omitempty"`
  }

  func (SubmissionDetails) UserErrorType() string { return "SubmitOrderUserError" }
  ```

- **`Provider`:** a domain error that keeps its own `Error()` for logs and reports itself as user errors through `UserErrors()`.
- **`Locator`:** a wrapper that says where its wrapped error happened (`UserErrorPath()`), e.g. `usererror.Field("actions").Index(2)`.
- **`Coder`:** overrides the top-level code.
- **`IsUserFacing`:** true for a `usererror` type (or a `Locator` around a user-facing error), and for go-errors codes `NotFound`, `InvalidArgument`, `UnprocessableContent` or a service's own code. `InternalError`, `Unauthenticated`, `PermissionDenied` and `Unknown` are never user-facing.
- **`Find`:** the outermost `usererror` type in a chain. A go-errors wrap doesn't hide one; an `Error`'s `Cause` is never searched.

### `graphql/errorpresenter`

The gqlgen error presenter. It replaces go-gqlgen-helpers' `errorhandling` and sends everything that isn't a user error exactly as that did. A user error becomes a top-level error whose `extensions` hold `code`, `userError: true` and `userErrors`.

```go
srv.SetErrorPresenter(errorpresenter.New(apm.ErrorReporter,
    errorpresenter.WithObserver(logUserError), // optional
))
srv.SetRecoverFunc(errorpresenter.Recover())
```

```json
{
  "message": "SKU is taken.",
  "path": ["createVariant"],
  "extensions": {
    "code": "INVALID_ARGUMENT",
    "userError": true,
    "userErrors": [
      { "__typename": "BasicUserError", "field": ["input", "sku"], "code": "SKU_TAKEN", "message": "SKU is taken." }
    ]
  }
}
```

- **Which errors:** a `usererror` type (a `Locator` included) in any field, and a user-facing go-errors error, or `sql.ErrNoRows`, on a root `Mutation` field. Everything else, including nested payload fields and queries that fail with a go-errors error, keeps the old response.
- **`field`:** `["input", ...path]` when the field's schema declares an `input` argument, else just the path; `null` when both are empty.
- **Top-level code:** the deciding error's `Coder` (a `Locator`'s own included), else the wrapped error's code for a `Locator`, else `INVALID_ARGUMENT` for `usererror` types, else the go-errors code's name.
- **Top-level message:** the error's own `DisplayMessage()`; a `List` joins messages with `"; "`.
- **Observers:** user errors are neither logged nor reported to APM; count or log them with `WithObserver`.
- **Details** that can't be encoded as a JSON object are left out of the entry and logged as a warning; a nil `Details` pointer counts as no details.

**Schema.** Copy [`graphql/errorpresenter/user_errors.graphqls`](graphql/errorpresenter/user_errors.graphqls) into your schema, as with the comparators. It declares the `UserError` interface and a `@shareable` `BasicUserError`, so import Federation's `@shareable`. Declare a type implementing `UserError` for each `Details` you send.

**Tests.** `graphql/errorpresenter/usererrortest` checks your service against its own schema:

```go
schema := generated.NewExecutableSchema(cfg).Schema()

Expect(usererrortest.CheckSharedSDL(schema)).To(Succeed())
Expect(usererrortest.CheckDetails(schema, SubmissionDetails{})).To(Succeed())
Expect(resp).To(usererrortest.MatchUserErrorSchema(schema))

// Check every user error an integration suite sends.
rec := usererrortest.NewRecorder(schema)
errorpresenter.New(reporter, errorpresenter.WithObserver(rec.Observer()))
AfterEach(func() { Expect(rec.Failures()).To(BeEmpty()); rec.Reset() })
```

**Rules for new code.**

1. A failure the user can fix that names an input: a `*usererror.Error`, or several in a `usererror.List`.
2. One that names no input: a go-errors error with a user-facing code, such as `errors.UnprocessableContent.New(...)` or a domain code.
3. It carries more data: add a `Details` struct and declare its type in the schema.
4. A domain error that keeps its own log form: implement `Provider`, plus `Coder` if clients branch on a different top-level code.
5. A wrapper that says where something failed: implement `Locator`.
6. Never build a `gqlerror` in a resolver; return the error.
7. Send a mutation that can fail with a user error alone in its operation: a failed mutation nulls the whole response.

## Contributing

- Format the code before committing:
  ```bash
  go fmt ./...
  ```
- Ensure `go.mod` is tidy:
  ```bash
  go mod tidy
  ```
- Run the test suite:
  ```bash
  go test ./...
  ```

## Testing

Run all unit tests with:

```bash
go test ./...
```

