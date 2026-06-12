package exhaustive

import (
	"bytes"
	"encoding/gob"
	"go/ast"
	"reflect"
	"testing"

	"golang.org/x/tools/go/analysis"
)

func TestEnumMembersFact(t *testing.T) {
	t.Run("String()", func(t *testing.T) {
		e := enumMembersFact{
			Members: enumMembers{
				{"Tundra", "1", 100},
				{"Savanna", "2", 200},
				{"Desert", "3", 300},
			},
		}
		if want := "Tundra,Savanna,Desert"; e.String() != want {
			t.Errorf("got %v, want %v", e.String(), want)
		}

		e = enumMembersFact{
			Members: enumMembers{
				{"_", "0", 1},
				{"add", "1", 11},
				{"sub", "2", 12},
				{"mul", "3", 33},
				{"quotient", "3", 34},
				{"remainder", "3", 35},
			},
		}
		if want := "_,add,sub,mul,quotient,remainder"; e.String() != want {
			t.Errorf("got %v, want %v", e.String(), want)
		}
	})
}

// This test exists to prevent regressions where changes made to a fact type used
// by the Analyzer makes the type fail to gob-encode/decode. Particularly:
//
//   - gob values cannot seem to have nil pointers.
//   - fields must be exported to survive the encode/decode.
//
// The test likely doesn't cover everything that could go wrong during gob
// encoding/decoding.
func TestFactsGob(t *testing.T) {
	// The go/analysis package does this internally, but we need to do it
	// manually here for the test.
	for _, typ := range Analyzer.FactTypes {
		gob.Register(typ)
	}

	for _, typ := range Analyzer.FactTypes {
		t.Run("fact type "+reflect.TypeOf(typ).String(), func(t *testing.T) {
			checkOneFactType(t, typ)
		})
	}
}

// The gob encoding of facts must be deterministic, so that the analyzer's
// output is reproducible for a given input (relevant e.g. for build systems
// that cache analysis results, such as Bazel). Notably this means that fact
// types must not contain maps, since gob encodes map entries in unspecified
// order; enumMembers stores its members in a slice for this reason.
func TestFactsGobDeterministic(t *testing.T) {
	fact := &enumMembersFact{
		Members: enumMembers{
			{"Tundra", "1", 100},
			{"Savanna", "2", 200},
			{"Desert", "3", 300},
		},
	}

	var prev []byte
	for i := 0; i < 100; i++ {
		var buf bytes.Buffer
		if err := gob.NewEncoder(&buf).Encode(fact); err != nil {
			t.Fatalf("failed to gob-encode: %s", err)
		}
		if prev != nil && !bytes.Equal(prev, buf.Bytes()) {
			t.Fatalf("gob encoding is not deterministic:\n%v\n%v", prev, buf.Bytes())
		}
		prev = buf.Bytes()

		var decoded enumMembersFact
		if err := gob.NewDecoder(&buf).Decode(&decoded); err != nil {
			t.Fatalf("failed to gob-decode: %s", err)
		}
		if !reflect.DeepEqual(fact, &decoded) {
			t.Fatalf("got %+v, want %+v", &decoded, fact)
		}
	}
}

func checkOneFactType(t *testing.T, fact analysis.Fact) {
	t.Helper()

	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	dec := gob.NewDecoder(&buf)

	// Should be able to gob-encode.
	t.Run("gob encode", func(t *testing.T) {
		if err := enc.Encode(fact); err != nil {
			t.Errorf("failed to gob-encode: %s", err)
			return
		}
	})

	// Should be able to gob-decode.
	t.Run("gob decode", func(t *testing.T) {
		if err := dec.Decode(fact); err != nil {
			t.Errorf("failed to gob-decode: %s", err)
			return
		}
	})

	// Ensure that all all fields all exported, and there are no pointer
	// types. Nil pointer values don't work with gob. We can't guarantee
	// non-nil values here, so we just disallow all pointer types.
	t.Run("fields", func(t *testing.T) {
		switch v := fact.(type) {
		// NOTE: if there are more fact types, add them here.
		case *enumMembersFact:
			checkTypeEnumMembersFact(t, reflect.TypeOf(v).Elem())
		default:
			t.Errorf("unhandled type %T", v)
		}
	})
}

func checkTypeEnumMembersFact(t *testing.T, factType reflect.Type) {
	t.Helper()

	assertTypeFields(t, factType, []wantField{
		{"Members", "exhaustive.enumMembers"},
	})

	field, ok := factType.FieldByName("Members")
	if !ok {
		t.Errorf("failed to find field")
		return
	}
	enumMembersType := field.Type
	checkTypeEnumMembers(t, enumMembersType)
}

func checkTypeEnumMembers(t *testing.T, enumMembersType reflect.Type) {
	t.Helper()

	if enumMembersType.Kind() != reflect.Slice {
		t.Errorf("unexpected kind %v", enumMembersType.Kind())
		return
	}
	enumMemberType := enumMembersType.Elem()

	assertTypeFields(t, enumMemberType, []wantField{
		{"Name", "string"},
		{"Val", "exhaustive.constantValue"},
		{"Pos", "token.Pos"},
	})

	// Check that types such as token.Pos and constantValue have basic
	// underlying types (e.g. int, string).

	// check token.Pos.
	field, ok := enumMemberType.FieldByName("Pos")
	if !ok {
		t.Errorf("failed to find field")
		return
	}
	if field.Type.Kind() != reflect.Int {
		t.Errorf("unexpected kind %v", field.Type.Kind())
	}

	// check constantValue.
	field, ok = enumMemberType.FieldByName("Val")
	if !ok {
		t.Errorf("failed to find field")
		return
	}
	if field.Type.Kind() != reflect.String {
		t.Errorf("unexpected kind %v", field.Type.Kind())
	}
}

func assertTypeFields(t *testing.T, typ reflect.Type, wantFields []wantField) {
	t.Helper()

	if got := typ.NumField(); got != len(wantFields) {
		t.Errorf("got %d, got %d", got, len(wantFields))
		return
	}

	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !ast.IsExported(field.Name) {
			t.Errorf("field %q not exported", field.Name)
		}
		if field.Type.Kind() == reflect.Ptr {
			t.Errorf("field %q is pointer", field.Name)
		}
		if field.Type.Kind() == reflect.Map {
			t.Errorf("field %q is map; map entries gob-encode in unspecified order, making the encoding nondeterministic", field.Name)
		}
		if field.Name != wantFields[i].name {
			t.Errorf("got %q, want %q", field.Name, wantFields[i].name)
		}
		if field.Type.String() != wantFields[i].typ {
			t.Errorf("got %q, want %q", field.Type.String(), wantFields[i].typ)
		}
	}
}

type wantField struct {
	name string
	typ  string
}
