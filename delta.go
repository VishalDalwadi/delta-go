// Package delta provides a generic, reflection-based HTTP PATCH engine for Go structs.
//
// It supports partial updates (key present = update, key absent = leave, null = reset),
// field include/exclude lists, deep cloning with pointer identity on the original,
// change tracking, diffing, and opt-in operation wrappers for fine-grained
// map and slice control.
package delta

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// ---- Types ------------------------------------------------------------------

// Patch is the entry point for applying a PATCH payload to a value of type T.
// Constructed via NewPatch or NewPatchFromReader.
type Patch[T any] struct {
	raw              map[string]json.RawMessage
	enableOperations bool
}

// ApplyResult is returned by Patch.Apply.
type ApplyResult[T any] struct {
	// Original is the same pointer passed to Apply — never mutated.
	Original *T
	// Object is a freshly allocated deep-clone of Original with changes applied.
	Object *T
	// UpdatedFields lists json tag names of fields whose value actually changed.
	UpdatedFields []string
}

// FieldDiff holds the old and new value of a single changed field.
type FieldDiff struct {
	Field    string
	OldValue any
	NewValue any
}

// ---- Option functions -------------------------------------------------------

type options struct {
	includeFields []string
	excludeFields []string
}

// ApplyOption configures a single Apply call.
type ApplyOption func(*options)

// IncludeFields restricts the patch to only these fields (by json tag name).
// Combined with ExcludeFields: effective = include ∩ complement(exclude).
func IncludeFields(fields ...string) ApplyOption {
	return func(o *options) {
		o.includeFields = fields
	}
}

// ExcludeFields blocks these fields from being patched (by json tag name).
// Combined with IncludeFields: effective = include ∩ complement(exclude).
func ExcludeFields(fields ...string) ApplyOption {
	return func(o *options) {
		o.excludeFields = fields
	}
}

// PatchOption configures patch construction.
type PatchOption func(*patchConfig)

type patchConfig struct {
	enableOperations bool
}

// WithOperations enables $set / $unset / $merge / $clear for maps and
// $add / $remove / $merge / $clear for slices.
// When enabled, the patch is validated at construction time — invalid
// operations for a given field type return an error from NewPatch.
func WithOperations() PatchOption {
	return func(c *patchConfig) {
		c.enableOperations = true
	}
}

// ---- Constructors -----------------------------------------------------------

// NewPatch parses a JSON PATCH body and constructs a Patch[T].
// Returns an error if the body is not a valid JSON object, or if
// WithOperations is set and the payload contains invalid operation shapes.
func NewPatch[T any](data []byte, opts ...PatchOption) (*Patch[T], error) {
	cfg := &patchConfig{}
	for _, o := range opts {
		o(cfg)
	}

	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("delta: invalid patch body: %w", err)
	}

	p := &Patch[T]{raw: raw, enableOperations: cfg.enableOperations}

	if cfg.enableOperations {
		if err := p.validateOperations(); err != nil {
			return nil, err
		}
	}

	return p, nil
}

// NewPatchFromReader parses a JSON PATCH body from an io.Reader and constructs a Patch[T].
func NewPatchFromReader[T any](r io.Reader, opts ...PatchOption) (*Patch[T], error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("delta: failed to read patch body: %w", err)
	}
	return NewPatch[T](data, opts...)
}

// ---- Apply ------------------------------------------------------------------

// Apply deep-clones target, applies the patch, and returns the result.
// target is stored as Original (same pointer, never mutated).
// Object is a freshly allocated clone with changes applied.
func (p *Patch[T]) Apply(target *T, opts ...ApplyOption) (ApplyResult[T], error) {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	// Build effective field set
	effective := buildEffectiveFields(p.raw, o.includeFields, o.excludeFields)

	// Validate effective fields
	for key := range p.raw {
		if _, allowed := effective[key]; !allowed {
			return ApplyResult[T]{}, fmt.Errorf("delta: field %q is not patchable in this context", key)
		}
	}

	// Deep clone
	cloned, err := deepClone(target)
	if err != nil {
		return ApplyResult[T]{}, fmt.Errorf("delta: clone failed: %w", err)
	}

	updated, err := applyToStruct(
		reflect.ValueOf(target).Elem(),
		reflect.ValueOf(cloned).Elem(),
		p.raw,
		p.enableOperations,
	)
	if err != nil {
		return ApplyResult[T]{}, err
	}

	return ApplyResult[T]{
		Original:      target,
		Object:        cloned,
		UpdatedFields: updated,
	}, nil
}

// ---- Diff -------------------------------------------------------------------

