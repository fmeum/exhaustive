package exhaustive

import (
	"fmt"
	"reflect"
	"sort"
	"testing"

	"golang.org/x/tools/go/ast/inspector"
	"golang.org/x/tools/go/packages"
)

func TestEnumMembers_add(t *testing.T) {
	t.Run("basic", func(t *testing.T) {
		var v enumMembers
		v.add("foo", "\"A\"", 10)
		v.add("z", "X", 20)
		v.add("bar", "\"B\"", 30)
		v.add("y", "Y", 40)
		v.add("x", "X", 50)

		want := enumMembers{
			{"foo", "\"A\"", 10},
			{"z", "X", 20},
			{"bar", "\"B\"", 30},
			{"y", "Y", 40},
			{"x", "X", 50},
		}
		if !reflect.DeepEqual(v, want) {
			t.Errorf("got %v, want %v", v, want)
		}
	})

	// TODO: add tests for iota, repeated values, ...
}

func TestFindEnums(t *testing.T) {
	transform := func(in map[enumType]enumMembers) []checkEnum {
		var out []checkEnum
		for typ, members := range in {
			out = append(out, checkEnum{typ.TypeName.Name(), members})
		}
		return out
	}

	testdataEnumPkg := func() *packages.Package {
		cfg := &packages.Config{Mode: packages.NeedTypesInfo | packages.NeedTypes | packages.NeedSyntax}
		pkgs, err := packages.Load(cfg, "./testdata/src/enum")
		if err != nil {
			t.Fatal(err)
		}
		return pkgs[0]
	}()
	inspect := inspector.New(testdataEnumPkg.Syntax)

	for _, pkgOnly := range [...]bool{false, true} {
		t.Run(fmt.Sprint("pkgOnly", pkgOnly), func(t *testing.T) {
			result := findEnums(nil, pkgOnly, testdataEnumPkg.Types, inspect, testdataEnumPkg.TypesInfo)
			checkEnums(t, transform(result), pkgOnly)
		})
	}
}

// see func checkEnums.
type checkEnum struct {
	typeName string
	members  enumMembers
}

func equalCheckEnum(t *testing.T, got, want checkEnum) {
	t.Helper()
	if got.typeName != want.typeName {
		t.Errorf("type name: got %s, want %s", got.typeName, want.typeName)
	}
	if !reflect.DeepEqual(got.members, want.members) {
		t.Errorf("type name %s: members: got %+v, want %+v", want.typeName, got.members, want.members)
	}
}

type byNameAndMembers []checkEnum

func (c byNameAndMembers) Len() int      { return len(c) }
func (c byNameAndMembers) Swap(i, j int) { c[i], c[j] = c[j], c[i] }
func (c byNameAndMembers) Less(i, j int) bool {
	if c[i].typeName != c[j].typeName {
		return c[i].typeName < c[j].typeName
	}
	return len(c[i].members) < len(c[j].members)
}

func checkEnums(t *testing.T, got []checkEnum, pkgOnly bool) {
	t.Helper()

	wantPkg := []checkEnum{
		{"VarConstMixed", enumMembers{
			{"VCMixedB", `1`, 0},
		}},
		{"IotaEnum", enumMembers{
			{"IotaA", `0`, 0},
			{"IotaB", `2`, 0},
		}},
		{"RepeatedValue", enumMembers{
			{"RepeatedValueA", `1`, 0},
			{"RepeatedValueB", `1`, 0},
		}},
		{"AcrossBlocksDeclsFiles", enumMembers{
			{"Here", `0`, 0},
			{"Separate", `1`, 0},
			{"There", `2`, 0},
		}},
		{"UnexportedMembers", enumMembers{
			{"unexportedMembersA", `1`, 0},
			{"unexportedMembersB", `2`, 0},
		}},
		{"ParenVal", enumMembers{
			{"ParenVal0", `0`, 0},
			{"ParenVal1", `1`, 0},
		}},
		{"EnumRHS", enumMembers{
			{"EnumRHS_A", `0`, 0},
			{"EnumRHS_B", `1`, 0},
		}},
		{"WithMethod", enumMembers{
			{"WithMethodA", `1`, 0},
			{"WithMethodB", `2`, 0},
		}},
		{"T", enumMembers{
			{"A", `0`, 0},
			{"B", `1`, 0},
		}},
		{"PkgRequireSameLevel", enumMembers{
			{"PA", `200`, 0},
		}},
		{"UIntEnum", enumMembers{
			{"UIntA", "0", 0},
			{"UIntB", "1", 0},
		}},
		{"StringEnum", enumMembers{
			{"StringA", `"stringa"`, 0},
			{"StringB", `"stringb"`, 0},
			{"StringC", `"stringc"`, 0},
		}},
		{"RuneEnum", enumMembers{
			{"RuneA", `97`, 0},
		}},
		{"ByteEnum", enumMembers{
			{"ByteA", `97`, 0},
		}},
		{"Int32Enum", enumMembers{
			{"Int32A", "0", 0},
			{"Int32B", "1", 0},
		}},
		{"Float64Enum", enumMembers{
			{"Float64A", `0`, 0},
			{"Float64B", `1`, 0},
		}},
		{"DeclGroupIgnoredEnum", enumMembers{
			{"DeclGroupIgnoredMemberC", `3`, 0},
		}},
		{"DeclIgnoredEnum", enumMembers{
			{"DeclIgnoredMemberB", `2`, 0},
		}},
		{"DeclTypeInnerNotIgnore", enumMembers{
			{"DeclTypeInnerNotIgnoreMember", `5`, 0},
		}},
		{"DeclTypeIgnoredValue", enumMembers{
			{"DeclTypeNotIgnoredValue", `1`, 0},
		}},
		{"DeclTypePartialIgnore", enumMembers{
			{"DeclTypePartialIgnoreNotIgnored", `2`, 0},
		}},
	}

	wantInner := []checkEnum{
		{"InnerRequireSameLevel", enumMembers{
			{"IX", `200`, 0},
			{"IY", `200`, 0},
		}},
		{"T", enumMembers{
			{"C", `0`, 0},
			{"D", `1`, 0},
			{"E", `42`, 0},
			{"F", `43`, 0},
		}},
		{"T", enumMembers{
			{"A", `0`, 0},
			{"B", `1`, 0},
		}},
	}

	want := append([]checkEnum{}, wantPkg...)
	if !pkgOnly {
		want = append(want, wantInner...)
	}

	sort.Sort(byNameAndMembers(want))
	sort.Sort(byNameAndMembers(got))

	if len(got) != len(want) {
		var gotNames, wantNames []string
		for _, c := range got {
			gotNames = append(gotNames, c.typeName)
		}
		for _, c := range want {
			wantNames = append(wantNames, c.typeName)
		}
		t.Errorf("unequal lengths: %d != %d; got %v, got %v", len(got), len(want), gotNames, wantNames)
		return
	}

	for i := range want {
		// don't bother with checking ast positions.
		// zero out these values.
		for j := range got[i].members {
			got[i].members[j].Pos = 0
		}
		equalCheckEnum(t, got[i], want[i])
	}
}
