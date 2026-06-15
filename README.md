# delta-go

A generic, reflection-based HTTP `PATCH` engine for Go structs.

```
go get github.com/VishalDalwadi/delta-go
```

---

## The contract

| Patch payload | Behaviour |
|---|---|
| Key present with a value | Field is updated |
| Key absent | Field is left as-is |
| Key present, value `null` | Field is reset to its zero value |

The original object is **never mutated**. `Apply` deep-clones it, applies changes to the clone, and returns both as pointers — `Original` is the same pointer you passed in, `Object` is a fresh allocation.

---

## Basic usage

```go
import delta "github.com/VishalDalwadi/delta-go"

// 1. Parse the PATCH body
p, err := delta.NewPatch[User](r.Body, /* opts */)
if err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
}

// Or from an io.Reader directly
p, err := delta.NewPatchFromReader[User](r.Body)

// 2. Fetch your existing object
user, err := db.GetUser(id)

// 3. Apply
result, err := p.Apply(&user)
if err != nil {
    http.Error(w, err.Error(), http.StatusBadRequest)
    return
}

// result.Original      — same pointer as &user, never mutated
// result.Object        — *User, patched clone, ready to persist
// result.UpdatedFields — json tag names of fields that actually changed
// result.Diff()        — []FieldDiff with old/new values per changed field
```

---

## Acting on changes

`UpdatedFields` lists only fields whose value actually changed (same value sent → not listed). `Diff()` gives you old and new side by side — computed lazily from `Original` and `Object`.

```go
result, err := p.Apply(&existing)

// Inspect what changed
for _, d := range result.Diff() {
    switch d.Field {
    case "email":
        sendVerificationEmail(d.OldValue.(string), d.NewValue.(string))
    case "groups":
        auditGroupChange(d.OldValue.([]string), d.NewValue.([]string))
    }
}

// Or just loop updated field names if you only need the new values
for _, field := range result.UpdatedFields {
    switch field {
    case "is_admin":
        notifySecurityTeam(result.Object)
    }
}

db.SaveUser(result.Object)
```

---

## Field restrictions

Restrict which fields may be patched at the call site.

```go
// Include — only these fields may be patched
result, err := p.Apply(&user, delta.IncludeFields("display_name", "email"))

// Exclude — block specific fields
result, err := p.Apply(&user, delta.ExcludeFields("id", "created_at"))

// Both — effective = include ∩ complement(exclude)
result, err := p.Apply(&user,
    delta.IncludeFields("email", "display_name", "groups"),
    delta.ExcludeFields("groups"),
)
// effective: email, display_name only
```

Any field in the patch that is not in the effective set returns an error. Unknown fields not present on the struct are silently ignored — this preserves backward compatibility across schema changes.

---

## Nested structs

Nested structs are patched with the same partial semantics, recursively. Only the keys sent inside the nested object are touched.

```json
{ "address": { "city": "Reno" } }
```

```go
// address.city → "Reno"
// address.street, address.zip → untouched
```

---

## Map and slice operations

By default, maps and slices are **full-replaced** when their key is present. Enable operations for finer control:

```go
p, err := delta.NewPatch[User](data, delta.WithOperations())
```

Operations are **validated at construction time** — sending a slice operation on a map field (or vice versa) returns an error.

### Map operations

```json
{ "tags": { "$set":   { "env": "prod" } } }
{ "tags": { "$merge": { "env": "prod", "tier": "gold" } } }
{ "tags": { "$unset": ["old_key"] } }
{ "tags": { "$clear": true } }
```

| Operation | Behaviour |
|---|---|
| `$set` | Set a single key (or a small number of keys) |
| `$merge` | Merge an object in — adds new keys, updates existing ones |
| `$unset` | Remove the listed keys |
| `$clear` | Wipe the entire map — takes priority over other ops |
| _(plain object)_ | Full replace |

### Slice operations

```json
{ "groups": { "$add":    ["admin"] } }
{ "groups": { "$merge":  ["admin"] } }
{ "groups": { "$remove": ["viewer"] } }
{ "groups": { "$clear":  true } }
```

| Operation | Behaviour |
|---|---|
| `$add` | Append elements — duplicates allowed |
| `$merge` | Append only if not already present (dedup) |
| `$remove` | Remove matching elements |
| `$clear` | Empty the slice — takes priority over other ops |
| _(plain array)_ | Full replace |

---

## API reference

### Constructors

```go
// From []byte
func NewPatch[T any](data []byte, opts ...PatchOption) (*Patch[T], error)

// From io.Reader
func NewPatchFromReader[T any](r io.Reader, opts ...PatchOption) (*Patch[T], error)
```

### PatchOption

```go
// Enable $set/$unset/$merge/$clear for maps and $add/$remove/$merge/$clear for slices.
// Validates operations at construction time.
func WithOperations() PatchOption
```

### Apply

```go
func (p *Patch[T]) Apply(target *T, opts ...ApplyOption) (ApplyResult[T], error)
```

### ApplyOption

```go
// Restrict patchable fields to this list.
func IncludeFields(fields ...string) ApplyOption

// Block these fields from being patched.
func ExcludeFields(fields ...string) ApplyOption
```

### ApplyResult

```go
type ApplyResult[T any] struct {
    Original      *T       // same pointer passed to Apply — never mutated
    Object        *T       // freshly allocated patched clone
    UpdatedFields []string // json tag names of fields that actually changed
}

// Diff returns old/new values for each field in UpdatedFields.
func (r ApplyResult[T]) Diff() []FieldDiff
```

### FieldDiff

```go
type FieldDiff struct {
    Field    string
    OldValue any
    NewValue any
}
```

---

## Design notes

- **No mutation** — original deep-cloned via JSON round-trip before any field is touched
- **Pointer identity** — `Original` is the same pointer you passed; `Object` is a new allocation
- **No-op detection** — fields only appear in `UpdatedFields` if the value genuinely changed
- **Silent unknown fields** — forward/backward compatible across API schema evolution
- **Early validation** — operation type mismatches caught at `NewPatch`, not at `Apply`
- **Operations opt-in** — ship with plain replace everywhere, enable per-endpoint as needed
- **Policy at the call site** — `IncludeFields`/`ExcludeFields` per handler, per role

---

## Requirements

Go 1.21+ (generics)

---

## License

MIT
