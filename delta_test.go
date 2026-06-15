package delta_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	delta "github.com/VishalDalwadi/delta-go"
)

// ---- helpers ----------------------------------------------------------------

func mustNewPatch[T any](t *testing.T, body string, opts ...delta.PatchOption) *delta.Patch[T] {
	t.Helper()
	p, err := delta.NewPatch[T]([]byte(body), opts...)
	if err != nil {
		t.Fatalf("NewPatch(%q): %v", body, err)
	}
	return p
}

func assertNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func assertError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error but got nil")
	}
}

func assertErrorContains(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q but got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Errorf("error %q does not contain %q", err.Error(), substr)
	}
}

func assertEqual(t *testing.T, got, want interface{}) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\ngot:  %#v\nwant: %#v", got, want)
	}
}

func assertUpdatedFields(t *testing.T, got []string, want ...string) {
	t.Helper()
	gotSorted := append([]string{}, got...)
	sort.Strings(gotSorted)
	sort.Strings(want)
	if !reflect.DeepEqual(gotSorted, want) {
		t.Errorf("UpdatedFields\ngot:  %v\nwant: %v", gotSorted, want)
	}
}

// ---- fixtures ---------------------------------------------------------------

type Address struct {
	Street string `json:"street"`
	City   string `json:"city"`
	Zip    string `json:"zip"`
}

type User struct {
	ID          string            `json:"id"`
	Username    string            `json:"username"`
	Email       string            `json:"email"`
	DisplayName string            `json:"display_name"`
	Age         int               `json:"age"`
	IsAdmin     bool              `json:"is_admin"`
	Groups      []string          `json:"groups"`
	Tags        map[string]string `json:"tags"`
	Address     Address           `json:"address"`
	Score       *float64          `json:"score"`
	unexported  string            //nolint:unused
}

func defaultUser() User {
	score := 9.5
	return User{
		ID:          "u1",
		Username:    "rusty",
		Email:       "rusty@ocean.com",
		DisplayName: "Rusty Ryan",
		Age:         35,
		IsAdmin:     false,
		Groups:      []string{"crew", "planning"},
		Tags:        map[string]string{"role": "strategist", "city": "las-vegas"},
		Address:     Address{Street: "3600 Las Vegas Blvd", City: "Las Vegas", Zip: "89109"},
		Score:       &score,
	}
}

// ---- NewPatch ---------------------------------------------------------------

func TestNewPatch_InvalidJSON(t *testing.T) {
	_, err := delta.NewPatch[User]([]byte(`not json`))
	assertError(t, err)
}

func TestNewPatch_EmptyBody(t *testing.T) {
	p := mustNewPatch[User](t, `{}`)
	result, err := p.Apply(&User{})
	assertNoError(t, err)
	assertEqual(t, len(result.UpdatedFields), 0)
}

func TestNewPatchFromReader(t *testing.T) {
	r := strings.NewReader(`{"email":"reader@ocean.com"}`)
	p, err := delta.NewPatchFromReader[User](r)
	assertNoError(t, err)

	u := defaultUser()
	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Email, "reader@ocean.com")
}

// ---- Basic Apply ------------------------------------------------------------

func TestApply_UpdateSingleField(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"new@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Email, "new@ocean.com")
	assertEqual(t, result.Object.Username, u.Username)
	assertUpdatedFields(t, result.UpdatedFields, "email")
}

func TestApply_UpdateMultipleFields(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"x@y.com","display_name":"Danny Ocean","age":40}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Email, "x@y.com")
	assertEqual(t, result.Object.DisplayName, "Danny Ocean")
	assertEqual(t, result.Object.Age, 40)
	assertUpdatedFields(t, result.UpdatedFields, "email", "display_name", "age")
}

func TestApply_AbsentFieldsUntouched(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"new@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Username, u.Username)
	assertEqual(t, result.Object.Age, u.Age)
	assertEqual(t, result.Object.Groups, u.Groups)
}

func TestApply_NullResetsField(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"display_name":null,"age":null,"score":null}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.DisplayName, "")
	assertEqual(t, result.Object.Age, 0)
	assertEqual(t, result.Object.Score, (*float64)(nil))
	assertUpdatedFields(t, result.UpdatedFields, "display_name", "age", "score")
}

func TestApply_EmptyPatchChangesNothing(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, *result.Object, u)
	assertEqual(t, len(result.UpdatedFields), 0)
}

// ---- No-op detection --------------------------------------------------------

func TestApply_SameValueNotReportedAsUpdated(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"rusty@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, len(result.UpdatedFields), 0)
}

// ---- Pointer identity -------------------------------------------------------

func TestApply_OriginalPointerIdentity(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"new@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	if result.Original != &u {
		t.Error("Original should be the same pointer passed to Apply")
	}
}

func TestApply_OriginalNotMutated(t *testing.T) {
	u := defaultUser()
	origEmail := u.Email
	p := mustNewPatch[User](t, `{"email":"hacker@ocean.com"}`)

	_, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, u.Email, origEmail)
}

func TestApply_ObjectIsNewPointer(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"new@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	if result.Object == &u {
		t.Error("Object should be a new pointer, not the same as Original")
	}
}

