package delta

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// Map operations
//
//	$set   — set a single key to a value
//	$unset — remove listed keys
//	$merge — merge an object in; adds new keys, updates existing ones
//	$clear — wipe the entire map
//
// Slice operations
//
//	$add    — append elements regardless of duplicates
//	$remove — remove matching elements
//	$merge  — append only if not already present (dedup)
//	$clear  — empty the slice

const (
	opMapSet   = "$set"
	opMapUnset = "$unset"
	opMapMerge = "$merge"
	opClear    = "$clear"

	opSliceAdd    = "$add"
	opSliceRemove = "$remove"
	opSliceMerge  = "$merge"
)

var mapOps = map[string]struct{}{
	opMapSet: {}, opMapUnset: {}, opMapMerge: {}, opClear: {},
}

var sliceOps = map[string]struct{}{
	opSliceAdd: {}, opSliceRemove: {}, opSliceMerge: {}, opClear: {},
}

// isOperationObject returns true if the raw value is a JSON object containing
// at least one recognised operation key.
func isOperationObject(raw json.RawMessage) bool {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return false
	}
	for k := range probe {
		if _, ok := mapOps[k]; ok {
			return true
		}
		if _, ok := sliceOps[k]; ok {
			return true
		}
	}
	return false
}

// validateOperations walks the raw patch against the struct type T and ensures
// that operation keys are only used on compatible field types (map or slice).
func (p *Patch[T]) validateOperations() error {
	var zero T
	rt := reflect.TypeOf(zero)

	// Build json-tag → field type index
	fieldTypes := map[string]reflect.Kind{}
	for i := 0; i < rt.NumField(); i++ {
		tag := jsonFieldName(rt.Field(i))
		if tag == "" || tag == "-" {
			continue
		}
		fieldTypes[tag] = rt.Field(i).Type.Kind()
	}

	for key, rawVal := range p.raw {
		if !isOperationObject(rawVal) {
			continue
		}

		kind, known := fieldTypes[key]
		if !known {
			// Unknown field — silently ignored as usual
			continue
		}

		var probe map[string]json.RawMessage
		_ = json.Unmarshal(rawVal, &probe)

		for op := range probe {
			switch kind {
			case reflect.Map, reflect.Struct:
				if _, ok := mapOps[op]; !ok {
					return fmt.Errorf("delta: operation %q is not valid for map/struct field %q (valid: $set, $unset, $merge, $clear)", op, key)
				}
			case reflect.Slice:
				if _, ok := sliceOps[op]; !ok {
					return fmt.Errorf("delta: operation %q is not valid for slice field %q (valid: $add, $remove, $merge, $clear)", op, key)
				}
			default:
				return fmt.Errorf("delta: field %q (kind %s) does not support operations", key, kind)
			}
		}
	}

	return nil
}

// ---- Map operations ---------------------------------------------------------

func applyMapOperations(dst reflect.Value, jsonTag string, rawVal json.RawMessage) error {
	var ops map[string]json.RawMessage
	if err := json.Unmarshal(rawVal, &ops); err != nil {
		return fmt.Errorf("delta: invalid operation object for field %q: %w", jsonTag, err)
	}

	// $clear — wipe and return, ignore other ops
	if _, ok := ops[opClear]; ok {
		dst.Set(reflect.Zero(dst.Type()))
		return nil
	}

	// Ensure map is initialised
	if dst.IsNil() {
		dst.Set(reflect.MakeMap(dst.Type()))
	}

	// $set — set a single key: {"$set": {"key": value}}
	if raw, ok := ops[opMapSet]; ok {
		var kv map[string]json.RawMessage
		if err := json.Unmarshal(raw, &kv); err != nil {
			return fmt.Errorf("delta: $set value for field %q must be an object: %w", jsonTag, err)
		}
		if err := mergeIntoMap(dst, jsonTag, kv); err != nil {
			return err
		}
	}

	// $merge — merge multiple keys: {"$merge": {"key1": v1, "key2": v2}}
	if raw, ok := ops[opMapMerge]; ok {
		var kv map[string]json.RawMessage
		if err := json.Unmarshal(raw, &kv); err != nil {
			return fmt.Errorf("delta: $merge value for field %q must be an object: %w", jsonTag, err)
		}
		if err := mergeIntoMap(dst, jsonTag, kv); err != nil {
			return err
		}
	}

	// $unset — remove keys: {"$unset": ["key1", "key2"]}
	if raw, ok := ops[opMapUnset]; ok {
		var keys []string
		if err := json.Unmarshal(raw, &keys); err != nil {
			return fmt.Errorf("delta: $unset value for field %q must be an array of strings: %w", jsonTag, err)
		}
		for _, k := range keys {
			dst.SetMapIndex(reflect.ValueOf(k), reflect.Value{})
		}
	}

	return nil
}

