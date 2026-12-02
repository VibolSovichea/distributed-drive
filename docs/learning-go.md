# Learning Go Through Distributed Drive

A guided path from "I have never written Go" to "I understand every line of this
service". Read it top to bottom the first time, then use the tables at the
bottom of each part as a lookup.

The project is used as the teacher on purpose: every Go concept in this document
is one you will meet in `distributed-drive` on your first `make run`.

---

## Table of contents

- [Part 0 — How to use this document](#part-0--how-to-use-this-document)
- [Part 1 — Go's eight ideas](#part-1--gos-eight-ideas)
  - [1.1 Packages and imports](#11-packages-and-imports)
  - [1.2 Variables, zero values, and immutability by convention](#12-variables-zero-values-and-immutability-by-convention)
  - [1.3 Types, structs, and methods](#13-types-structs-and-methods)
  - [1.4 Interfaces: the most important idea in this document](#14-interfaces-the-most-important-idea-in-this-document)
  - [1.5 Errors](#15-errors)
  - [1.6 Slices, maps, and `append`](#16-slices-maps-and-append)
  - [1.7 Generics](#17-generics)
  - [1.8 Concurrency](#18-concurrency)
- [Part 2 — Go style as practised in this repo](#part-2--go-style-as-practised-in-this-repo)
- [Part 3 — The project map](#part-3--the-project-map)
- [Part 4 — A guided tour of the code](#part-4--a-guided-tour-of-the-code)
- [Part 5 — The storage engine explained](#part-5--the-storage-engine-explained)
- [Part 6 — Testing in Go](#part-6--testing-in-go)
- [Part 7 — Debugging and tooling](#part-7--debugging-and-tooling)
- [Part 8 — Exercises](#part-8--exercises)
- [Part 9 — Where to go next](#part-9--where-to-go-next)

---

## Part 0 — How to use this document

### Install Go

The project needs **Go 1.26 or newer** (`go.mod` says `go 1.26.2`).

```bash
# macOS
brew install go

# check
go version
```

If `go version` prints 1.26 or higher, you are done. Everything below assumes the
official `go` toolchain is on your `PATH`.

### Run the project

```bash
git clone <your fork> distributed-drive
cd distributed-drive

go run ./cmd/server
```

That is the whole setup. No database to install, no Docker, no `.env` file
required. It listens on `:8080`.

In a second terminal:

```bash
curl -s localhost:8080/health
# {"status":"ok","version":"dev","time":"..."}
```

### Run the tests

```bash
go test ./...              # everything
go test -race ./...        # with the race detector (slower, finds data races)
go test ./internal/pool/   # one package
go test -run TestCreate ./internal/pool/   # one test
go test -v ./internal/pool/                # see each test name as it runs
```

### The loop this document wants you in

1. Read one section of Part 1.
2. Find the matching code in the repo (every section names its file).
3. Run the test that covers it.
4. Break it deliberately and watch the test fail.

Step 4 is the one that teaches. Reading Go works about as well as reading
French; editing Go works well.

### The vocabulary you need to navigate

| Term | Means | Seen in this repo |
| --- | --- | --- |
| package | A directory of `.go` files compiled together | `internal/pool` |
| import | Using another package's exported names | `import "github.com/VibolSovichea/distributed-drive/internal/id"` |
| exported | Name starts with a capital letter; visible outside the package | `Pool.Validate`, `Manager.Create` |
| unexported | Lowercase; package-private | `pool.Manager.now`, `errMalformedJSON` |
| `go.mod` | Module manifest: module path, Go version, dependencies | `go.mod` |
| `go.sum` | Cryptographic hashes of every dependency | `go.sum` |
| `go get` / `go mod tidy` | Add / reconcile dependencies | `make tidy` |
| `internal/` | Special directory: importable only from within this module | every package here |
| `cmd/` | Directory of `package main` executables | `cmd/server` |
| `go vet` | Built-in static analysis | `make vet` |
| `gofmt` | The canonical formatter | `make fmt` |

### Reading Go for the first time

You will notice three things that look wrong and are not:

- **There are no braces around `if`/`for` bodies.** Go uses the mandatory braces
  you *do* write and drops the redundant ones. Single-statement bodies are written
  without indentation.
- **Line breaks are semicolons.** The compiler inserts a semicolon at the end of
  any line ending in an identifier, literal, or one of `) ] } ++ -- return break
  continue fallthrough`. So you must not wrap an expression by breaking the line
  after an `=`. This surprises everyone exactly once.
- **`_` is the blank identifier.** You cannot have an unused local variable, so
  throwaways are named `_`.

### The one-sentence version of this codebase

> An HTTP request comes in, a service layer applies the rules, a chunker splits
> the bytes, an erasure coder turns chunks into shards, a placement planner picks
> which node gets which shard, a provider uploads it, and SQLite records what
> happened — and the error from any of those steps travels back up as a wrapped
> `error` that one `switch` turns into an HTTP status code.

---

## Part 1 — Go's eight ideas

Go is small on purpose. It has no classes, no inheritance, no null, no
exceptions, and no generics-before-1.18. Almost everything in this repo is a
consequence of those absences.

### 1.1 Packages and imports

A **package** is a directory. Every `.go` file in a directory with the same
`package` clause belongs to it. `cmd/server/main.go` starts with `package main`
and is the program entry point; `internal/pool/manager.go` starts with
`package pool`.

**Modules** group packages. `go.mod` declares this one:

```
module github.com/VibolSovichea/distributed-drive
```

That string is this repository's identity. It is why imports look like
`github.com/VibolSovichea/distributed-drive/internal/pool` — the module path plus
the directory path. The `github.com/...` part is not a real network fetch; it is
just the globally unique name for this module.

#### The `internal/` rule

A directory named `internal` is importable **only** from code rooted at the
parent of `internal`. That is why every import in this repo begins with the full
module path even for code in the same module: `internal/metadata` is a package
*inside* this module, and to reach it you spell out its full path. Your own
future project outside this repo cannot import it. It is Go's way of saying
"private" without a keyword.

#### Import style in this repo

```go
import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/VibolSovichea/distributed-drive/internal/fileapi"
	"github.com/VibolSovichea/distributed-drive/internal/logging"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
)
```

Three groups, separated by blank lines, and `gofmt` preserves them:

1. **Standard library** — no domain prefix. `context`, `errors`, `net/http`.
2. **Third-party** — has a domain prefix. `github.com/go-chi/chi/v5`.
3. **This module** — full module path.

A quick way to tell them apart: if the path's first element contains a dot, it is
someone else's code; if it is `github.com/VibolSovichea/distributed-drive`, it is
yours. This grouping is not enforced by the compiler — it is a convention this
repo follows for free, because `gofmt` sorts within groups but never reorders
groups.

#### Named imports

When two packages have the same name, or the name is uninformative, you alias:

```go
import metastoresqlite "github.com/VibolSovichea/distributed-drive/internal/metadata/sqlite"
```

That is `internal/app/app.go:23`. The package's own name is `sqlite`; the alias
says "this is the *metadata store* built on sqlite", which is the role, not the
technology.

You can also drop the name entirely for one symbol:

```go
import "math/rand"     // use rand.Intn
```

The repo prefers explicit function calls over the package name when it aids
clarity, which is why it aliases rather than relying on a bare import.

#### Exercise 1.1

Delete the `internal/logging` import from `internal/api/api.go` and replace
`logging.Duration` with `slog.Duration` (`log/slog` is already imported). Run
`go build ./...` and `go test ./...`. Both should pass — that is the point: the
alias was a readability choice, not a requirement. Now change it back.

### 1.2 Variables, zero values, and immutability by convention

Go declares with `:=` (short variable declaration) or `var`. Inside a function,
`x := 1` creates and infers the type.

```go
name := "primary"           // string
chunks := 4                 // int
size := int64(1 << 20)      // int64
```

**The zero value** is what a variable holds before you assign it, and it is never
`null` or undefined — it is `0`, `""`, `false`, or `nil`. This is why a
`metadata.Pool{}` is a safe empty pool: every field reads as zero without
initialisation. You will see it constantly:

```go
return metadata.Pool{}, fmt.Errorf("pool: get %s: %w", poolID, err)
```

Every package in this repo relies on the zero value being valid, and never
writes a constructor that just fills in zero values.

**Go has no `null`, and it has no exceptions.** Both facts cause the same
behaviour: a function that can fail returns an `error` as a second value. This is
not a stylistic choice, it is the entire error strategy.

**Go prefers immutable values.** This is enforced only by convention, by
`go vet` and by the linter, and it is followed religiously here:

```go
updated := record
updated.Status = status
return updated, nil
```

That is `internal/node/service.go:257`. It copies the struct, modifies the copy,
and returns it, rather than mutating the caller's value. The same pattern appears
in `pool.Manager.Create`, which builds a local `pool` then returns it.

The reason is subtle and worth internalising: in Go, a struct copy copies the
*fields*. If a struct contains a slice, a map, or a pointer, the copy shares the
underlying data. So "copy the struct" is safe for cheap immutable value types
like `metadata.Pool` (all strings, ints, times) and unsafe for types like
`node.Registry` (which holds a `sync.Mutex` and a map). Copy the value types,
share the reference types deliberately.

The related convention: **a slice is a field, not a return value.** Go code
almost never returns `[]byte` and asks the caller to re-slice it. It returns a
`io.Reader` and lets the caller pull. `io.ReadCloser` appears in
`fileapi.Service.Download` for exactly this reason. It is why
`chunker.Splitter.Next` can return a `Chunk` whose `Data` aliases a reused
buffer — the caller is expected to consume it before the next call, and the type
documents that it must.

**Multiple returns.** Go returns several values, not a struct. This is
idiomatic, not lazy:

```go
node, err := registry.Check(ctx, nodeID)                  // one value + error
identity, quota, err := r.probe(ctx, client)              // two values + error
data, chunks, err := chunker.Split(r, size)               // two values + error
result := svc.Capacity(ctx, poolID)                        // a value + error
```

The error is **always last**, and it is returned as a plain value, not a pointer.

**Named result parameters** appear where the names aid clarity:

```go
func Split(r io.Reader, size int64) (total int64, chunks int64, err error) {
```

That is `internal/chunker/chunker.go:75`. Read it as: the returned values are
declared up front, so the function body assigns to them directly and the
signature documents what comes out. In this repo, named results are used sparingly
— for simple accessors and for the few places a naked `return` is genuinely
clearer. Elsewhere, unnamed results are preferred because a naked `return` with
six unnamed results tells you nothing.

#### `for` is the only loop

```go
for i := 0; i < 10; i++ { }   // three-clause
for { }                        // forever (with break/return)
for i, n := range nodes { }    // over a slice
for k, v := range m { }        // over a map
for range 8 { }                // exactly 8 times
```

There is no `while`. Use `for { }` or a three-clause `for` with a condition.

`for range pool.DataChunks - filled` at `internal/store/store.go:221` is the
idiomatic "fill the remaining array slots with zero" loop — it runs
`DataChunks - filled` times and discards the index. You will use that form
constantly in Go, because there is no `for i := 0; i < n; i++ {` shorthand.

#### Declaration blocks and grouped constants

Look at `internal/metadata/model.go:8`:

```go
const (
	MaxShards = 256
	MinChunkSize = 1 << 20
	MaxChunkSize = 512 << 20
	MaxNameLength = 128
)
```

Grouped `const` or `var` blocks let you share a doc comment and a type. Note the
arithmetic constants: `1 << 20` is `1048576` (1 MiB), `512 << 20` is
`536870912` (512 MiB). Powers of two are the natural unit for byte sizes, and
shifting is how Go code writes them. You will also see `1 << 20` used as
`maxRequestBody` in `internal/api/api.go:22` — the same expression, a different
context.

#### Type conversions are explicit

Go will not implicitly convert between types, even between two integers. You
must write the conversion:

```go
width := int(pool.ChunkSize)      // int64 -> int
per := int64(f.DataChunks) * f.ChunkSize
```

`int` is 64-bit on every platform this service supports, so the conversions
between `int` and `int64` are safe in practice. The explicitness is the point:
a byte count that came from a database should not silently become an index.

#### Exercise 1.2

`metadata.File.Stripes()` at `model.go:281` is:

```go
return int((f.Size + per - 1) / per)
```

That is integer ceiling division. Work out, by hand, what it returns for
`Size=0, per=1048576`, `Size=1, per=1048576`, `Size=1048576, per=1048576`, and
`Size=1048577, per=1048576`. Then check the guard above it explains why. Compare
with `DataShardCount()` at `model.go:289` and notice the two use different
denominators — that is deliberate, and Part 5 explains why.

### 1.3 Types, structs, and methods

Go has structs, not classes. A struct groups fields; a function with a *receiver*
is a method. There is no inheritance, no `super`, no `this`.

```go
type Pool struct {
	ID           string
	Name         string
	DataChunks   int
	ParityChunks int
	ChunkSize    int64
	Encrypted    bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
```

That is `internal/metadata/model.go:18`. Those fields are **exported**, so
anything can read `pool.ID` and `pool.ChunkSize` from another package. A field
named `id` would be invisible outside `metadata`.

The JSON tags matter too. `internal/pool/manager.go:166`:

```go
type Capacity struct {
	PoolID string `json:"poolId"`
	Nodes  int    `json:"nodes"`
	...
}
```

The tag tells `encoding/json` what key to use on the wire. `PoolID` is a Go
name; `poolId` is what the client sends and receives. The tag is the contract.

#### Methods

```go
func (p Pool) ShardsPerStripe() int {
	return p.DataChunks + p.ParityChunks
}
```

`(p Pool)` is the **receiver**. It is written before the method name. Because the
receiver is a *value*, the method gets a copy and cannot modify the original.
`metadata.Pool` is a small struct of scalars and strings, so the copy is cheap
and the immutability is a feature: `ShardsPerStripe` cannot accidentally corrupt
a pool.

**Value receiver or pointer receiver?** The rule in this repo:

- **Value receiver** for small, immutable value types: `Pool`, `Node`, `File`,
  `Chunk`, `Provider`, `NodeStatus`, `Capacity`. All of `metadata`'s methods.
- **Pointer receiver** for anything holding state that must persist: `Manager`,
  `Registry`, `Splitter`, `Joiner`, `Server`.

Look at the difference:

```go
func (s *Splitter) Next(r io.Reader) (Chunk, error) {   // pointer: advances index
	s.index++
	...
}

func (c Config) String() string { ... }                  // value: pure function of the value
```

A pointer receiver can mutate; a value receiver cannot. If you have seen
`func (p *Pool) Validate()` and it seemed to be modifying the pool — it is not.
`Validate` at `model.go:34` is a value receiver and returns only an `error`.

#### Constructors

Go uses `New` rather than a keyword:

```go
func NewManager(store Store, now func() time.Time) *Manager
func New(cfg Config) (*Server, error)
func New(opts Options) (*Store, error)
```

Two Go conventions hide in these signatures:

**A constructor that can fail returns `(*T, error)`.** `api.New` returns an error
because a server with no pool service is not constructible. `pool.NewManager`
returns no error because there is no invalid `Manager` — a `nil` store would be a
caller bug, not a runtime condition.

**A "functional options" parameter is a struct of optional settings.** `Options`
(`internal/node/service.go:70`), `api.Config` (`api.go:28`), and `store.Options`
(`store.go:38`) are all this pattern: required dependencies are positional, and
everything else is a field that can be left zero. The constructor then fills in
defaults for the zero values:

```go
func New(store Store, factory Factory, opts Options) *Registry {
	if opts.CheckTimeout <= 0 {
		opts.CheckTimeout = 30 * time.Second
	}
	if opts.CheckConcurrency <= 0 {
		opts.CheckConcurrency = 8
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	...
}
```

That is the whole "optional argument" mechanism in Go. There are no default
parameter values, no `*int` to mean "unset" in an ugly way — you put the
sentinel in the struct and normalise it in the constructor. Read the `if
opts.X <= 0` blocks as the documentation of what the defaults are.

**An interface field for the clock.** Notice `now func() time.Time` all over the
repo. `pool.NewManager(store, nil)` installs `time.Now`. But a test can install
a fixed clock:

```go
svc := NewManager(store, func() time.Time { return fixedNow })
```

`internal/pool/manager_test.go:162`. That is *dependency injection by function*.
The production code never checks whether it is under test; it just calls a
field. This is the single most valuable testing idiom in the repo, and it costs
one field.

#### Methods on named types

Go can put a method on any named type, including `string` aliases:

```go
type NodeStatus string

const (
	NodeStatusHealthy  NodeStatus = "healthy"
	NodeStatusDegraded NodeStatus = "degraded"
)

func (s NodeStatus) Valid() bool {
	for _, known := range AllNodeStatuses {
		if s == known {
			return true
		}
	}
	return false
}
```

That is `internal/metadata/model.go:62` and `:86`. A distinct named string type
means a `NodeStatus` cannot be passed where a `FileStatus` is expected, which
turns a whole class of bugs into compile errors. The constants are typed, so
`NodeStatusHealthy` is a `NodeStatus`, not a `string`. And `Valid()` is a plain
method on a value type — no pointer, no allocation, no error return, because
validity is a total function of the value.

**`switch` with no condition**, as used in every `Validate` method:

```go
func (p Pool) Validate() error {
	switch {
	case p.Name == "":
		return fmt.Errorf("%w: pool name must not be empty", ErrInvalid)
	case len(p.Name) > MaxNameLength:
		return ...
	}
	return nil
}
```

This is Go's version of a chain of ifs. A bare `switch {` compares each `case`
expression in order and runs the first true one. The repo uses it everywhere a
function must pick exactly one error to report, because returning the *first*
failure — in a defined order — is easier to test than returning all of them.

**`switch` with a value** is used for exhaustive mapping. `statusFor` at
`internal/node/service.go:324` maps a `provider.Health` to a
`metadata.NodeStatus`, including a `default` arm. And `Config.validate()` at
`config.go:194` uses a value switch to check the log level is one of four
allowed strings, with a `default` that reports the invalid value.

#### Exercise 1.3

Add a `Pool.StripeBytes()` method next to `ShardsPerStripe()` in
`internal/metadata/model.go`. It should return `int64(p.DataChunks) * p.ChunkSize`.
Confirm it matches `File.BytesPerStripe()` at `model.go:274`. Then add a
`TotalShards()` to `Pool` and check it agrees with `File.TotalShardCount()` at
`model.go:300` for a file whose size is a whole number of stripes.

### 1.4 Interfaces: the most important idea in this document

An interface in Go is a **set of method signatures**. A type implements it by
having the methods. There is no `implements` keyword, no explicit declaration,
and no embedding needed.

```go
type Pinger interface {
	Ping(ctx context.Context) error
}
```

That is `internal/api/api.go:24`. Anything with a `Ping(context.Context) error`
method — including the whole `metadata.Store` interface — satisfies it. The
`api` package never names the concrete SQLite type; it only knows `Pinger`.

The rule that makes this work: **an interface belongs to the consumer, not the
provider.** `Pinger` is declared in `api`, not in `metadata` or `db`, because
`api` is the package that needs to ask "can I reach the database?" and nothing
else cares. This is the "accept interfaces, return structs" rule, and it is the
reason Go interfaces stay small.

#### The interfaces in this repo

| Interface | Where | Methods | Implemented by |
| --- | --- | --- | --- |
| `metadata.Store` | `metadata/store.go` | 24 | `metadata/sqlite.Store` |
| `pool.Store` | `pool/manager.go` | 11 | `metadata/sqlite.Store`, `pool.fakeStore` (test) |
| `pool.Service` | `pool/manager.go` | 8 | `pool.Manager` |
| `node.Service` | `node/service.go` | 8 | `node.Registry` |
| `node.Store` | `node/service.go` | 5 | `metadata/sqlite.Store` |
| `node.Factory` | `node/service.go` | 1 | `factory.Factory` |
| `provider.StorageNode` | `provider/provider.go` | 7 | `gdrive.Client`, `localfs.Node` |
| `chunker.Source` | `chunker/chunker.go` | 1 | a func via `chunker.SourceFunc` |
| `api.Pinger` | `api/api.go` | 1 | `metadata/sqlite.Store` |

Notice how much they overlap. `pool.Store` re-declares eleven methods that
`metadata.Store` also has. That is deliberate and worth understanding: `pool`
declares *the eleven methods it needs*, not "the whole store interface".
A narrow interface is the unit of coupling in Go. If `metadata.Store` grows a
method, `pool` is unaffected; if it shrinks a method `pool` uses, only `pool`
breaks.

#### Interfaces make fakes trivial

Because an interface is just a method set, a test fake is a struct with those
methods. Look at `internal/pool/manager_test.go:14`:

```go
type fakeStore struct {
	pools map[string]metadata.Pool
	nodes map[string][]metadata.Node
	files map[string][]metadata.File
	// ...
	putErr error
	calls  []string
}

func (f *fakeStore) CreatePool(_ context.Context, pool metadata.Pool) error {
	f.calls = append(f.calls, "CreatePool:"+pool.ID)
	if f.putErr != nil {
		return f.putErr
	}
	// ...
}
```

Three Go features at once:

1. **A struct in a `_test.go` file, in the same package, is invisible to the
   production build.** You get a test double with zero production cost. Go
   explicitly supports this; the file suffix does the work.
2. **`_ context.Context` in the signature.** The blank identifier is a
   parameter you are not using. The compiler will not let you *name* an unused
   variable, and `_` is the escape hatch.
3. **`f.calls` records the interaction.** The test then asserts on it:

   ```go
   if len(store.calls) != 0 {
       t.Errorf("Create() called the store (%v), want no store calls", store.calls)
   }
   ```

   That is how you test *that validation happens before persistence* — a
   property about ordering, checked by observing that the store was never
   touched.

A fake is also the reason `Factory` is an interface of exactly one method
(`internal/node/service.go:19`). With one method you can even use a function
type directly, which is what `chunker.SourceFunc` does for `chunker.Source`:

```go
type SourceFunc func(index int64) (io.ReadCloser, error)

func (f SourceFunc) Open(index int64) (io.ReadCloser, error) { return f(index) }
```

`SourceFunc` is the adapter that turns an ordinary function into a
`chunker.Source`. You will write adapters like this constantly; they are the
escape hatch for "this interface has one method, I do not want a named type."

#### Compile-time interface assertions

```go
var _ Service = (*Manager)(nil)
```

That is `internal/pool/manager.go:50` and `node/service.go:49`. Read it as: "a
`*Manager` must satisfy `Service`; assign `nil` (which is a valid `*Manager`) to
a `Service` variable to prove it, and throw the variable away."

If `Manager` is missing a method, the package does not compile. This is a
zero-cost compile-time guarantee that the concrete type implements the contract
the consumers will use — a check `golangci-lint` also performs, but doing it in
the source means it can never drift.

#### Interfaces and nil

An interface value is a pair: a concrete type and a value. It is `nil` only when
*both* are nil. So this is the classic Go bug:

```go
func NewManager(store Store, now func() time.Time) *Manager { ... }

// caller passes a nil concrete type:
var s *sqlite.Store
NewManager(s, nil)   // s is not nil as an interface!
```

The fix, used in `api.New` (`api.go:58`):

```go
if cfg.Pools == nil {
	return nil, errors.New("api: Config.Pools is required")
}
```

The constructor validates every required dependency and refuses to build a
half-working object. This is why `api.New` returns an error at all — not because
routing can fail, but because the wiring must be checked. Read the `if
cfg.X == nil` block at the top of every `New` in this repo as a list of
preconditions.

#### When *not* to use an interface

Do not define an interface with one implementation "for testability" in
isolation. The repo is disciplined here: `metadata.Store` exists because
`pool`, `node`, `store`, and `api` all need it and any of them could be backed
by a different database. `api.Pinger` exists because `api` needs to ask about
reachability and should not care that it is a database. Interfaces that exist
only so one test can substitute one fake are a smell; the test can use the real
thing against a real in-memory SQLite, which is what this repo's store tests do.

### 1.5 Errors

Errors are values. Create them with `errors.New` for static messages:

```go
var ErrNotEmpty = errors.New("pool: still contains files")
var ErrNoClient = errors.New("node: no client for this node")
```

and with `fmt.Errorf` when you need formatting. The critical part is `%w`:

```go
return nil, fmt.Errorf("pool: get %s: %w", poolID, err)
```

`%w` **wraps**: the new error keeps a reference to the old one. The result is a
chain — `pool: get 01H…: sql: no rows in result set` — and `errors.Is` can walk
it. Without `%w`, the cause is lost forever, and every layer above has to guess.
Read every `fmt.Errorf` in this repo and notice that `fmt.Errorf` is always used
with `%w` when there is an error to preserve.

**The sentinels.** `internal/metadata/errors.go` defines exactly three, and the
whole application branches on them:

```go
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
	ErrInvalid  = errors.New("invalid")
)
```

The layering contract, from `docs/architecture.md`:

> The store translates driver errors into them, `pool` wraps them with context,
> and `api` maps them to status codes in one switch.

So a SQLite `sql.ErrNoRows` becomes `metadata.ErrNotFound` deep in
`metadata/sqlite`, `pool.Manager` wraps it with `"pool: get 01H…"`, and `api` maps
it to 404 without ever having seen the driver.

**Checking** uses `errors.Is`, which walks the wrap chain:

```go
if !errors.Is(err, metadata.ErrInvalid) {
	t.Errorf("Create() error = %v, want it to wrap metadata.ErrInvalid", err)
}
```

**Creating a wrapped sentinel** uses `fmt.Errorf` with `%w` on the left and a new
message on the right. This is the one place the pattern looks odd:

```go
return metadata.Pool{}, fmt.Errorf("%w: pool name must not be empty", ErrInvalid)
```

The sentinel is *first*, then a colon, then the human-readable detail. Read it
as: "this is `ErrInvalid`, and the specific reason is…". The `%w` is what makes
`errors.Is(err, metadata.ErrInvalid)` true while `err.Error()` still names the
rule that was broken. Every `Validate` method in `metadata` does this.

**Mapping to HTTP** is a single `switch` in `internal/api/api.go:238`:

```go
func (s *Server) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, metadata.ErrNotFound):
		s.writeError(w, r, http.StatusNotFound, codeNotFound, "the requested resource does not exist")
	case errors.Is(err, pool.ErrNotEmpty):
		s.writeError(w, r, http.StatusConflict, codeConflict, "…")
	case errors.Is(err, metadata.ErrConflict):
		s.writeError(w, r, http.StatusConflict, codeConflict, "the resource already exists")
	case errors.Is(err, metadata.ErrInvalid):
		s.writeError(w, r, http.StatusBadRequest, codeBadRequest, publicMessage(err))
	case errors.Is(err, context.Canceled):
		// log at debug, write nothing
	case errors.Is(err, context.DeadlineExceeded):
		s.writeError(w, r, http.StatusGatewayTimeout, codeUnavailable, "…")
	default:
		// log in full, return a generic message
	}
}
```

Three things to notice, and they are the whole security posture of the service:

1. **`context.Canceled` writes nothing.** The client hung up; there is nobody to
   tell. Logging at debug is enough.
2. **`default` logs the real error and returns a generic message.** A driver
   error can contain a file path or a connection string. The client gets
   `"an unexpected error occurred"`; the operator gets the full error in the logs.
3. **Only `ErrInvalid` messages reach the client verbatim** — via
   `publicMessage(err)`, which strips the `"invalid: "` prefix and returns the
   rest. A client can fix a rule it can read; it cannot fix a stack trace.

**`errors.Join`** (Go 1.20+) collects several errors into one:

```go
var errs []error
if err != nil {
	errs = append(errs, err)
}
...
return errors.Join(errs...)
```

Used in `config.go:164` (collect every invalid setting, report them all at once
rather than one per restart) and in `node.Registry.CheckAll` (`service.go:321`,
one goroutine per node failed). `errors.Join` returns `nil` if every argument is
`nil`, and its result satisfies `errors.Is` against all of them.

**`errors.As`** extracts a typed error from a chain:

```go
var tooLarge *http.MaxBytesError
if errors.As(err, &tooLarge) { ... }

var typeErr *json.UnmarshalTypeError
if errors.As(err, &typeErr) { ... }
```

That is `internal/api/api.go:306` and `:311`. Use `errors.Is` for sentinels,
`errors.As` when you need the *value* inside a typed error. The second argument
is a pointer to a pointer, because `As` writes into it.

**Never return a bare `nil` interface from a failing function.** The `return
nil, nil` at `app.go:94` is fine because it is a success. But note the repo's
careful habit of returning *typed* empties on error:

```go
return metadata.Pool{}, fmt.Errorf(...)
```

rather than a bare `return`, so the caller cannot accidentally use a
partially-filled value.

#### Exercise 1.5

Add a fourth sentinel, `metadata.ErrUnavailable`, to `metadata/errors.go`. Map
it in `writeServiceError` to 503. Then find `store.ErrNoUsableNodes` in
`internal/store/store.go:23` and decide: should it become `ErrUnavailable`, or
should it stay a store-level error that `api` maps by name? Write down which and
why. (There is no single right answer; being able to argue it is the point.)

### 1.6 Slices, maps, and `append`

**A slice is a view into a backing array**: a pointer, a length, and a capacity.
`append` returns a new slice header. It does not modify the original header.

```go
sizes = sizes[:0]                                  // reuse: length 0, same backing array
for filled < pool.DataChunks { sizes = append(sizes, chunk.Size) }
```

That is `internal/store/store.go:199`. The `sizes[:0]` reset is the
"reusable buffer" idiom: you keep the allocation and clear the length, so a
million-iteration loop does not allocate a million times. `shards = append(shards[:0], data...)`
at line 229 does the same thing with a variadic expansion.

`append` in a loop where you do not preallocate is also legal and common, just
less efficient:

```go
var errs []error
errs = append(errs, err)
```

Note `var errs []error` (a nil slice) is the idiomatic "empty or absent" slice.
It appends fine, ranges fine, and its `len` is 0. Passing a nil slice to
`json.Marshal` produces `null` rather than `[]`, which is why response builders
in this repo often initialise with `make([]T, 0, n)`.

**Maps** are `map[K]V`. Reading a missing key gives the zero value and `ok=false`;
the comma-ok idiom is used throughout:

```go
slot, ok := r.entries[nodeID]
if !ok {
	slot = &entry{}
	r.entries[nodeID] = slot
}
return slot
```

That is `node.Registry.slot` at `service.go:342`. The function returns a pointer
*into* the map so the caller can mutate the entry under its own lock, while the
map itself is protected by `r.mu`. That is a small but real concurrency pattern:
a per-key mutex inside a map guarded by one mutex.

Maps are not ordered. Anywhere output order matters, the code sorts or indexes
explicitly — which is exactly why the project uses ULIDs (Part 2) so that
`ORDER BY id` gives a stable, chronological order for free.

**Maps of slices as a poor man's set:**

```go
pools := make(map[string]metadata.Pool)
if _, exists := f.pools[id]; exists {
	return metadata.ErrConflict
}
f.pools[id] = pool
```

You will see `_, ok := m[k]` used as an existence check constantly.

**`clear`** (Go 1.21) zeroes a slice or map in place, and it is used for
sensitive data:

```go
func clearAll(bufs [][]byte) {
	for _, b := range bufs {
		clear(b)
	}
}
```

`internal/store/store.go:377`. Between stripes, the shard buffers are zeroed so
a later stripe cannot read the tail of an earlier one. Note the `for` loop
wrapping `clear` — `clearAll` takes a `[][]byte` and cannot `clear` the outer
slice's elements, because those are slice headers, not data. Small detail, but
it is the kind of thing that makes Go's memory model click.

**Slices are the parameter type you almost always want.** The repo passes
`[]metadata.Node` and `[]metadata.Chunk` everywhere, never arrays. `nil` is a
valid slice, so a nil slice argument is a valid "no items".

### 1.7 Generics

Go has type parameters. The repo uses them sparingly — which is the right
amount — in exactly two places.

**A generic function:**

```go
func runConcurrently[T any](n int, limit int, fn func(i int) T) []T
```

(used as `runConcurrently(len(plan), s.concurr, func(i int) shardResult {...})`
in `store.go:292`). The `[T any]` means "a type parameter named T, constrained
to `any`". Callers get back `[]shardResult` and the compiler infers `T`. Compare
with the pre-generics style, which would have forced a hand-written
`runConcurrentlyInt`, `runConcurrentlyErr`, and so on for every return type.

**A generic container:** `chunker.SourceFunc` is not generic, but
`logging.WithLogger` and the various `[]error` joins are the sort of small helper
where generics would not pay. When you are learning, the rule is: reach for
generics when you are about to write the *same function body* a third time with
a different type, and not before. The Go team themselves have said generics
should be used "sparingly".

You will see `[T any]` and maybe `[T comparable]` in the standard library
(`slices.Sort`, `maps.Keys`). That is enough to read this codebase.

### 1.8 Concurrency

Go's model is: **goroutines + channels + `sync`, and almost nothing else.**
There is no lock hierarchy enforced by the compiler, no actor framework, no
`async`/`await` — just `go`, `chan`, `select`, and a `sync` package.

**`go` starts a goroutine.** It is a function call prefixed with `go`; the
current function continues immediately.

**Channels** carry values and synchronise. `make(chan error, 1)` is a buffered
channel of errors with capacity 1. This is how `app.Run` waits for the HTTP
server (`internal/app/app.go:147`):

```go
errCh := make(chan error, 1)
go func() {
	errCh <- a.api.ListenAndServe(ctx, a.cfg.HTTP.Addr, a.cfg.HTTP.ShutdownTimeout)
}()

select {
case err := <-errCh:
	return err
case <-ctx.Done():
	a.logger.Info("shutdown signal received")
}
```

Read this as a two-way race: "whichever happens first — the server failing, or
the process being signalled — decide what to do." The buffer of 1 matters: it
means the goroutine can send and finish even if nobody is receiving yet, so it
never leaks.

**`sync.WaitGroup`** waits for a fixed set of goroutines:

```go
var wg sync.WaitGroup
for i, record := range records {
	wg.Add(1)
	go func(i int, nodeID string) {
		defer wg.Done()
		// ...
	}(i, record.ID)   // <- arguments passed in, NOT captured
}
wg.Wait()
```

That is `node/service.go:296`. Note the `defer wg.Done()` and the explicit
arguments to the closure. In Go < 1.22, the loop variable `i` was *reused*, so
capturing it directly was a bug; passing it as a parameter is the safe form and
is what the code does. (Go 1.22+ changed the semantics, but the explicit form
still reads clearly and is the habit worth forming.)

**A semaphore limits concurrency.** `CheckAll` spawns one goroutine per node but
caps how many run at once:

```go
sem := make(chan struct{}, limit)   // a buffered channel used as a counting semaphore
...
sem <- struct{}{}                  // acquire
defer func() { <-sem }()           // release
```

`limit` comes from `Options.CheckConcurrency` (default 8). This is the standard
Go idiom for "bounded worker pool" and you will write it again. An alternative
in modern Go is `errgroup.SetLimit`, but the std library here does not pull in
`x/sync`, so the hand-rolled version stands.

**`sync.Mutex`** protects a struct's fields:

```go
type Registry struct {
	store   Store
	factory Factory
	mu      sync.Mutex
	entries map[string]*entry
}

type entry struct {
	mu     sync.Mutex
	client provider.StorageNode
}
```

There are two levels here. `r.mu` guards `r.entries` (the map itself).
`entry.mu` guards one node's cached client. That is the point of `slot()`
returning a `*entry`: the outer lock is released before the caller takes the
inner one, so checking node A never blocks touching node B.

**`defer` is the point of the whole pattern.** `defer` runs a function when the
*surrounding function* returns — on every path, including `return`, `panic`, and
early exit. That is why every `Lock` has a matching `defer Unlock`, every
goroutine has a `defer wg.Done()`, and every `http.MaxBytesReader` in `decodeJSON`
is scoped safely:

```go
ctx, cancel := context.WithTimeout(ctx, r.checkTimeout)
defer cancel()
```

Learn `defer` properly now. It is the reason Go code can be written without
`try/finally` and without leaking locks.

#### `context.Context` — the cancellation and deadline carrier

`context.Context` is Go's answer to "how do I tell an operation to stop, and how
do I pass a request id and a logger down ten call layers without ten extra
parameters?"

Rules you must internalise:

- **`ctx context.Context` is the first parameter** of any function that does I/O
  or calls something that does. Not optional.
- **A `ctx` is never stored in a struct field** (the repo stores `now func()`, not
  a context), because a context belongs to one operation, not to an object's
  lifetime.
- **Passing a ctx down is free; passing one *up* is forbidden.** You create a
  child with `context.WithCancel` / `WithTimeout` / `WithValue`, always with
  `defer cancel()`.
- **Nil means "background, never cancels"** — only `main` and tests should do it.
  `cmd/server/main.go:14` does it correctly with a signal-aware context.

`context.WithValue` carries request-scoped data, and the key must be an
unexported type to avoid collisions:

```go
type requestIDKey struct{}     // a unique, unexported type

func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !safeRequestID(id) {
			id = uuid.NewString()
		}
		w.Header().Set(RequestIDHeader, id)
		ctx := context.WithValue(r.Context(), requestIDKey{}, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
```

`internal/api/middleware.go:19` and `:28`. The unexported `requestIDKey` type is
the trick: nobody outside `api` can construct that key, so nobody can collide
with it. The value is a string; the `_` swallows the failed type assertion.
The `safeRequestID` check is a nice touch — a client-supplied request id is only
trusted if it is short and alphanumeric, so it cannot be used to inject
newlines into logs.

Then any handler can pull the id back out for the error envelope:

```go
body.Error.RequestID = RequestIDFromContext(r.Context())
```

`internal/api/api.go:233`. One id, set once at the edge, echoed in the
`X-Request-ID` header, in every log line, and in the error body.

#### `signal.NotifyContext` — graceful shutdown

```go
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	if err := app.Run(ctx); err != nil {
		stop()
		fmt.Fprintf(os.Stderr, "distributed-drive: %v\n", err)
		os.Exit(1)
	}
}
```

`cmd/server/main.go`. `Ctrl-C` (SIGINT) and `docker stop` (SIGTERM) cancel the
context, and every layer that respects the context unwinds: in-flight requests
finish within the shutdown timeout, the server closes, the store closes, the
process exits 0. `app.Run` then does a second `select` waiting up to
`ShutdownTimeout + 5s` for the server goroutine to actually return, so a stuck
request cannot hang the process forever. This is a complete, correct Go
lifecycle in twenty-one lines — read it twice.

#### The race detector

The service is concurrent by design (ULID generation, the HTTP server, per-node
clients, concurrent shard uploads). So the Makefile has a dedicated target:

```bash
make test-race    # go test -race ./...
```

`-race` instruments every memory access and reports a data race at runtime. If
you ever see one, the fix is almost always to widen a lock or move a shared
value behind a mutex, exactly as `Registry.entries` does. Run it often.

---

## Part 2 — Go style as practised in this repo

These are the conventions a Go reviewer will expect. The code in this repository
follows all of them, so read the code as the reference.

### Errors

- Return `error` as the last return value. Always.
- Wrap with context: `fmt.Errorf("pool: get %s: %w", poolID, err)`.
- The context string is `package: operation detail`, lower-case, no trailing
  punctuation, naming *what you were doing*.
- Create sentinels with `errors.New` in a `var` block. Compare with
  `errors.Is`. Extract typed errors with `errors.As`.
- Collect multiple errors with `errors.Join(errs...)`.
- Never compare errors with `==` (unless comparing to a sentinel you created
  yourself and know has not been wrapped — and even then, prefer `errors.Is`).

### Naming

- Short, lowercase, no underscores or mixedCaps. `validInput`, `nodeID`,
  `chunkSize`, `failsafe`, `idMu`.
- Exported identifiers are `PascalCase`; the doc comment starts with the name.
- Interface names: a role, not a behaviour. `Store`, `Service`, `Factory`,
  `Resolver`, `Source`, `Pinger`. Go style says "one-method interfaces should be
  named after the method" — hence `Pinger`, and the analogous `Chunker`-style
  names you will meet later.
- A `New` function returns the concrete type, never an interface. Return
  interfaces, receive concrete types.
- Package names are short and singular: `pool`, `node`, `id`, `chunker`, `ec`,
  `store`. Not `pools`, `util`, `common`, `helpers`.

### Comments and godoc

- **Every exported identifier gets a doc comment starting with its name.** That
  is a hard convention, checked in review. Read `internal/api/health.go` for the
  pattern.
- Unexported helpers get a comment only when the *why* is not obvious.
- Comments explain **why**, not what. `// increment the index` on `s.index++` is
  noise. `// the upstream entropy source is not safe for concurrent use` is gold.
- Doc comments in this repo are unusually good. `internal/ec/ec.go`,
  `internal/chunker/layout.go`, and `internal/placement/placement.go` each open
  with a paragraph of intent. Read them; they are the best Go prose in the repo.

### The `if err != nil` shape

```go
result, err := doThing()
if err != nil {
	return nil, fmt.Errorf("package: do the thing: %w", err)
}
return result, nil
```

The happy path stays unindented. This is the single most recognisable shape in
Go. When you see it, the code is doing the ordinary thing.

### Receivers

- Consistent per type. All `Pool` methods use `(p Pool)`; all `Manager` methods
  use `(m *Manager)`.
- Value receiver for small immutable structs; pointer for stateful.
- **Never mix** — a type with some value and some pointer methods is confusing,
  because then only some of its methods see a mutable copy. `node.Registry` is
  all-pointer; `metadata.Pool` is all-value; that consistency is deliberate.

### Structs

- Exported fields for data crossing package boundaries, with JSON tags.
- Field alignment is not a concern in Go the way it is in C; the compiler pads.
- `Options` / `Config` structs for constructors with more than a few
  parameters, with the "normalise the zero values in `New`" pattern.

### Imports

- Three groups: stdlib / third-party / this module.
- Alias only to disambiguate or to add meaning (`metastoresqlite`).
- `_ "import"` for side-effect-only imports (blank import) — used for driver
  registration.

### Concurrency

- `ctx` first parameter; `defer cancel()` immediately after any
  `WithCancel`/`WithTimeout`.
- `defer mu.Unlock()` right after `mu.Lock()`.
- `defer wg.Done()` right after `wg.Add(1)`.
- Never start a goroutine without knowing how it terminates.

### Testing

- `TestXxx` names that describe behaviour, not the function under test:
  `TestDeleteRefusesAPoolThatStillHoldsFiles`, not `TestDelete`.
- `t.Helper()` in helpers.
- `t.Fatal` to stop, `t.Error` to continue.
- Table-driven subtests with `t.Run(tt.name, ...)`.
- Compare with `errors.Is`, not `==`, in assertions.

---

## Part 3 — The project map

### What the service does

Files are split into chunks, chunks are grouped into **stripes** of `K` data +
`M` parity shards, shards are placed on **nodes** (Google Drive accounts or local
directories), and the mapping is recorded in SQLite. You can lose up to `M` nodes
per stripe and still read every byte back.

### Directory layout, top to bottom

```
cmd/server/            process entry point, signals, exit code — 21 lines, nothing else
internal/app/          wiring, startup, graceful shutdown
internal/api/          HTTP: routing, status codes, JSON, middleware
internal/fileapi/      the file upload/download/repair routes
internal/authflow/     OAuth handshake
internal/pool/         pool rules: identity, validation, capacity
internal/store/        the storage engine: write, download, repair, scrub
internal/chunker/      file → fixed chunks, and chunks → file
internal/ec/           erasure coding (Reed-Solomon wrapper)
internal/placement/    which node gets which shard
internal/crypto/       server-side encryption
internal/node/         node registry, health checks
internal/provider/     the StorageNode interface
internal/gdrive/       Google Drive provider
internal/provider/localfs/  local filesystem provider
internal/factory/      builds a provider client for a node
internal/metadata/     domain model + Store interface
internal/metadata/sqlite/  the one package that knows SQL
internal/db/           connection, pragmas
internal/db/migrate/   embedded versioned migrations
internal/id/           ULID generation and validation
internal/config/       env-var configuration
internal/logging/      slog setup and helpers
```

**The dependency direction is one-way, downward only.** `api` may import `pool`
and `fileapi`; `pool` may import `metadata` and `id`; only `metadata/sqlite` may
import `database/sql` and write SQL. Nothing in the compiler enforces this — it
is the import graph plus review. That discipline is what makes "swap SQLite for
Postgres" a matter of implementing one interface, not a rewrite.

### How one request flows

Take `POST /api/pools`. Trace it:

```
curl
 │
 ├─ cmd/server/main.go        app.Run(ctx)
 ├─ internal/api/api.go       chi router matches /api/pools → handleCreatePool
 │    └─ middleware: recoverer → requestID → realIP → logRequest
 ├─ internal/api/pools.go     decodeJSON into createPoolRequest, then:
 ├─ internal/pool/manager.go  Manager.Create:
 │    ├─ id.New()             ULID
 │    ├─ pool.Validate()      rules → metadata.ErrInvalid
 │    └─ store.CreatePool     INSERT
 ├─ internal/metadata/sqlite/pool.go   prepared statement, scan into metadata.Pool
 └─ back up: writeJSON(w, r, 201, pool)
```

If the request is invalid, the error is wrapped with `"pool: create \"x\""`,
comes back through `writeServiceError`, matches `errors.Is(err,
metadata.ErrInvalid)`, becomes HTTP 400 with a message the client can act on,
and `logRequest` writes one line at warn level. That is the whole system in one
trace.

### Configuration

All config is environment variables prefixed `DD_` (`config.EnvPrefix`). Read
`internal/config/config.go` closely — it is a clean example of dependency
injection for a dependency you cannot change:

```go
func Load() (Config, error) { return loadFrom(os.LookupEnv) }

type lookupFunc func(key string) (string, bool)

func loadFrom(lookup lookupFunc) (Config, error) {
	cfg := Defaults()
	// ... str("HTTP_ADDR", &cfg.HTTP.Addr) ...
}
```

`Load` is a one-line wrapper around `loadFrom`, and `loadFrom` takes the
environment-lookup function as a parameter. A test can pass a fake `lookupFunc`
that returns whatever it likes and assert on the parsed `Config`, with no real
environment mutation and no parallel-test interference. That is the same
"inject the clock" trick as `now func() time.Time`, applied to the whole
environment. Read `config_test.go` to see it in action.

### Identifiers: ULIDs, not UUIDs

```go
var (
	entropyMu sync.Mutex
	entropy   = ulid.Monotonic(rand.Reader, 0)
)

func New() string {
	now := ulid.Timestamp(time.Now())
	entropyMu.Lock()
	defer entropyMu.Unlock()
	return ulid.MustNew(now, entropy).String()
}
```

`internal/id/id.go`. A ULID is 26 characters: a 48-bit millisecond timestamp
followed by 80 bits of entropy. The consequences the project cares about:

- **Lexicographically sortable.** `ORDER BY id` is chronological, so listings
  need no `ORDER BY created_at` and no second sort key.
- **Monotonic within a process.** `ulid.Monotonic` guarantees two ids minted in
  the same millisecond still increase, so a listing page cannot show duplicates
  or reorder.
- **`id.IsValid` gates every request path.** `pool.Manager.Get` checks
  `if !id.IsValid(poolID)` before touching the store. A malformed id is a 400,
  not a database query. That is a real defence: `../../etc/passwd` as a pool id
  is rejected by `pool.Manager.Get`, and the test at
  `manager_test.go:229` proves it never reaches the store.

**The mutex looks gratuitous. It is not.** The `ulid.Monotonic` entropy source is
stateful and not safe for concurrent use, and the library's locked variant does
not satisfy `io.Reader`, so the wrapper takes a `[]byte`. The `defer
entropyMu.Unlock()` is what makes that correct under load — and it is why
`make test-race` is part of the gate.

### Logging

The project uses the standard library's structured logger, `log/slog`, not a
third-party one. Two consequences:

- **Log messages are constants, never `fmt.Sprintf`.** Data goes in
  key-value pairs: `s.logger.Info("starting distributed-drive", "addr", addr,
  "config", cfg.String())`. This is what makes JSON logs queryable.
- **`Config.String()` redacts secrets.** Look at `config.go:220`:
  `"token_key:%t"` — it prints *whether* a key is set, never the key. When you
  add a field to `Config`, add it to `String()` in the redacted form. There is a
  test for this; find it in `config_test.go`.

---

## Part 4 — A guided tour of the code

Read the files in this order. Each is annotated with *what Go it teaches*.

### 4.1 `cmd/server/main.go` — the shape of a Go program

21 lines. Teaches: `package main`, `os.Exit`, `signal.NotifyContext`.

```go
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)

	if err := app.Run(ctx); err != nil {
		stop()
		fmt.Fprintf(os.Stderr, "distributed-drive: %v\n", err)
		os.Exit(1)
	}
}
```

What to notice:

- `main` does not `log.Fatal` — it writes to `os.Stderr` itself, because the
  structured logger is `app`'s job, not `main`'s.
- `os.Exit(1)` on error, and `stop()` called first to release the signal
  handler. Returning from `main` is exit 0; `os.Exit(1)` is failure.
- The entry point holds *no logic*. Everything is in `app.Run`.

### 4.2 `internal/config/config.go` — constructors, injection, validation

Teaches: grouped structs, the `Options` pattern, multi-error validation,
`errors.Join`, dependency injection of a function.

The four helper closures in `loadFrom` are the interesting part:

```go
str := func(key string, dst *string) {
	if v, ok := lookup(EnvPrefix + key); ok {
		*dst = strings.TrimSpace(v)
	}
}
dur := func(key string, dst *time.Duration) { … parseDuration … }
boolean := func(key string, dst *bool) { … parseBool … }
positiveInt := func(key string, dst *int) { … parsePositiveInt … }
```

Each takes a **pointer to the field it should fill** (`&cfg.HTTP.Addr`), reads
the prefixed key from the injected `lookup`, parses it, and either writes it or
appends a parse error to `errs`. The pointer is the mechanism: `loadFrom` never
assigns to `cfg` directly, it hands out addresses. That is a different flavour of
Go from the rest of the repo, and worth recognising.

Read `Config.validate()` next. It returns `[]error`, not one error, so an
operator starting the service with three bad variables sees three problems at
once instead of discovering them one restart at a time. The values are checked
*after* parsing, so a negative timeout reports "must be positive" rather than
failing mysteriously later.

### 4.3 `internal/metadata/model.go` — the domain, in Go

Teaches: named string types, grouped constants, value receivers, bare `switch`,
`%w` sentinels, arithmetic in methods.

This is the vocabulary every other package speaks. Read it top to bottom once.
Specific things to internalise:

- **The constants encode the physics.** `MinChunkSize = 1 << 20` is not a
  preference; the erasure coder's working set is `(K+M) * chunkSize` and
  anything below 1 MiB makes that set too small to be worth the overhead.
  `MaxShards = 256` is the library's limit. The *reason* is often in the
  comment; the comment is the design.
- **`Validate()` on every type**, all with a bare `switch` returning the first
  failure wrapped in `ErrInvalid`. This is the validation entry point for the
  whole service, and it lives with the types, not in a service layer.
- **Derived values are methods, not fields.** `ShardsPerStripe()`,
  `BytesPerStripe()`, `Stripes()`, `DataShardCount()`, `ParityShardCount()`,
  `TotalShardCount()`, `LastDataShardSize()`. A `File` row in the database
  stores size, chunk size, K, and M; everything else is computed. No redundant
  state, no way for the two to disagree.
- **`Node.Available()` is a total function** that never returns a negative
  number — it clamps at zero. That clamping is a decision about semantics
  (a full node has zero free space, not negative free space) and it is why
  `summarise` in `pool.Capacity` can sum it without a max(0, …) at every step.

### 4.4 `internal/metadata/store.go` — one big interface

Teaches: interface design, method grouping, why narrow interfaces matter.

24 methods, grouped by aggregate (pools, nodes, membership, files, chunks, plus
`WithTx`, `Ping`, `Close`). Read it as the *complete* persistence contract of
the service. Every method takes `ctx` first and returns `error` last.

`WithTx` is the one to look at twice:

```go
WithTx(ctx context.Context, fn func(ctx context.Context, tx Store) error) error
```

A transaction is expressed as a *function* that receives a transactional `Store`.
The callback pattern means the transaction's lifetime is scoped to the function —
no `Begin`/`Commit`/`Rollback` for a caller to forget, and no way to hold a
transaction open across an `await`. Compare with a `Begin() (Tx, error)` API,
where forgetting `defer tx.Rollback()` is the classic bug. This is the single
best error-handling pattern in concurrency-sensitive Go, and `api`, `pool`, and
`store` all use it.

### 4.5 `internal/pool/manager.go` — a service layer

Teaches: a service struct, a narrow local `Store` interface, wrapping errors,
`Service` interface + `*Manager` implementation, functional options.

`pool.Store` re-declares only the eleven methods `Manager` needs. That is
coupling at its smallest: `metadata.Store` can gain methods without touching
`pool`.

Read the shape of every method. They all do the same three things:

```go
func (m *Manager) Get(ctx context.Context, poolID string) (metadata.Pool, error) {
	if !id.IsValid(poolID) {                                    // 1. validate input at the edge
		return metadata.Pool{}, fmt.Errorf("%w: pool id %q is not a valid ULID",
			metadata.ErrInvalid, poolID)
	}

	pool, err := m.store.GetPool(ctx, poolID)                   // 2. one call to the store
	if err != nil {
		return metadata.Pool{}, fmt.Errorf("pool: get %s: %w", poolID, err)
	}

	return pool, nil
}
```

Validate → act → wrap. No branching, no business logic hiding in the store call.

`Delete` is the one with a real rule:

```go
files, err := m.store.ListPoolFiles(ctx, poolID)
if err != nil { … }
if len(files) > 0 {
	return fmt.Errorf("%w: pool %s holds %d file(s)", ErrNotEmpty, poolID, len(files))
}
if err := m.store.DeletePool(ctx, poolID); err != nil { … }
```

The schema cascades pool → file → chunk. Deleting a pool that still holds files
would erase the metadata for files whose shards are still sitting on storage
nodes — data you can no longer find. So the guard lives *here*, in the service,
not in the schema: the schema cannot know that a cascade is destructive. The
error is a new sentinel, `pool.ErrNotEmpty`, that `api` maps to 409 with a
message telling the user what to do.

`Capacity` and `summarise` teach arithmetic-with-early-exit:

```go
var minAvailable int64
first := true

for _, node := range nodes {
	if node.Capacity <= 0 { continue }        // unknown size: skip, don't guess
	available := node.Available()
	capacity.KnownNodes++
	// …accumulate…
	if first || available < minAvailable {
		minAvailable = available
		first = false
	}
}
```

The `first` boolean is the "have I seen any real node yet" flag, because zero is
a legitimate minimum and you cannot use `minAvailable == 0` to mean "unset".
And `LogicalCapacity = minAvailable` is the real insight: because every stripe
puts one shard on every node, the pool's usable size is bounded by its
*emptiest* node, not its total. A 6-node pool of 100 bytes each, with 60 used on
one, holds 40 bytes — not 390. The test at `manager_test.go:337` asserts exactly
that.

### 4.6 `internal/api/api.go` — HTTP handlers

Teaches: chi routing, the `Config` struct, optional-dependency registration,
middleware chaining, JSON encode/decode discipline, the error switch.

**Routing** is chi, and the shape is declarative:

```go
r := chi.NewRouter()
r.Use(s.recoverer)
r.Use(s.requestID)
r.Use(s.realIP)
r.Use(s.logRequest)

r.NotFound(…)
r.MethodNotAllowed(…)

r.Get("/health", s.handleHealth)

r.Route("/api", func(api chi.Router) {
	api.Post("/pools", s.handleCreatePool)
	api.Route("/pools/{poolID}", func(pool chi.Router) {
		pool.Get("/", s.handleGetPool)
		pool.Delete("/", s.handleDeletePool)
		pool.Get("/capacity", s.handlePoolCapacity)
		if s.nodes != nil {
			pool.Get("/nodes", s.handleListPoolNodes)
			// …
		}
	})
})
```

`{poolID}` is chi's path-parameter syntax, read back with
`chi.URLParam(r, "poolID")`. `r.Route` nests a sub-router, and the inner
handlers are indented one more level. `r.NotFound` and `r.MethodNotAllowed`
replace the default 404/405 pages with the standard error envelope, so even a
malformed URL gets a JSON body with a `requestId`.

**Conditional route registration** is the interesting bit. `if s.nodes != nil`
means the node routes are only mounted when a storage provider is configured.
That is a design choice with a real cost — the API surface differs between
deployments — and it is deliberate: a deployment with no provider configured
cannot do anything with those routes, and returning 404 for them is honest. Note
it also means the URL space is not stable across configs; if you care, register
the routes and return 503 instead.

**`decodeJSON` is three defences in one function:**

```go
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)   // 1. cap the body at 1 MiB

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()                            // 2. reject unknown fields

	if err := decoder.Decode(dst); err != nil {
		return classifyDecodeError(err)
	}

	var trailing json.RawMessage                               // 3. reject a second JSON value
	err := decoder.Decode(&trailing)
	switch {
	case errors.Is(err, io.EOF):
		return nil
	case err == nil:
		return fmt.Errorf("%w: the request body must contain a single JSON object", errTrailingJSON)
	default:
		return classifyDecodeError(err)
	}
}
```

`DisallowUnknownFields` is the strictness choice: a client that sends
`{"nmae": "x"}` gets a 400 naming the unknown field, instead of a silent
`Name: ""` that fails validation with a confusing message. `MaxBytesReader`
prevents a memory-exhaustion request. The trailing-value check stops
`{"a":1}{"b":2}`. `classifyDecodeError` then turns the stdlib's error into one
of the package's own sentinels, because `json.SyntaxError` messages are not
stable API.

**`writeServiceError`** was covered in 1.5. Read it once more and note that it is
the *only* place in the service that turns a Go error into an HTTP status. One
`switch`, one place, no per-handler status logic.

**`ListenAndServe`** is the same graceful-shutdown shape as `app.Run`, one level
down. Both are worth reading side by side: the "run in a goroutine, `select` on
error-or-ctx, then `Shutdown` with a fresh timeout context" pattern appears
verbatim in both.

### 4.7 `internal/api/middleware.go` — the cross-cutting concerns

Teaches: `http.Handler` wrapping, response-writer embedding, `recover`, context
plumbing, `context.WithValue`.

Each middleware is `func(http.Handler) http.Handler` — a decorator. `r.Use(s.recoverer)` wraps every request.

**`recoverer`** is the panic net. Go's `net/http` already recovers panics per
connection, but the default is to log to stderr and close the connection with
no response. This one turns a panic into a proper 500 with the standard
envelope, logs the stack, and keeps the server up:

```go
defer func() {
	recovered := recover()
	if recovered == nil { return }

	var err error
	if e, ok := recovered.(error); ok { err = e } else { err = fmt.Errorf("%v", recovered) }

	if errors.Is(err, http.ErrAbortHandler) {
		panic(recovered)      // deliberate abort: let net/http handle it
	}

	s.logger.ErrorContext(r.Context(), "handler panicked", "panic", recovered,
		"method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
	s.writeError(w, r, http.StatusInternalServerError, codeInternal, "an unexpected error occurred")
}()

next.ServeHTTP(w, r)
```

Two things to learn. First, `recover()` only works when called *directly* by a
deferred function — which is why the whole body is one anonymous `func` with the
`defer`. Second, the `http.ErrAbortHandler` check: that sentinel is how
`net/http` says "I meant to abort", and re-panicking preserves that intent
instead of turning a deliberate abort into a 500.

**`statusRecorder` is the embedding trick.** To log a response's status and size,
you must intercept `WriteHeader` and `Write`. Go has no way to wrap a
`ResponseWriter` after the fact, so you embed it and shadow the two methods:

```go
type statusRecorder struct {
	http.ResponseWriter   // embedded: the real writer, all other methods pass through
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 { r.status = status }
	r.ResponseWriter.WriteHeader(status)
}
```

Embedding `http.ResponseWriter` means `statusRecorder` automatically satisfies
`http.ResponseWriter` and only the two methods you override do anything
different. This "embed and shadow" pattern is how you add behaviour to a Go
interface you do not own, and you will use it for middleware, for
`bytes.Buffer` in `fmt.Fprintf`, and for `slog.Logger` handlers.

**`logRequest`** is where the level is chosen from the status:

```go
level := slog.LevelInfo
switch {
case rec.status >= 500: level = slog.LevelError
case rec.status >= 400: level = slog.LevelWarn
}
```

It also re-attaches a logger to the context (`logging.WithLogger`), so a
handler deep in the stack can log with the same request id. That is the payoff
of `context.WithValue` and an unexported key type.

### 4.8 `internal/node/service.go` — concurrency for real

Teaches: a stateful service, per-key locking, double-checked caching, a bounded
worker pool, and the "record the failure" pattern.

`Registry` caches one `provider.StorageNode` client per node, because opening one
involves an OAuth token exchange and you do not want that per request.

```go
func (r *Registry) Client(ctx context.Context, nodeID string) (provider.StorageNode, error) {
	record, err := r.store.GetNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	slot := r.slot(nodeID)
	slot.mu.Lock()
	defer slot.mu.Unlock()

	if slot.client != nil {
		return slot.client, nil       // cache hit
	}

	client, err := r.factory.Open(ctx, record)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoClient, err)
	}

	slot.client = client
	return client, nil
}
```

The cache check is *inside* the lock, not outside it. A double-checked lock with
the check outside would let two goroutines both open a client and one would be
discarded — a leak, and potentially a duplicate OAuth grant. Correct
double-checked locking in Go needs the check inside the mutex (Go's memory model
makes an unsynchronised read of `slot.client` a data race regardless).

Note the error wrapping with two `%w`:

```go
return nil, fmt.Errorf("%w: %w", ErrNoClient, err)
```

Go 1.20+ allows multiple `%w`, producing an error that matches *either* sentinel
via `errors.Is`. That is how the caller can distinguish "this account is not
authorised" from "this deployment is misconfigured" — exactly what
`Check` needs:

```go
client, err := r.Client(ctx, nodeID)
if err != nil {
	if !errors.Is(err, ErrUnauthorized) {
		return record, err          // a real failure, do not record a status
	}
	updated, recordErr := r.record(ctx, record, metadata.NodeStatusAuthError,
		provider.Identity{}, provider.Quota{}, time.Time{})
	// …
	return updated, err
}
```

**A failed health check is still recorded.** An unauthorised account is a
*state*, not a crash: the node exists, it is just not usable. The code writes
`NodeStatusAuthError` and then still returns the error so the caller knows. The
`time.Time{}` is a zero "not seen now" — a node that failed to answer was not
last-seen. Those zero-value sentinels-as-arguments are a recurring Go idiom:
pass the zero value to mean "leave this field alone".

`CheckAll` is the bounded fan-out:

```go
limit := r.checkConcurrency
if limit < 1 { limit = 1 }
sem := make(chan struct{}, limit)

var wg sync.WaitGroup
for i, record := range records {
	wg.Add(1)
	go func(i int, nodeID string) {
		defer wg.Done()
		sem <- struct{}{}
		defer func() { <-sem }()
		updated, checkErr := r.Check(ctx, nodeID)
		results[i] = updated
		errs[i] = checkErr
	}(i, record.ID)
}
wg.Wait()
```

Four lessons in fifteen lines: results are written by **index**, not appended,
so the output order matches the input order regardless of completion order; the
semaphore bounds concurrency; `defer`s are registered before the blocking send;
and the error is collected per-index so a single failure does not cancel the
others. Then the results are folded into a single `errors.Join(failures...)`, so
the caller gets "3 of 10 nodes failed" *and* can still `errors.Is` each
individual failure. The `checkConcurrency` default of 8 exists so that checking
1000 nodes does not open 1000 OAuth sessions at once.

### 4.9 `internal/chunker/chunker.go` — streaming and buffer discipline

Teaches: `io.Reader` / `io.ReadFull`, a reused buffer, an iterator protocol,
`io.ReadCloser` as a return type, defensive plan validation.

**`Next` and the reused buffer.** This is the crux:

```go
func (s *Splitter) Next(r io.Reader) (Chunk, error) {
	n, err := io.ReadFull(r, s.buf)

	switch {
	case errors.Is(err, io.EOF) && n == 0:
		return Chunk{}, io.EOF
	case err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF):
		return Chunk{}, fmt.Errorf("chunker: read chunk %d: %w", s.index, err)
	}

	digest := sha256.Sum256(s.buf[:n])
	chunk := Chunk{
		Index:  s.index,
		Size:   int64(n),
		SHA256: hex.EncodeToString(digest[:]),
		Data:   s.buf[:n],          // <-- aliases s.buf, valid only until the next Next
	}
	s.index++
	return chunk, nil
}
```

The splitter allocates one buffer at construction and reuses it forever. The
returned `Chunk.Data` is a *view* into that buffer, valid only until the next
call. That is what makes it possible to split a file larger than memory — memory
use is `chunkSize`, not `fileSize` — and it is why the type carries the hash
rather than expecting the caller to hash the slice later: after the next `Next`,
the bytes are gone.

`io.ReadFull` is the function that makes "read exactly chunkSize bytes unless EOF"
a one-liner. Plain `r.Read` returns whatever it feels like, which is a different
function with a different contract.

**`Joiner` is the download side, and it is deliberately paranoid:**

```go
for i, d := range sorted {
	if d.Size < 0 { return nil, fmt.Errorf("chunker: chunk %d has a negative size", d.Index) }
	if i > 0 && d.Index == sorted[i-1].Index {
		return nil, fmt.Errorf("chunker: chunk %d appears twice", d.Index)
	}
	if i > 0 && d.Index != sorted[i-1].Index+1 {
		return nil, fmt.Errorf("chunker: chunk %d is missing; the plan is not contiguous", d.Index)
	}
}
```

A duplicate or a gap is refused outright rather than assembled. The comment in
`docs/architecture.md` says why:

> A missing chunk is precisely the situation recovery exists for, and a silently
> shortened file is indistinguishable from a successful download until it is too
> late.

That is a design principle you should apply everywhere: **when a data-integrity
violation is possible, fail loudly.** A short file is the worst possible outcome
for a storage system, because the user finds out months later.

`Joiner.Read` is a `for` loop that satisfies `io.Reader` by draining
`j.pending` first, then opening the next chunk. It is a "pull" iterator: the
caller (`http.ResponseWriter`, via the download handler) drives it, and the
joiner only ever holds one chunk in memory at a time. That is why the download
path does not need a temp file either.

Note the insertion sort in `NewJoiner` (`for i := 1; i < len(sorted); i++ { … }`).
It is O(n²) and that is correct: `n` is the number of chunks in one file, the
input is *nearly* sorted (it comes from an `ORDER BY`), and a correct
short-and-obvious sort beats an import. This is a legitimate engineering
trade-off, and reading the comment-free code and deciding "that's fine" is a
skill worth building.

### 4.10 `internal/store/` — the engine

`store.go`, `write.go`, `download.go`, `recover.go`, `session.go`, `stripe.go`.
Teaches: streaming pipelines, rollback, transactions, and a hash.Hash carried
across a loop.

**The upload pipeline** in `store.go:114`:

```go
func (s *Store) Upload(ctx context.Context, in UploadInput) (metadata.File, error) {
	pool, err := s.meta.GetPool(ctx, in.PoolID)                    // 1. load the pool
	// …
	codec, err := ec.New(ec.Params{Data: pool.DataChunks, Parity: pool.ParityChunks})
	splitter, err := chunker.NewSplitter(pool.ChunkSize)

	file := metadata.File{                                          // 2. write the row FIRST
		ID: s.newID(), PoolID: pool.ID, Name: in.Name,
		ChunkSize: pool.ChunkSize, DataChunks: pool.DataChunks, ParityChunks: pool.ParityChunks,
		Status: metadata.FileStatusUploading, CreatedAt: s.now(),
	}
	file.UpdatedAt = file.CreatedAt
	if err := s.meta.CreateFile(ctx, file); err != nil { … }

	progress, err := s.uploadStripes(ctx, in, file, pool, params, codec, splitter)  // 3. stream
	if err != nil { return metadata.File{}, err }

	file.Size = progress.total                                       // 4. commit
	file.ContentHash = hex.EncodeToString(progress.digest.Sum(nil))
	file.Status = metadata.FileStatusCommitted
	file.UpdatedAt = s.now()
	if err := s.meta.UpdateFile(ctx, file); err != nil { … }

	return file, nil
}
```

**The row is written before the body is read.** Chunks reference the file, so
the file row must exist first. The consequence, recorded in the architecture
doc, is that an upload that never finishes leaves a row in `uploading` with no
content hash — and `metadata.File.Validate()` *forbids* that state from being
committed:

```go
case f.Status == FileStatusCommitted && f.ContentHash == "":
	return fmt.Errorf("%w: a committed file must have a content hash", ErrInvalid)
```

So an abandoned upload can never be mistaken for a complete one, and the
`sweep` endpoint reclaims it. That is a state machine enforced in the domain
type — one of the best things in the codebase to study.

**The streaming loop** is where the design pays off:

```go
for stripe := 0; ; stripe++ {
	clearAll(data)
	clearAll(parity)

	sizes = sizes[:0]
	filled := 0
	for filled < pool.DataChunks {
		chunk, err := splitter.Next(in.Source)      // pull K chunks
		if errors.Is(err, io.EOF) { break }
		copy(data[filled], chunk.Data)
		sizes = append(sizes, chunk.Size)
		progress.digest.Write(chunk.Data)           // hash as it streams past
		filled++
	}
	if filled == 0 { break }                        // end of file

	for range pool.DataChunks - filled { sizes = append(sizes, 0) }   // pad
	for range pool.ParityChunks { sizes = append(sizes, pool.ChunkSize) }

	shards = append(shards[:0], data...)
	shards = append(shards, parity...)
	if err := codec.Encode(shards); err != nil { … }                 // erasure-code

	if err := s.writeStripe(ctx, sess, in, file, pool, stripe, shards, sizes); err != nil { … }
	progress.stripes++

	for i := range pool.DataChunks { progress.total += sizes[i] }      // real bytes only

	file.Size = progress.total                                        // checkpoint
	if err := s.meta.UpdateFile(ctx, file); err != nil { … }
}
```

Note: no temp file anywhere. Stripe 0 is encoded and uploaded while the rest of
the body is still arriving. The size is accumulated from the *data* shard sizes
(`for i := range pool.DataChunks`), not from the padded total, so a 3 MiB file
reports 3 MiB even though it occupies 6 MiB of shards.

`progress.digest` is a `hash.Hash` — an incremental hasher, so the SHA-256 of
the whole file is computed in one pass without buffering. `crypto/sha256`'s
`Sum256` gives a one-shot hash; `sha256.New()` gives the streaming one. Learn
both; the streaming form is what you want anywhere data arrives in pieces.

**`writeStripe` shows concurrent fan-out with rollback:**

```go
results := make([]shardResult, len(plan))
runConcurrently(len(plan), s.concurr, func(i int) {
	// place shard i: derive key, upload to its node, record the result
})

written := make([]shardResult, 0, len(results))
var firstErr error
for _, r := range results {
	if r.err != nil {
		if firstErr == nil { firstErr = r.err }
		continue
	}
	written = append(written, r)
}
if firstErr != nil {
	_ = s.rollback(ctx, sess, written)      // undo the shards that did land
	return firstErr
}
```

`ShardConcurrency` (default 4) shards upload at once, results are collected by
index, and a partial failure **rolls back the successful uploads** so a failed
stripe does not leave orphaned shards on nodes. `rollback` collects its own
`errors.Join` and its result is deliberately discarded with `_ =` — a failed
rollback is logged by the provider layer, but it must not mask the original
error, which is the one that explains the failure.

Then, and only on full success, the chunk rows are written in one
`CreateChunks` call. Note the two-phase structure: *do the side effects, then
record them, then roll back the side effects if recording fails.* That is the
correct order — if you record first and the upload then fails, you have a
`chunks` row pointing at an object that does not exist.

**`session`** wraps node client acquisition so the stripe loop does not
re-resolve clients. **`recover.go`** and **`download.go`** are the mirror images:
download re-decodes a stripe with `codec.Reconstruct` and re-joins with
`chunker.NewJoiner`; recover uses `ec.Codec` to rebuild missing shards from the
survivors and re-uploads them. Read `download.go` after `write.go` — the
symmetry is instructive, and the `Provider` interface they share
(`internal/provider/provider.go`) is the seam.

### 4.11 `internal/placement/placement.go` — a pure function

Teaches: a decision as a value, and the value of pure functions.

`placement.Plan(Request{Shards, Nodes}) (Assignment, error)` takes the shards
that need a home and the nodes available, and returns which node gets which
shard. No I/O, no clock, no store — a pure function of its input. It is
therefore trivially testable, and `placement_test.go` tests it exhaustively.

The constraint it enforces comes from erasure coding: **at most one shard per
node per stripe.** If two shards of the same stripe landed on the same node, a
failure of that node would take out two of the K data shards, and the pool would
silently lose redundancy. That single rule is the whole reason this package
exists, and it is why `ErrNoUsableNodes` exists:

```go
return metadata.File{}, fmt.Errorf("%w: %w", ErrNoUsableNodes, err)
```

A pool with fewer healthy nodes than `K+M` shards simply cannot accept an
upload, and the error says so plainly instead of failing deep inside a
provider.

### 4.12 `internal/db/` — connection and migrations

`db.Open` applies the pragmas that make SQLite behave in a server:

- `_pragma=busy_timeout(…)` — how long to wait for a write lock instead of
  failing.
- `MaxOpenConns: 1` — one connection. Writers serialise anyway, and a second
  connection converts a brief lock wait into a hard failure. Documented in the
  architecture doc; you will see it in `config.Defaults()`.

`migrate` embeds the SQL files and applies them in order:

```go
//go:embed migrations/*.sql
var files embed.FS
```

`//go:embed` compiles files into the binary — no migration directory to ship,
no path to get wrong in a container. The migrator is ~100 lines and hand-written
on purpose; the architecture doc argues a library would add a dependency and a
dialect to express something the project already controls.

There are three migrations, and reading them in order *is* the clearest
explanation of the data model:

- `0001_init.sql` — pools, nodes, files, chunks, pool_nodes.
- `0002_multi_stripe_files.sql` — adds `stripe_index` to the key. The doc
  explains why this rebuilt the table rather than adding a column: SQLite
  materialised the old `(file_id, chunk_index)` key as an implicit index that
  cannot be dropped. **That is the kind of detail worth internalising** —
  SQLite's `WITHOUT ROWID` and implicit-index behaviour are real constraints on
  how you can evolve a schema.
- `0003_encryption.sql` — encryption bookkeeping.

### 4.13 `internal/gdrive/`, `internal/provider/localfs/`, `internal/factory/`

Two implementations of one interface, plus the thing that builds the right one.

`provider.StorageNode` is the seven-method contract (`Put`, `Get`, `Delete`,
`List`, `Identity`, `Quota`, …). `localfs` implements it against a directory
whose path is **derived from the node id**, never supplied by a client — the
architecture doc notes the registration API has no path field "which is what
stops the node routes from becoming a remote file browser". That is a security
boundary expressed as an absent field, which is the strongest kind.

`factory.New(factory.Options{…})` returns a `node.Factory`. Above it, nothing
knows how a provider authenticates. Two production choices, both documented:

- **Tokens are encrypted at rest with a key that has no default.** An unset key
  disables the provider rather than falling back to a constant, because a
  defaulted key would be the same everywhere and would protect nothing.
- **One token file per node id, not per account.** Keying by account would let
  two node records share a credential, so detaching one would break the other.

### 4.14 `internal/fileapi/` and `internal/api/pools.go`, `nodes.go`

A handler, to read as a template. `internal/api/pools.go` `handleCreatePool` is
the canonical shape:

```go
func (s *Server) handleCreatePool(w http.ResponseWriter, r *http.Request) {
	var req createPoolRequest
	if err := decodeJSON(w, r, &req); err != nil {
		s.writeError(w, r, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}

	created, err := s.pools.Create(r.Context(), pool.CreateInput{
		Name: req.Name, DataChunks: req.DataChunks, ParityChunks: req.ParityChunks, ChunkSize: req.ChunkSize,
	})
	if err != nil {
		s.writeServiceError(w, r, err)      // <-- the one switch
		return
	}

	w.Header().Set("Location", "/api/pools/"+created.ID)
	s.writeJSON(w, r, http.StatusCreated, poolResponse(created))
}
```

Six steps, always the same: decode → translate the DTO into a service input →
call one service method → on error, `writeServiceError` and return → set
headers → write JSON. **There is no business logic in a handler.** The rules live
in `pool.Manager` and `metadata.Validate`, so a second entry point (a CLI, a
queue consumer) would get the same guarantees. That is the entire argument for
the layering in `docs/architecture.md`, expressed in one function.

Note the two DTO types: `createPoolRequest` (what JSON decodes into, with tags)
and `poolResponse` (what JSON encodes to). They are different types, and that
is deliberate — a request DTO never has an `ID` field a client could set, and a
response DTO never has a field that would leak an internal value. A separate
`xRequest` / `xResponse` pair per endpoint is a good habit to copy.

`fileapi/service.go` is the file-level service interface, and it is the seam
between HTTP and the storage engine — nine methods, all taking `ctx` first, all
returning `error` last. `io.Reader` in, `io.ReadCloser` out: the interface never
assumes the source is an HTTP body or that the destination is an HTTP response.

---

## Part 5 — The storage engine explained

This part is the domain, not the language. Read `docs/architecture.md` first;
this is the condensed version with the arithmetic spelled out.

### Stripes

A **pool** has `K` data chunks and `M` parity chunks per stripe. A **stripe** is
`K` data shards plus `M` parity shards, so `K+M` shards total. A **file** is a
*sequence* of stripes.

With Reed-Solomon, any `K` of the `K+M` shards reconstruct the original. You can
lose up to `M` shards per stripe and still read the file. `K=4, M=2` means: six
nodes, lose any two.

### Why stripes and not one shard-set per file

The first version had one stripe per file, and the schema keyed chunks on
`(file_id, chunk_index)` with no stripe index. Consequence: a file could hold at
most `K+M` shards, so the largest file a pool could accept was `K * chunkSize`.
At 1 MiB chunks with K=4, uploads capped at 4 MiB. "A distributed drive that
cannot hold a film is not a drive."

The alternative — deriving chunk size from file size — was rejected because the
erasure coder's working set is `(K+M) * chunkSize`. Making chunk size a function
of file size makes *memory* a function of file size too: a 4 GiB file would want
1 GiB shards and several GiB resident, and the cap would move silently, mid-upload,
to wherever the host ran out of memory.

Multi-stripe keeps the working set at `(K+M) * chunkSize` regardless of file
size. The file size is bounded by disk, not by arithmetic.

**The cost is padding.** A file is padded to a whole number of stripes, so a
3 MiB file with 1 MiB shards costs 6 MiB. The waste is bounded by `K * chunkSize`
and does not grow with the file. This is why the default `chunkSize` is 1 MiB
rather than 8 MiB — with 8 MiB shards that same 3 MiB file would cost 48 MiB,
because the *whole stripe* is padded. Operators with few, large files can raise
it toward `MaxChunkSize` and pay more memory per stripe for fewer objects per
file.

### The layout, computed three times

`chunker.Plan(total, chunkSize, k)` computes how many chunks, how many stripes,
and which chunks are short. The upload path uses it, and **the download path
recomputes it from the same three numbers the database recorded.** Both must
agree with the splitter, and a property test sweeps the size and K boundaries
asserting exactly that.

A layout that disagreed with the splitter would upload cleanly and download
corrupt — the exact failure `chunker` exists to make impossible. When you read
`internal/chunker/layout_test.go`, you are reading a property test: it generates
inputs across boundaries (exactly one chunk, one byte over, exactly one stripe,
K-1, K, K+1) and asserts the invariant holds. That is a technique worth copying
for any arithmetic with edge cases.

### An empty file has no stripes

It has nothing to encode and nothing to protect. Inventing a stripe of empty
shards would put a degenerate case through the erasure coder for no gain. This
does not conflict with the schema's `data_chunks > 0`, which constrains K and
never the shard count.

### Encryption

Server-side, per-file key, applied after chunking and before shards are placed.
A node stores ciphertext it cannot read. The chunker deals in plaintext and
needs no per-chunk nonce, which keeps it independent of the crypto choice.

The honest characterisation, from the architecture doc: **a node is a blind
store, not an untrusted one.** It still learns the shard sizes, and it can delete
or corrupt data — it just cannot read it. Writing that sentence down is a good
exercise in precise threat modelling; most "encrypted at rest" claims are
weaker than this and should not be.

`crypto.DeriveKey(masterKey, fileID)` derives a per-file key from a master key
and the file id, so one master key covers every file and revoking a file does
not require rotating everything.

### Repair and scrub

- **Repair** finds a file with a missing or unreadable shard, decodes the
  surviving `K` shards of that stripe, reconstructs the missing one, and uploads
  it to a healthy node. This is the feature that justifies everything else.
- **Scrub** reads every shard and verifies it against its recorded SHA-256, so
  silent corruption (a provider bug, a bad sector) is *detected* before a user
  needs it. Repair fixes what you know is broken; scrub finds out what is.

Distinguishing the two is a genuinely good design lesson: **detection and repair
are different problems** and deserve different endpoints, different schedules,
and different alerts.

---

## Part 6 — Testing in Go

### The basics

```go
func TestDeleteRefusesAPoolThatStillHoldsFiles(t *testing.T) {
	store := newFakeStore()
	svc := NewManager(store, nil)

	created, err := svc.Create(t.Context(), validInput())
	if err != nil {
		t.Fatalf("Create() error = %v, want nil", err)
	}
	// ...
	err = svc.Delete(t.Context(), created.ID)
	if !errors.Is(err, ErrNotEmpty) {
		t.Errorf("Delete() error = %v, want it to wrap ErrNotEmpty", err)
	}
}
```

- The name is a **behaviour**, not a method name.
- `t.Fatalf` stops the test; `t.Errorf` records and continues.
- The message format is `func() = got, want want` — a Go convention that makes
  failures greppable.
- `t.Context()` (Go 1.24+) gives you a context that is cancelled when the test
  finishes. It replaces `context.Background()` in tests throughout this repo.
  It is the single best recent addition for Go test hygiene: a hung HTTP call in
  a test now fails instead of blocking forever.

### Table-driven tests

```go
tests := []struct {
	name   string
	mutate func(*CreateInput)
}{
	{name: "no name", mutate: func(i *CreateInput) { i.Name = "" }},
	{name: "zero data chunks", mutate: func(i *CreateInput) { i.DataChunks = 0 }},
	{name: "negative parity", mutate: func(i *CreateInput) { i.ParityChunks = -1 }},
}

for _, tt := range tests {
	t.Run(tt.name, func(t *testing.T) {
		input := validInput()
		tt.mutate(&input)
		// ...
	})
}
```

`manager_test.go:181`. The `mutate func(*T)` field is the trick that makes
validation tests readable: start from a known-good input, apply one change, and
assert. Compare with a version where each case is a full literal — 40 lines of
near-duplicate input that nobody can diff. When a new validation rule appears,
this table gets one new row and nothing else changes.

### What to test, and what not to

The repo's stated philosophy, from `docs/architecture.md`:

> A fake is used to reach states the real implementation will not produce on
> demand, such as a panic inside a handler; it is not used to check ordinary
> behaviour.

So: **use the real thing where you can.** The store tests use real SQLite
(`helpers_test.go`, `harness_test.go`), not a fake, so each layer's tests also
verify that the layers below agree. Use a fake to force a state you cannot
otherwise reach (a driver error, a panic, a quota of zero).

Follow that order. A test suite of fakes tests only the fakes.

### Property tests and boundary sweeps

`internal/chunker/layout_test.go` and `internal/store/multi_stripe_test.go` sweep
boundaries rather than enumerate cases:

```bash
go test -run TestPlan ./internal/chunker/
```

Read them for the technique: generate sizes around multiples of `chunkSize` and
around `K * chunkSize`, assert the invariant (plan matches splitter, stripe
count matches) for every one. When your code has arithmetic, boundary cases are
where the bugs live, and a sweep finds them faster than you can enumerate them.

### The race detector

```bash
make test-race
```

Non-negotiable in this repo, because ULID generation, the HTTP server, the node
registry cache, and shard upload fan-out are all concurrent. If you add a cache
or a counter or a map shared between goroutines, run with `-race` before you
commit.

### Coverage

```bash
make cover
```

Coverage is a *finder of untested code*, not a target. The interesting output is
`go tool cover -html=coverage.html` — click through it and find the branches
nobody touched. In this repo, that will point you at the error paths in
`download.go` and `recover.go`, which are exactly the paths that matter and are
the hardest to reach.

---

## Part 7 — Debugging and tooling

### The read-only Go toolchain

You already have everything you need:

```bash
go doc net/http.Handler         # documentation for a package
go doc -all internal/pool        # every exported symbol in a package
go doc -src internal/pool.Manager.Create   # the source of one function
```

`go doc` on this repo is a great way to learn: `go doc -all internal/metadata`
prints the whole domain model with its doc comments, and it is a better index of
the system than any diagram.

```bash
gofmt -l -s .        # files that are not formatted
go vet ./...         # static analysis
go build ./...       # compile everything
go test -run X -v ./...
```

### Reading an unfamiliar codebase in Go

The import graph is the fastest map, and it is one command:

```bash
go list -deps ./cmd/server        # every package the binary needs
go list -f '{{.ImportPath}} -> {{join .Imports " "}}' ./... | head -40
```

The second shows each package's direct imports, which is the layering diagram
in text form. If you want it visual:

```bash
go install golang.org/x/tools/cmd/go-mod-graph@latest   # then:
go mod graph
```

Or just read the directories top to bottom — the naming convention
(`api` → `pool` → `metadata` → `metadata/sqlite`) already encodes the dependency
direction.

### pprof

The stdlib server is one import away:

```go
import _ "net/http/pprof"
```

Add that blank import to a debug build and you get `/debug/pprof/` — CPU
profiles, heap profiles, goroutine dumps. `go tool pprof http://localhost:8080/debug/pprof/profile`
for 30 seconds of CPU. You do not need it to learn Go, but knowing it exists
removes a reason to be shy about performance questions later. The blank import
(`_`) is itself worth understanding: it says "import this for its side effects,
I don't reference its names."

### Logging during development

```bash
DD_LOG_FORMAT=text DD_LOG_LEVEL=debug go run ./cmd/server
```

`text` instead of `json` is for humans reading a terminal. Remember `Config.String()`
redacts `token_key` to a boolean — that is a feature, and a test guards it.

### Reading a stack trace

When a panic fires, the trace is bottom-up. Start at the deepest frame that is
in *your* code, not in `runtime` or the stdlib. The `recoverer` middleware logs
`debug.Stack()` with the request id, so:

```bash
DD_LOG_FORMAT=text go run ./cmd/server   # trigger the panic
# find the requestId in the log, then grep the request-scoped lines
```

Learn to read a Go trace and half of debugging becomes pattern-matching.

---

## Part 8 — Exercises

Ordered roughly by difficulty. The first five are the ones worth doing; the rest
are for when you want the project to be yours.

### Tier 1 — read and run

1. **Trace one request end to end.** Create a pool with `curl`, then use
   `DD_LOG_FORMAT=text` and follow the single request id through the logs. Find
   the `logRequest` line, the `pool: create` error path (try an invalid pool to
   see it), and the `files` row. Write down every function that ran, in order.

2. **Break a validation rule.** Create a pool with `chunkSize: 1`. Read the
   error message. Now find the exact line that produced it
   (`metadata.Pool.Validate`, `model.go:48`) and the exact line that turned it
   into HTTP 400 (`api.writeServiceError`, `api.go:250`). Confirm `make test`
   still passes — validation is not what broke.

3. **Read the ULID.** Take a pool id from the API response and decode it: the
   first 10 characters are a Crockford base32 timestamp. Write 20 lines of Go in
   `/tmp` using `time.Time` to print what second that id was minted. Then
   confirm `internal/id/id.go` produced it.

### Tier 2 — small changes

4. **Add a `DD_LOG_FORMAT=text` friendly dev default**, or just find the line
   that decides it. Then add a new `DD_` variable end to end: field in
   `StorageConfig`, `str(...)` call in `loadFrom`, validation in `validate()`,
   and a **redacted** entry in `String()`. Run `config_test.go`.

5. **Add `metadata.File.IsEmpty()`** and use it in `Upload` to short-circuit
   the stripe loop. Add the test. Note how little code it is — and that the
   existing `if filled == 0 { break }` already handles the general case, so your
   change is a readability improvement, not a bug fix. Recognising that is the
   lesson.

6. **Add a `/api/stats` endpoint** returning pool count, node count, and file
   count. Add it to `api.Config` as a new narrow interface (three methods, not
   the whole `Store`) so you can see dependency injection *narrowing* happen in
   practice.

7. **Write a test that proves `PublicMessage` never leaks a driver string.**
   Feed it a fake error containing a path and a token, assert the output has
   neither. This is a security test, and writing it will teach you why
   `default:` logs and returns a generic message.

### Tier 3 — real features

8. **Delete a file.** Follow `fileapi` and `store` for the delete path, then
   implement `DELETE /api/pools/{poolID}/files/{fileID}`: delete every chunk's
   remote object, then the chunk rows, then the file. Use the same
   `session`-based rollback discipline as `writeStripe`. Add it to the API table
   in the README.

9. **A `--check` subcommand.** Add `cmd/check/main.go` that opens the database,
   runs migrations, counts pools/nodes/files, and pings every node. You will
   learn `flag`, `os.Exit` codes, and how `main` is supposed to stay thin.

10. **Wire the localfs provider and do a real upload.** Set
    `DD_STORAGE_LOCAL_NODE_ROOT=./data/nodes`, register four local nodes, attach
    them to a `K=2, M=1` pool, upload a file, and read it back. Then `rm` one
    node's directory, run the repair endpoint, and read the file again. **Do
    this once.** Watching a file survive the deletion of one of its three copies
    is the moment this project stops being an abstraction.

11. **Shard-aware `placement.Plan`.** Right now it balances, and rejects when
    there are not enough nodes. Add a *stickiness* preference: keep a stripe's
    shards on the same nodes as the previous stripe where capacity allows, so
    one node going offline degrades consistently rather than removing different
    shards from different stripes. You will have to thread the file's existing
    chunk rows into `Request`. The interesting part is the change to the
    `Plan` contract, not the algorithm.

### Tier 4 — go deep

12. **A property test for `summarise`.** Assert that for any node set,
    `LogicalCapacity * (K+M) <= sum of available` and that `Usable` iff
    `len(nodes) >= K+M`. This is the kind of invariant that catches an
    off-by-one in capacity planning before an operator does.

13. **A `metadata.Store` backed by Postgres.** Implement the 24-method interface
    against `pgx`, then change one line in `internal/app`. The architecture doc
    promises this is a driver swap. Actually doing it is how you find out whether
    the promise was true — and reading `WithTx` closely is the crux, because
    that callback signature is what makes the swap possible.

14. **Bounded concurrency in `CheckAll` under load.** Add a metric for
    in-flight checks, run `CheckAll` against 500 fake nodes, and confirm with
    `-race` and a `pprof` goroutine dump that the semaphore holds at 8. Then
    read the `sync` package docs on memory ordering and explain why the cache
    check in `Client` must be inside the lock.

---

## Part 9 — Where to go next

### The official material

- **[The Go Tour](https://go.dev/tour/)** — 45 minutes, interactive, and it is
  genuinely the fastest way to close the syntax gaps. Do it if Part 1 felt
  slow.
- **[Effective Go](https://go.dev/doc/effective_go)** — the style document. Read
  it *now that* you have context; it will not land otherwise.
- **[Go by Example](https://gobyexample.com)** — dense, skimmable examples.
- **[The Go Blog](https://go.dev/blog/)** — especially the posts on errors,
  slices, and context.
- **[pkg.go.dev](https://pkg.go.dev)** — the documentation for every library,
  including the three this project uses.

### This project's own docs

| File | What it teaches |
| --- | --- |
| [`docs/architecture.md`](architecture.md) | *Why* the layers are where they are, and what each decision cost. The best writing in the repo. |
| [`docs/api.md`](api.md) | The HTTP surface, request and response shapes, error codes. |
| [`docs/configuration.md`](configuration.md) | Every `DD_` variable and what it controls. |
| [`docs/build-plan.md`](build-plan.md) | The phases, and what the project intends to become. |

Read `architecture.md` a second time *after* this document. It will make more
sense once you can read the code it refers to.

### The three libraries this project uses

Only three, and each is worth reading the source of:

- **`github.com/go-chi/chi/v5`** — the router. `chi.Mux` and the `Route`/`Use`
  pattern. Small enough to read in an afternoon.
- **`github.com/google/uuid`** — request ids. The only thing this project uses
  it for, and it is the right tool.
- **`github.com/oklog/ulid/v2`** — sortable ids. Read `New`, `Timestamp`, and
  `Monotonic`, and you will understand Part 3's identifier section completely.

The erasure coder is `github.com/klauspost/reedsolomon`, pulled in indirectly.
Read its `Encode` / `Reconstruct` doc comments — they are the clearest statement
of what "erasure coding" means that you will find.

### Topics to learn next, in the order this project would need them

1. **Interfaces and generics in anger.** Write a small generic container (a
   typed set, a queue) and see where generics stop helping.
2. **`sync/atomic` and `sync.Pool`.** Needed for per-shard counters and buffer
   reuse at higher throughput. The `clearAll` pattern in `store.go` is the
   hand-rolled version of what `sync.Pool` does for you.
3. **Structured concurrency.** `context` is the foundation;
   `errgroup` (in `golang.org/x/sync`) is the ergonomic layer above it, and it
   is the natural replacement for the hand-rolled semaphore in `CheckAll`.
4. **Profiling.** CPU, heap, block, and mutex profiles. Start with a goroutine
   dump from `/debug/pprof/goroutine` during a slow upload.
5. **`net/http` internals.** Why `ReadHeaderTimeout` exists and is separate from
   `ReadTimeout` (slowloris), and why `WriteTimeout: 0` is correct for streaming
   downloads but wrong for JSON endpoints. The config in this repo makes that
   trade-off explicitly, and understanding *why* is a real lesson.
6. **Database internals.** B-trees, WAL, MVCC, and how SQLite's single-writer
   model produced the `MaxOpenConns: 1` decision.

### A note on how to read Go long-term

Go rewards precision more than cleverness. The style is deliberately boring:
explicit conversions, wrapped errors with a single well-chosen `%w`, interfaces
that are small, structs that are copied rather than mutated, and comments that
explain the *why*.

The habit to build is **reading the error chain**. Most Go bugs are not found by
stepping through code; they are found by noticing that a function returned
`ErrNotFound` where it should have returned `ErrInvalid`, and following the
switch that would have translated it. When you are stuck, add a print in the
error path, not the happy path.

---

## Appendix — Command reference

```bash
# build & run
go build ./...                     # compile everything
go run ./cmd/server                # run the server
make run                           # same, via the Makefile
make build                         # binary into ./bin
make help                          # every target

# run the service and talk to it
DD_LOG_FORMAT=text go run ./cmd/server
curl -s localhost:8080/health
curl -s -X POST localhost:8080/api/pools -H 'Content-Type: application/json' \
  -d '{"name":"primary","dataChunks":4,"parityChunks":2,"chunkSize":8388608}'
curl -s localhost:8080/api/pools
curl -s localhost:8080/api/pools/<id>/capacity

# tests
go test ./...                      # all
go test -race ./...                # with the race detector
go test -v ./internal/pool/        # verbose, one package
go test -run TestCreate ./internal/pool/
go test -cover ./...               # coverage
make check                         # fmt-check + vet + test — the pre-commit gate
make test-race
make cover

# tooling
gofmt -l -s .                      # unformatted files
gofmt -w -s .                      # format them
go vet ./...
go doc -all internal/pool          # package docs
go doc -src internal/metadata.File.Stripes
go list -f '{{.ImportPath}} -> {{join .Imports " "}}' ./...   # import graph
go mod tidy                        # sync go.mod / go.sum
make lint                          # golangci-lint, if installed
```

### Where the Go ideas live, in one table

| Go idea | Best example in this repo |
| --- | --- |
| Packages and `internal/` | every import in the repo |
| Named string types | `metadata.NodeStatus`, `metadata.Provider`, `metadata.FileStatus` |
| Grouped constants | `metadata/model.go:8` (chunk sizes, shard limits) |
| Value vs pointer receivers | `Pool.Validate` (value) vs `Registry.Client` (pointer) |
| Constructor with validation | `api.New` (`api.go:57`) |
| Functional options | `node.Options`, `store.Options`, `api.Config` |
| Injected clock | `now func() time.Time` in `pool.Manager`, `node.Registry` |
| Injected environment | `config.loadFrom(lookupFunc)` |
| Small consumer-owned interfaces | `pool.Store`, `api.Pinger` |
| Compile-time assertion | `var _ Service = (*Manager)(nil)` |
| One-method interface from a func | `chunker.SourceFunc` |
| Sentinel errors + `%w` | `metadata.ErrInvalid` in every `Validate` |
| `errors.Is` / `errors.As` / `errors.Join` | `api.writeServiceError`, `config.loadFrom` |
| Redacting secrets in logs | `config.Config.String()` |
| Slices and buffer reuse | `sizes[:0]`, `shards[:0]`, `clearAll` in `store.go` |
| Blank identifier | `_ context.Context` in every fake |
| Goroutines + channel | `app.Run` and `api.ListenAndServe` |
| `sync.Mutex`, `WaitGroup` | `node.Registry` cache and `CheckAll` |
| Semaphore as a concurrency bound | `sem := make(chan struct{}, limit)` |
| `context` cancellation | `signal.NotifyContext` in `main.go` |
| `context.WithValue` + unexported key | `requestIDKey{}` in `api/middleware.go` |
| `http.Handler` middleware | `recoverer`, `requestID`, `realIP`, `logRequest` |
| Embed-and-shadow a writer | `statusRecorder` in `api/middleware.go` |
| `io.Reader` / `io.ReadCloser` | `chunker`, `fileapi.Service` |
| Incremental hashing | `progress.digest` in `store.Upload` |
| Table-driven tests | `pool/manager_test.go:181` |
| Real deps over fakes | `metadata/sqlite` tests |
| Property / boundary tests | `chunker/layout_test.go` |
