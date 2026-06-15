package delta_test

import (
	"testing"

	delta "github.com/VishalDalwadi/delta-go"
)

// ---- Validation at construction ---------------------------------------------

func TestNewPatch_Operations_InvalidOpForSlice(t *testing.T) {
	// $set is a map op — invalid on a slice field
	_, err := delta.NewPatch[User](
		[]byte(`{"groups":{"$set":{"key":"val"}}}`),
		delta.WithOperations(),
	)
	assertErrorContains(t, err, "$set")
	assertErrorContains(t, err, "groups")
}

func TestNewPatch_Operations_InvalidOpForMap(t *testing.T) {
	// $add is a slice op — invalid on a map field
	_, err := delta.NewPatch[User](
		[]byte(`{"tags":{"$add":["x"]}}`),
		delta.WithOperations(),
	)
	assertErrorContains(t, err, "$add")
	assertErrorContains(t, err, "tags")
}

func TestNewPatch_Operations_InvalidOpForScalar(t *testing.T) {
	// operations on a scalar field
	_, err := delta.NewPatch[User](
		[]byte(`{"age":{"$add":[1]}}`),
		delta.WithOperations(),
	)
	assertErrorContains(t, err, "age")
}

func TestNewPatch_Operations_ValidOpsPass(t *testing.T) {
	_, err := delta.NewPatch[User](
		[]byte(`{"tags":{"$set":{"k":"v"}},"groups":{"$add":["x"]}}`),
		delta.WithOperations(),
	)
	assertNoError(t, err)
}

// ---- Map: $set --------------------------------------------------------------

func TestOperations_Map_Set(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"$set":{"env":"prod"}}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Tags["role"], "strategist") // untouched
	assertEqual(t, result.Object.Tags["city"], "las-vegas")  // untouched
	assertEqual(t, result.Object.Tags["env"], "prod")        // added
}

func TestOperations_Map_Set_OverwritesKey(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"$set":{"role":"driver"}}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Tags["role"], "driver")
	assertEqual(t, result.Object.Tags["city"], "las-vegas")
}

// ---- Map: $merge ------------------------------------------------------------

func TestOperations_Map_Merge(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"$merge":{"env":"prod","tier":"gold"}}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Tags["role"], "strategist")
	assertEqual(t, result.Object.Tags["city"], "las-vegas")
	assertEqual(t, result.Object.Tags["env"], "prod")
	assertEqual(t, result.Object.Tags["tier"], "gold")
}

// ---- Map: $unset ------------------------------------------------------------

func TestOperations_Map_Unset(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"$unset":["city"]}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	if _, ok := result.Object.Tags["city"]; ok {
		t.Error("city key should have been removed")
	}
	assertEqual(t, result.Object.Tags["role"], "strategist")
}

// ---- Map: $clear ------------------------------------------------------------

func TestOperations_Map_Clear(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"$clear":true}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, len(result.Object.Tags), 0)
}

func TestOperations_Map_Clear_TakesPriority(t *testing.T) {
	u := defaultUser()
	// $clear should wipe even if $set is also present
	p := mustNewPatch[User](t, `{"tags":{"$clear":true,"$set":{"env":"prod"}}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, len(result.Object.Tags), 0)
}

// ---- Map: plain replace with operations enabled -----------------------------

func TestOperations_Map_PlainReplace_NoOpKeys(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"only":"this"}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Tags, map[string]string{"only": "this"})
}

// ---- Slice: $add ------------------------------------------------------------

func TestOperations_Slice_Add(t *testing.T) {
	u := defaultUser() // groups: ["crew","planning"]
	p := mustNewPatch[User](t, `{"groups":{"$add":["lookout"]}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, containsStr(result.Object.Groups, "crew"), true)
	assertEqual(t, containsStr(result.Object.Groups, "planning"), true)
	assertEqual(t, containsStr(result.Object.Groups, "lookout"), true)
}

func TestOperations_Slice_Add_AllowsDuplicates(t *testing.T) {
	u := defaultUser() // groups: ["crew","planning"]
	p := mustNewPatch[User](t, `{"groups":{"$add":["crew"]}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	count := 0
	for _, g := range result.Object.Groups {
		if g == "crew" {
			count++
		}
	}
	if count != 2 {
		t.Errorf("$add should allow duplicates, expected 'crew' twice, got %d", count)
	}
}

// ---- Slice: $merge ----------------------------------------------------------

func TestOperations_Slice_Merge_Deduplicates(t *testing.T) {
	u := defaultUser() // groups: ["crew","planning"]
	p := mustNewPatch[User](t, `{"groups":{"$merge":["crew","lookout"]}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	count := 0
	for _, g := range result.Object.Groups {
		if g == "crew" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("$merge should deduplicate, expected 'crew' once, got %d", count)
	}
	assertEqual(t, containsStr(result.Object.Groups, "lookout"), true)
}

// ---- Slice: $remove ---------------------------------------------------------

func TestOperations_Slice_Remove(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"groups":{"$remove":["planning"]}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, containsStr(result.Object.Groups, "crew"), true)
	assertEqual(t, containsStr(result.Object.Groups, "planning"), false)
}

// ---- Slice: $clear ----------------------------------------------------------

func TestOperations_Slice_Clear(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"groups":{"$clear":true}}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, len(result.Object.Groups), 0)
}

// ---- Slice: plain replace with operations enabled ---------------------------

func TestOperations_Slice_PlainReplace_NoOpKeys(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"groups":["solo"]}`, delta.WithOperations())

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Groups, []string{"solo"})
}

// ---- Operations disabled (default) ------------------------------------------

func TestOperations_Disabled_OpObjectErrors(t *testing.T) {
	u := defaultUser()
	// Without WithOperations, an object sent to a slice field fails to unmarshal
	p := mustNewPatch[User](t, `{"groups":{"$add":["x"]}}`)

	_, err := p.Apply(&u)
	assertError(t, err)
}

// ---- helpers ----------------------------------------------------------------

func containsStr(slice []string, val string) bool {
	for _, s := range slice {
		if s == val {
			return true
		}
	}
	return false
}