// Diff returns a flat list of old/new values for each field in UpdatedFields.
// Reflects into Original and Object — both must be non-nil.
func (r ApplyResult[T]) Diff() []FieldDiff {
	if r.Original == nil || r.Object == nil {
		return nil
	}

	origVal := reflect.ValueOf(r.Original).Elem()
	newVal := reflect.ValueOf(r.Object).Elem()
	rt := origVal.Type()

	fieldIndex := map[string]int{}
	for i := 0; i < rt.NumField(); i++ {
		tag := jsonFieldName(rt.Field(i))
		if tag != "" && tag != "-" {
			fieldIndex[tag] = i
		}
	}

	diffs := make([]FieldDiff, 0, len(r.UpdatedFields))
	for _, field := range r.UpdatedFields {
		idx, ok := fieldIndex[field]
		if !ok {
			continue
		}
		diffs = append(diffs, FieldDiff{
			Field:    field,
			OldValue: origVal.Field(idx).Interface(),
			NewValue: newVal.Field(idx).Interface(),
		})
	}

	return diffs
}

// ---- Internal ---------------------------------------------------------------

func applyToStruct(
	original reflect.Value,
	dst reflect.Value,
	raw map[string]json.RawMessage,
	enableOps bool,
) ([]string, error) {
	rt := dst.Type()
	var updated []string

	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		if !field.IsExported() {
			continue
		}

		jsonTag := jsonFieldName(field)
		if jsonTag == "" || jsonTag == "-" {
			continue
		}

		rawVal, present := raw[jsonTag]
		if !present {
			continue
		}

		dstField := dst.Field(i)
		origField := original.Field(i)

		if !dstField.CanSet() {
			return nil, fmt.Errorf("delta: field %q cannot be set", jsonTag)
		}

		if err := applyField(dstField, origField, jsonTag, rawVal, enableOps); err != nil {
			return nil, err
		}

		if !reflect.DeepEqual(origField.Interface(), dstField.Interface()) {
			updated = append(updated, jsonTag)
		}
	}

	return updated, nil
}

func applyField(
	dst reflect.Value,
	original reflect.Value,
	jsonTag string,
	rawVal json.RawMessage,
	enableOps bool,
) error {
	if isNull(rawVal) {
		dst.Set(reflect.Zero(dst.Type()))
		return nil
	}

	kind := dst.Kind()

	// Nested struct — recurse
	if kind == reflect.Struct {
		nestedRaw := map[string]json.RawMessage{}
		if err := json.Unmarshal(rawVal, &nestedRaw); err != nil {
			return unmarshalInto(dst, jsonTag, rawVal)
		}
		_, err := applyToStruct(original, dst, nestedRaw, enableOps)
		return err
	}

	// Pointer to struct — recurse after nil-safe init
	if kind == reflect.Pointer && dst.Type().Elem().Kind() == reflect.Struct {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		nestedRaw := map[string]json.RawMessage{}
		if err := json.Unmarshal(rawVal, &nestedRaw); err != nil {
			return unmarshalInto(dst, jsonTag, rawVal)
		}
		origElem := reflect.New(dst.Type().Elem()).Elem()
		if !original.IsNil() {
			origElem = original.Elem()
		}
		_, err := applyToStruct(origElem, dst.Elem(), nestedRaw, enableOps)
		return err
	}

	// Map
	if kind == reflect.Map {
		if enableOps && isOperationObject(rawVal) {
			return applyMapOperations(dst, jsonTag, rawVal)
		}
		return unmarshalInto(dst, jsonTag, rawVal)
	}

	// Slice
	if kind == reflect.Slice {
		if enableOps && isOperationObject(rawVal) {
			return applySliceOperations(dst, jsonTag, rawVal)
		}
		return unmarshalInto(dst, jsonTag, rawVal)
	}

	return unmarshalInto(dst, jsonTag, rawVal)
}

// buildEffectiveFields returns a set of allowed field names from the raw patch,
// applying include then exclude. If neither is set, all keys are allowed.
func buildEffectiveFields(
	raw map[string]json.RawMessage,
	include []string,
	exclude []string,
) map[string]struct{} {
	effective := map[string]struct{}{}

	if len(include) > 0 {
		for _, f := range include {
			effective[f] = struct{}{}
		}
	} else {
		for k := range raw {
			effective[k] = struct{}{}
		}
	}

	for _, f := range exclude {
		delete(effective, f)
	}

	return effective
}

func unmarshalInto(dst reflect.Value, jsonTag string, rawVal json.RawMessage) error {
	ptr := reflect.New(dst.Type())
	if err := json.Unmarshal(rawVal, ptr.Interface()); err != nil {
		return fmt.Errorf("delta: invalid value for field %q: %w", jsonTag, err)
	}
	dst.Set(ptr.Elem())
	return nil
}

func deepClone[T any](v *T) (*T, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var clone T
	if err := json.Unmarshal(b, &clone); err != nil {
		return nil, err
	}
	return &clone, nil
}

func jsonFieldName(f reflect.StructField) string {
	tag := f.Tag.Get("json")
	if tag == "" {
		return strings.ToLower(f.Name)
	}
	parts := strings.Split(tag, ",")
	return parts[0]
}

func isNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}
