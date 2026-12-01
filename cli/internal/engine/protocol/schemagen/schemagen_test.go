package schemagen

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

const (
	srcDir    = ".."
	schemaDir = "../schema"
	updateEnv = "KUBE_DC_UPDATE_ENGINE_PROTOCOL"
)

// TestGeneratedFilesAreCurrent is the drift check: the committed schema and
// TypeScript must be exactly what the Go types generate. Run
// `make engine-protocol` in cli/ after changing the protocol.
func TestGeneratedFilesAreCurrent(t *testing.T) {
	out, err := Generate(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{SchemaFile: out.Schema, TypeScriptFile: out.TypeScript}
	for name, want := range files {
		path := filepath.Join(schemaDir, name)
		if os.Getenv(updateEnv) != "" {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v; run `make engine-protocol` in cli/", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s does not match the protocol types; run `make engine-protocol` in cli/ and commit the result", path)
		}
	}
}

func TestGenerationIsDeterministic(t *testing.T) {
	a, err := Generate(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		b, err := Generate(srcDir)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a.Schema, b.Schema) || !bytes.Equal(a.TypeScript, b.TypeScript) {
			t.Fatal("two runs produced different output")
		}
	}
}

func TestSchemaIsJSONAndNamesEveryMethod(t *testing.T) {
	out, err := Generate(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Methods []struct {
			Name   string            `json:"name"`
			Params map[string]string `json:"params"`
			Result map[string]string `json:"result"`
		} `json:"x-methods"`
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	if err := json.Unmarshal(out.Schema, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Methods) != len(protocol.Methods) {
		t.Fatalf("schema lists %d methods, the registry has %d", len(doc.Methods), len(protocol.Methods))
	}
	for _, m := range doc.Methods {
		for _, ref := range []string{m.Params["$ref"], m.Result["$ref"]} {
			if ref == "" {
				continue
			}
			if _, ok := doc.Defs[strings.TrimPrefix(ref, "#/$defs/")]; !ok {
				t.Errorf("%s refers to %s, which is not defined", m.Name, ref)
			}
		}
	}
}

// Every type and field on the wire is documented, because the comments are the
// reference a front-end author reads in the generated files.
func TestEverythingOnTheWireIsDocumented(t *testing.T) {
	docs, err := LoadDocs(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	types, err := Types()
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range types {
		if docs[typ.Name()] == "" {
			t.Errorf("type %s has no doc comment", typ.Name())
		}
		if typ.Kind() == reflect.Struct {
			fs, err := fields(typ)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range fs {
				if docs[f.GoPath] == "" {
					t.Errorf("field %s has no doc comment", f.GoPath)
				}
			}
		}
		for _, v := range protocol.Enums[typ] {
			if docs[typ.Name()+"="+v] == "" {
				t.Errorf("value %q of %s has no doc comment", v, typ.Name())
			}
		}
	}
}

// A string type that restricts its values must list them, or generated code
// would accept any string.
func TestEveryNamedStringTypeIsAnEnum(t *testing.T) {
	types, err := Types()
	if err != nil {
		t.Fatal(err)
	}
	onWire := map[reflect.Type]bool{}
	for _, typ := range types {
		onWire[typ] = true
		if typ.Kind() == reflect.String && len(protocol.Enums[typ]) == 0 {
			t.Errorf("%s is a named string type with no values in protocol.Enums", typ.Name())
		}
	}
	for typ := range protocol.Enums {
		if !onWire[typ] {
			t.Errorf("protocol.Enums lists %s, which is not on the wire", typ.Name())
		}
	}
}

// Every string constant of an enum type is a value the engine can send, however
// it is written (a typed declaration, a conversion, a constant expression). The
// table that generation reads must list exactly those, or the schema would
// silently omit one. The package is type-checked so no form escapes.
func TestEnumTableListsEveryDeclaredConstant(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(srcDir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	declared, err := enumConstants(fset, files)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for typ, values := range protocol.Enums {
		for _, v := range values {
			listed[typ.Name()+"="+v] = true
			if !declared[typ.Name()+"="+v] {
				t.Errorf("protocol.Enums lists %s=%q, but no such constant is declared", typ.Name(), v)
			}
		}
	}
	wire, err := Types()
	if err != nil {
		t.Fatal(err)
	}
	onWire := map[string]bool{}
	for _, typ := range wire {
		onWire[typ.Name()] = true
	}
	for key := range declared {
		typeName, _, _ := strings.Cut(key, "=")
		if onWire[typeName] && !listed[key] {
			t.Errorf("constant %s is declared but %s's entry in protocol.Enums does not list it", key, typeName)
		}
	}
}

// enumConstants type-checks a package and returns every string constant whose
// type is a named type of that package, as "Type=value".
func enumConstants(fset *token.FileSet, files []*ast.File) (map[string]bool, error) {
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("protocol", fset, files, nil)
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	for _, name := range pkg.Scope().Names() {
		c, ok := pkg.Scope().Lookup(name).(*types.Const)
		if !ok || c.Val().Kind() != constant.String {
			continue
		}
		// Unalias: a constant declared through `type X = EngineMode` is still
		// an EngineMode on the wire.
		if named, ok := types.Unalias(c.Type()).(*types.Named); ok && named.Obj().Pkg() == pkg {
			declared[named.Obj().Name()+"="+constant.StringVal(c.Val())] = true
		}
	}
	return declared, nil
}

// Every way of declaring a value of an enum type is found: a typed constant, a
// conversion, a constant expression, an implicit repetition and a type alias.
func TestEnumConstantsFindsEveryDeclarationForm(t *testing.T) {
	const src = `package protocol

type Mode string

type ModeAlias = Mode

const (
	Typed Mode = "typed"
	Converted = Mode("converted")
	Joined Mode = "join" + "ed"
	Aliased ModeAlias = "aliased"
	untyped = "untyped"
)

const Derived = Typed
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "fixture.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := enumConstants(fset, []*ast.File{f})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Mode=typed", "Mode=converted", "Mode=joined", "Mode=aliased"} {
		if !got[want] {
			t.Errorf("%s was not found", want)
		}
	}
	if len(got) != 4 {
		t.Errorf("found %v; an untyped constant is not an enum value", got)
	}
}

// An anonymous struct has no name to generate and no place for its fields in
// the documentation and secret checks, so the generator refuses it.
func TestAnonymousStructsAreRefused(t *testing.T) {
	type holder struct {
		Inner struct {
			Value string `json:"value" secret:"true"`
		} `json:"inner"`
	}
	if _, err := collect([]reflect.Type{reflect.TypeFor[holder]()}); err == nil {
		t.Error("an anonymous struct field was accepted")
	}
	type list struct {
		Items []struct {
			Value string `json:"value"`
		} `json:"items"`
	}
	if _, err := collect([]reflect.Type{reflect.TypeFor[list]()}); err == nil {
		t.Error("a slice of anonymous structs was accepted")
	}
}

// Secret material travels only in prompts: a request result or an event must
// never be able to carry it. The types reachable from requests and events are
// checked for secret-tagged fields, and prompts must carry at least one.
func TestSecretsTravelOnlyInPrompts(t *testing.T) {
	var open, prompts []reflect.Type
	for _, m := range protocol.Methods {
		if m.Kind == protocol.KindPrompt {
			prompts = append(prompts, m.Params, m.Result)
		} else {
			open = append(open, m.Params, m.Result)
		}
	}
	open = append(open, reflect.TypeFor[protocol.Error]())
	secretFields := func(roots []reflect.Type) []string {
		types, err := collect(roots)
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, typ := range types {
			if typ.Kind() != reflect.Struct {
				continue
			}
			fs, err := fields(typ)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range fs {
				if f.Secret {
					found = append(found, f.GoPath)
				}
			}
		}
		return found
	}
	if leaked := secretFields(open); len(leaked) != 0 {
		t.Errorf("secret fields reachable from requests or events: %v", leaked)
	}
	if len(secretFields(prompts)) == 0 {
		t.Error("no secret field found in prompts; the secret tag is not being read")
	}
}