func mergeIntoMap(dst reflect.Value, jsonTag string, kv map[string]json.RawMessage) error {
	for k, v := range kv {
		elem := reflect.New(dst.Type().Elem())
		if err := json.Unmarshal(v, elem.Interface()); err != nil {
			return fmt.Errorf("delta: invalid value for key %q in field %q: %w", k, jsonTag, err)
		}
		dst.SetMapIndex(reflect.ValueOf(k), elem.Elem())
	}
	return nil
}

// ---- Slice operations -------------------------------------------------------

func applySliceOperations(dst reflect.Value, jsonTag string, rawVal json.RawMessage) error {
	var ops map[string]json.RawMessage
	if err := json.Unmarshal(rawVal, &ops); err != nil {
		return fmt.Errorf("delta: invalid operation object for field %q: %w", jsonTag, err)
	}

	// $clear — empty the slice and return
	if _, ok := ops[opClear]; ok {
		dst.Set(reflect.MakeSlice(dst.Type(), 0, 0))
		return nil
	}

	// $add — append regardless of duplicates
	if raw, ok := ops[opSliceAdd]; ok {
		elems := reflect.New(dst.Type())
		if err := json.Unmarshal(raw, elems.Interface()); err != nil {
			return fmt.Errorf("delta: invalid $add value for field %q: %w", jsonTag, err)
		}
		addSlice := elems.Elem()
		for i := 0; i < addSlice.Len(); i++ {
			dst.Set(reflect.Append(dst, addSlice.Index(i)))
		}
	}

	// $merge — append only if not already present
	if raw, ok := ops[opSliceMerge]; ok {
		elems := reflect.New(dst.Type())
		if err := json.Unmarshal(raw, elems.Interface()); err != nil {
			return fmt.Errorf("delta: invalid $merge value for field %q: %w", jsonTag, err)
		}
		existing := sliceToStringSet(dst)
		addSlice := elems.Elem()
		for i := 0; i < addSlice.Len(); i++ {
			key := fmt.Sprintf("%v", addSlice.Index(i).Interface())
			if _, dup := existing[key]; !dup {
				dst.Set(reflect.Append(dst, addSlice.Index(i)))
				existing[key] = struct{}{}
			}
		}
	}

	// $remove — remove matching elements
	if raw, ok := ops[opSliceRemove]; ok {
		elems := reflect.New(dst.Type())
		if err := json.Unmarshal(raw, elems.Interface()); err != nil {
			return fmt.Errorf("delta: invalid $remove value for field %q: %w", jsonTag, err)
		}
		toRemove := sliceToStringSet(elems.Elem())
		result := reflect.MakeSlice(dst.Type(), 0, dst.Len())
		for i := 0; i < dst.Len(); i++ {
			key := fmt.Sprintf("%v", dst.Index(i).Interface())
			if _, remove := toRemove[key]; !remove {
				result = reflect.Append(result, dst.Index(i))
			}
		}
		dst.Set(result)
	}

	return nil
}

func sliceToStringSet(s reflect.Value) map[string]struct{} {
	set := make(map[string]struct{}, s.Len())
	for i := 0; i < s.Len(); i++ {
		set[fmt.Sprintf("%v", s.Index(i).Interface())] = struct{}{}
	}
	return set
}
