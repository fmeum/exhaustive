package exhaustive

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/ast/inspector"
)

// constantValue is a (constant.Value).ExactString value.
type constantValue string

// enumType represents an enum type as defined by this program, which
// effectively is a defined (named) type.
type enumType struct{ *types.TypeName }

func (et enumType) String() string           { return et.TypeName.String() } // for debugging
func (et enumType) scope() *types.Scope      { return et.TypeName.Parent() } // scope that the type is declared in
func (et enumType) factObject() types.Object { return et.TypeName }          // types.Object for fact export

// enumMember is a single member of an enum type.
// Fields are exported for gob-coding (see enumMembersFact).
type enumMember struct {
	Name string        // enum member name
	Val  constantValue // constant value
	Pos  token.Pos     // AST position
}

// enumMembers is the list of enum members for a single enum type, in AST
// order. The zero value is ready to use.
//
// NOTE: This type is gob-coded as part of enumMembersFact. It must not
// contain maps: gob encodes map entries in unspecified order, which would
// make the fact encoding nondeterministic.
type enumMembers []enumMember

// add adds an enum member to the set.
func (em *enumMembers) add(name string, val constantValue, pos token.Pos) {
	*em = append(*em, enumMember{name, val, pos})
}

func (em *enumMembers) String() string {
	return em.factString()
}

func (em *enumMembers) factString() string {
	var buf strings.Builder
	for j, m := range *em {
		buf.WriteString(m.Name)
		// add comma separator between each enum member
		if j != len(*em)-1 {
			buf.WriteString(",")
		}
	}
	return buf.String()
}

func findEnums(pass *analysis.Pass, pkgScopeOnly bool, pkg *types.Package, inspect *inspector.Inspector, info *types.Info) map[enumType]enumMembers {
	result := make(map[enumType]enumMembers)

	ignoredTypes := findIgnoredTypes(pass, inspect, info)

	inspect.Preorder([]ast.Node{&ast.GenDecl{}}, func(n ast.Node) {
		gen := n.(*ast.GenDecl)
		if gen.Tok != token.CONST {
			return
		}

		if hasIgnoreDecl(pass, gen.Doc) {
			return
		}

		for _, s := range gen.Specs {
			s := s.(*ast.ValueSpec)
			if hasIgnoreDecl(pass, s.Doc) {
				continue
			}

			for _, name := range s.Names {

				if _, ignored := ignoredTypes[info.Defs[name].Type()]; ignored {
					continue
				}

				enumTyp, memberName, val, ok := possibleEnumMember(name, info)
				if !ok {
					continue
				}
				if pkgScopeOnly && enumTyp.scope() != pkg.Scope() {
					continue
				}
				v := result[enumTyp]
				v.add(memberName, val, name.Pos())
				result[enumTyp] = v
			}
		}
	})

	return result
}

func possibleEnumMember(constName *ast.Ident, info *types.Info) (et enumType, name string, val constantValue, ok bool) {
	// Notes
	//
	//   type T int
	//   const A T = iota // obj.Type() is T
	//
	//   type R T
	//   const B R = iota // obj.Type() is R
	//
	//   type T2 int
	//   type T1 = T2
	//   const C T1 = iota // obj.Type() is T2
	//
	//   type T3 = T4
	//   type T4 int
	//   type T5 = T3
	//   const D T5 = iota // obj.Type() is T4
	//
	// In all these cases, validNamedBasic(obj.Type()) == true.

	obj := info.Defs[constName]
	if obj == nil {
		panic(fmt.Sprintf("info.Defs[%s] == nil", constName))
	}
	if _, ok = obj.(*types.Const); !ok {
		panic(fmt.Sprintf("obj must be *types.Const, got %T", obj))
	}
	if isBlankIdentifier(obj.Name()) {
		// These objects have a nil parent scope.
		// Also, we have no real purpose to record them.
		return enumType{}, "", "", false
	}
	if !validNamedBasic(obj.Type()) {
		return enumType{}, "", "", false
	}

	named := obj.Type().(*types.Named) // guaranteed by validNamedBasic
	tn := named.Obj()

	// By definition, enum type's scope and enum member's scope must be the
	// same. If they're not, don't consider the const a member. Additionally,
	// the enum type and the enum member must be in the same package (the
	// scope check accounts for this, too).
	if tn.Parent() != obj.Parent() {
		return enumType{}, "", "", false
	}

	return enumType{tn}, obj.Name(), determineConstVal(constName, info), true
}

func findIgnoredTypes(pass *analysis.Pass, inspect *inspector.Inspector, info *types.Info) map[types.Type]struct{} {
	ignoredTypes := map[types.Type]struct{}{}

	inspect.Preorder([]ast.Node{&ast.GenDecl{}}, func(n ast.Node) {
		gen := n.(*ast.GenDecl)
		if gen.Tok != token.TYPE {
			return
		}

		doIgnoreDecl := hasIgnoreDecl(pass, gen.Doc)

		for _, s := range gen.Specs {
			t := s.(*ast.TypeSpec)

			doIgnoreSpec := doIgnoreDecl || hasIgnoreDecl(pass, t.Doc)
			if !doIgnoreSpec {
				continue
			}

			ignoredTypes[info.Defs[t.Name].Type()] = struct{}{}
		}
	})

	return ignoredTypes
}

func determineConstVal(name *ast.Ident, info *types.Info) constantValue {
	c := info.ObjectOf(name).(*types.Const)
	return constantValue(c.Val().ExactString())
}

func isBlankIdentifier(name string) bool {
	return name == "_" // NOTE: go/types/decl.go does a direct comparison like this
}

func validBasic(basic *types.Basic) bool {
	switch i := basic.Info(); {
	case i&types.IsInteger != 0, i&types.IsFloat != 0, i&types.IsString != 0:
		return true
	}
	return false
}

func hasIgnoreDecl(pass *analysis.Pass, doc *ast.CommentGroup) bool {
	dirs, err := parseDirectives([]*ast.CommentGroup{doc})
	if err != nil {
		pass.Report(makeInvalidDirectiveDiagnostic(doc, err))
		return false
	}
	return dirs.has(ignoreDirective)
}

// validNamedBasic returns whether the type t is a named type whose underlying
// type is a valid basic type to form an enum. A type that passes this check
// meets the definition of an enum type.
//
// The following is guaranteed:
//
//	validNamedBasic(t) == true => t.(*types.Named)
func validNamedBasic(t types.Type) bool {
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	basic, ok := named.Underlying().(*types.Basic)
	if !ok || !validBasic(basic) {
		return false
	}
	return true
}