func TestApply_OriginalSliceNotMutated(t *testing.T) {
	u := defaultUser()
	origGroups := make([]string, len(u.Groups))
	copy(origGroups, u.Groups)

	p := mustNewPatch[User](t, `{"groups":["solo"]}`)
	_, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, u.Groups, origGroups)
}

// ---- IncludeFields / ExcludeFields ------------------------------------------

func TestApply_IncludeFields_Permitted(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"display_name":"New Name"}`)

	result, err := p.Apply(&u, delta.IncludeFields("display_name", "email"))
	assertNoError(t, err)
	assertEqual(t, result.Object.DisplayName, "New Name")
}

func TestApply_IncludeFields_Forbidden(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"is_admin":true}`)

	_, err := p.Apply(&u, delta.IncludeFields("display_name", "email"))
	assertError(t, err)
}

func TestApply_ExcludeFields_Blocked(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"is_admin":true}`)

	_, err := p.Apply(&u, delta.ExcludeFields("is_admin"))
	assertError(t, err)
}

func TestApply_ExcludeFields_OtherFieldsStillWork(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"new@ocean.com"}`)

	result, err := p.Apply(&u, delta.ExcludeFields("is_admin"))
	assertNoError(t, err)
	assertEqual(t, result.Object.Email, "new@ocean.com")
}

func TestApply_IncludeAndExclude_Combined(t *testing.T) {
	u := defaultUser()
	// include email + display_name, then exclude display_name
	// effective: email only
	p := mustNewPatch[User](t, `{"display_name":"X"}`)

	_, err := p.Apply(&u,
		delta.IncludeFields("email", "display_name"),
		delta.ExcludeFields("display_name"),
	)
	assertError(t, err)
}

func TestApply_NoRestrictions_AllFieldsAllowed(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"is_admin":true,"email":"x@y.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.IsAdmin, true)
}

// ---- Unknown fields ---------------------------------------------------------

func TestApply_UnknownFieldSilentlyIgnored(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"nonexistent_field":"value","email":"new@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Email, "new@ocean.com")
	assertUpdatedFields(t, result.UpdatedFields, "email")
}

// ---- Nested struct ----------------------------------------------------------

func TestApply_NestedStruct_PartialUpdate(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"address":{"city":"Reno"}}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	assertEqual(t, result.Object.Address.City, "Reno")
	assertEqual(t, result.Object.Address.Street, u.Address.Street)
	assertEqual(t, result.Object.Address.Zip, u.Address.Zip)
	assertUpdatedFields(t, result.UpdatedFields, "address")
}

func TestApply_NestedStruct_NullResetsWhole(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"address":null}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Address, Address{})
}

// ---- Scalar types -----------------------------------------------------------

func TestApply_BoolField(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"is_admin":true}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.IsAdmin, true)
	assertUpdatedFields(t, result.UpdatedFields, "is_admin")
}

func TestApply_PointerField_Update(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"score":7.0}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	if result.Object.Score == nil {
		t.Fatal("score should not be nil")
	}
	assertEqual(t, *result.Object.Score, 7.0)
}

func TestApply_PointerField_NullResets(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"score":null}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Score, (*float64)(nil))
}

func TestApply_InvalidValueType(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"age":"not-a-number"}`)

	_, err := p.Apply(&u)
	assertError(t, err)
}

// ---- Slice plain replace ----------------------------------------------------

func TestApply_Slice_PlainReplace(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"groups":["solo","heist"]}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Groups, []string{"solo", "heist"})
}

func TestApply_Slice_NullResets(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"groups":null}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Groups, ([]string)(nil))
}

// ---- Map plain replace ------------------------------------------------------

func TestApply_Map_PlainReplace(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"tags":{"env":"prod"}}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, result.Object.Tags, map[string]string{"env": "prod"})
}

// ---- Diff -------------------------------------------------------------------

func TestDiff_ReturnsOldAndNew(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{"email":"new@ocean.com","age":40}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	diffs := result.Diff()
	if len(diffs) != 2 {
		t.Fatalf("expected 2 diffs, got %d", len(diffs))
	}

	diffMap := map[string]delta.FieldDiff{}
	for _, d := range diffs {
		diffMap[d.Field] = d
	}

	assertEqual(t, diffMap["email"].OldValue, "rusty@ocean.com")
	assertEqual(t, diffMap["email"].NewValue, "new@ocean.com")
	assertEqual(t, diffMap["age"].OldValue, 35)
	assertEqual(t, diffMap["age"].NewValue, 40)
}

func TestDiff_EmptyWhenNothingChanged(t *testing.T) {
	u := defaultUser()
	p := mustNewPatch[User](t, `{}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)
	assertEqual(t, len(result.Diff()), 0)
}

func TestDiff_OriginalUnchangedAfterDiff(t *testing.T) {
	u := defaultUser()
	origEmail := u.Email
	p := mustNewPatch[User](t, `{"email":"new@ocean.com"}`)

	result, err := p.Apply(&u)
	assertNoError(t, err)

	_ = result.Diff()
	assertEqual(t, u.Email, origEmail)
}
