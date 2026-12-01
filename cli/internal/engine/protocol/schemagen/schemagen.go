// Package schemagen renders the engine protocol's Go types as JSON Schema and
// TypeScript. The output is committed in ../schema and a test fails when it
// no longer matches the types, so a wire change cannot land unnoticed.
package schemagen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shalb/kube-dc/cli/internal/engine/protocol"
)

// Output is the generated files' content.
type Output struct {
	Schema     []byte
	TypeScript []byte
}

// SchemaFile and TypeScriptFile are the generated files' names in ../schema.
const (
	SchemaFile     = "engine-protocol.schema.json"
	TypeScriptFile = "engine-protocol.ts"
)

var timeType = reflect.TypeFor[time.Time]()

// renames gives a Go type another name in the generated files. "Error" would
// shadow the built-in Error of TypeScript.
var renames = map[string]string{"Error": "RpcError"}

func name(t reflect.Type) string {
	if n, ok := renames[t.Name()]; ok {
		return n
	}
	return t.Name()
}

// field is one JSON member of a struct, with embedded structs flattened the
// way encoding/json flattens them.
type field struct {
	JSON     string
	GoPath   string // "Type.Field", for documentation lookup
	Type     reflect.Type
	Optional bool
	Secret   bool
}

func fields(t reflect.Type) ([]field, error) {
	var out []field
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if f.Anonymous && tag == "" {
			if f.Type.Kind() != reflect.Struct {
				return nil, fmt.Errorf("%s embeds %s: only structs can be embedded", t.Name(), f.Type)
			}
			inner, err := fields(f.Type)
			if err != nil {
				return nil, err
			}
			out = append(out, inner...)
			continue
		}
		jsonName, opts, _ := strings.Cut(tag, ",")
		if jsonName == "-" {
			continue
		}
		if jsonName == "" {
			return nil, fmt.Errorf("%s.%s has no json name", t.Name(), f.Name)
		}
		optional := opts == "omitempty"
		if opts != "" && !optional {
			return nil, fmt.Errorf("%s.%s: unsupported json option %q", t.Name(), f.Name, opts)
		}
		if f.Type.Kind() == reflect.Pointer && !optional {
			return nil, fmt.Errorf("%s.%s is a pointer and must be omitempty, or it would be sent as null", t.Name(), f.Name)
		}
		out = append(out, field{JSON: jsonName, GoPath: t.Name() + "." + f.Name, Type: f.Type,
			Optional: optional, Secret: f.Tag.Get("secret") == "true"})
	}
	return out, nil
}

// collect returns every named type reachable from the given roots, in first
// seen order.
func collect(roots []reflect.Type) ([]reflect.Type, error) {
	var order []reflect.Type
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type) error
	walk = func(t reflect.Type) error {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice:
			return walk(t.Elem())
		case reflect.Map:
			if t.Key().Kind() != reflect.String {
				return fmt.Errorf("map key of %s must be a string", t)
			}
			return walk(t.Elem())
		}
		if t == timeType || t.Name() == "" || t.PkgPath() == "" {
			return checkBasic(t)
		}
		if seen[t] {
			return nil
		}
		seen[t] = true
		if t.Kind() != reflect.Struct {
			order = append(order, t)
			return checkBasic(t)
		}
		fs, err := fields(t)
		if err != nil {
			return err
		}
		// A struct is listed before the types it uses, so the generated file
		// reads top down.
		order = append(order, t)
		for _, f := range fs {
			if err := walk(f.Type); err != nil {
				return fmt.Errorf("%s: %w", f.GoPath, err)
			}
		}
		return nil
	}
	for _, r := range roots {
		if r == nil {
			continue
		}
		if err := walk(r); err != nil {
			return nil, err
		}
	}
	return order, nil
}

func checkBasic(t reflect.Type) error {
	if t.Kind() == reflect.Struct && t != timeType {
		// collect handles named structs before it gets here. An anonymous one
		// would be rendered as a number and its fields would escape the
		// secret and documentation checks.
		return fmt.Errorf("anonymous struct %s: give the type a name", t)
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Struct,
		reflect.Int, reflect.Int32, reflect.Int64, reflect.Uint32, reflect.Uint64:
		return nil
	}
	return fmt.Errorf("type %s (%s) has no wire representation", t, t.Kind())
}

// Roots returns the types the protocol starts from: every method's params and
// result, and the error object.
func Roots() []reflect.Type {
	roots := []reflect.Type{reflect.TypeFor[protocol.Error]()}
	for _, m := range protocol.Methods {
		roots = append(roots, m.Params, m.Result)
	}
	return roots
}

// Types returns every named type on the wire.
func Types() ([]reflect.Type, error) { return collect(Roots()) }

// Docs holds the doc comments of the protocol package, keyed by "Type",
// "Type.Field" and, for enum constants, "Type=value".
type Docs map[string]string

// LoadDocs reads doc comments from the Go files in dir.
func LoadDocs(dir string) (Docs, error) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	docs := Docs{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					doc := s.Doc
					if doc == nil && len(gen.Specs) == 1 {
						doc = gen.Doc
					}
					docs[s.Name.Name] = clean(doc.Text(), s.Name.Name)
					if st, ok := s.Type.(*ast.StructType); ok {
						for _, f := range st.Fields.List {
							for _, n := range f.Names {
								docs[s.Name.Name+"."+n.Name] = clean(f.Doc.Text(), n.Name)
							}
						}
					}
				case *ast.ValueSpec:
					ident, ok := s.Type.(*ast.Ident)
					if !ok || len(s.Values) != 1 || len(s.Names) != 1 {
						continue
					}
					lit, ok := s.Values[0].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					value, err := strconv.Unquote(lit.Value)
					if err != nil {
						continue
					}
					docs[ident.Name+"="+value] = clean(s.Doc.Text(), s.Names[0].Name)
				}
			}
		}
	}
	return docs, nil
}

// clean turns a doc comment into one paragraph and drops the leading Go
// identifier ("Seq orders ..." stays, "StatusPass: nothing" becomes "nothing").
func clean(text, ident string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.TrimPrefix(text, ident+": ")
	return text
}

func since(v protocol.Version) string { return v.String() }

// Generate renders the protocol. srcDir is the protocol package's directory,
// read for doc comments.
func Generate(srcDir string) (Output, error) {
	docs, err := LoadDocs(srcDir)
	if err != nil {
		return Output{}, err
	}
	types, err := Types()
	if err != nil {
		return Output{}, err
	}
	schema, err := renderSchema(types, docs)
	if err != nil {
		return Output{}, err
	}
	ts, err := renderTypeScript(types, docs)
	if err != nil {
		return Output{}, err
	}
	return Output{Schema: schema, TypeScript: ts}, nil
}

// ---- JSON Schema ----

func schemaOf(t reflect.Type) map[string]any {
	switch {
	case t == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case t.Kind() == reflect.Pointer:
		return schemaOf(t.Elem())
	case t.Kind() == reflect.Slice:
		return map[string]any{"type": "array", "items": schemaOf(t.Elem())}
	case t.Kind() == reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": schemaOf(t.Elem())}
	case t.Name() != "" && t.PkgPath() != "":
		return map[string]any{"$ref": "#/$defs/" + name(t)}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer", "minimum": 0}
	default:
		return map[string]any{"type": "integer"}
	}
}

type schemaMethod struct {
	Name       string        `json:"name"`
	Kind       protocol.Kind `json:"kind"`
	Since      string        `json:"since"`
	Capability string        `json:"capability,omitempty"`
	Person     bool          `json:"person,omitempty"`
	// Provisional marks a method that is not part of the stable protocol
	// yet (protocol.Method.Provisional).
	Provisional bool           `json:"provisional,omitempty"`
	Summary     string         `json:"summary"`
	Params      map[string]any `json:"params"`
	Result      map[string]any `json:"result,omitempty"`
}

func renderSchema(types []reflect.Type, docs Docs) ([]byte, error) {
	defs := map[string]any{}
	for _, t := range types {
		def := map[string]any{}
		if d := docs[t.Name()]; d != "" {
			def["description"] = d
		}
		switch {
		case t.Kind() == reflect.Struct:
			fs, err := fields(t)
			if err != nil {
				return nil, err
			}
			props := map[string]any{}
			var required []string
			for _, f := range fs {
				p := schemaOf(f.Type)
				if d := docs[f.GoPath]; d != "" {
					// A $ref with siblings is allowed from draft 2019-09 on.
					p["description"] = d
				}
				if f.Secret {
					p["x-secret"] = true
				}
				props[f.JSON] = p
				if !f.Optional {
					required = append(required, f.JSON)
				}
			}
			def["type"] = "object"
			def["properties"] = props
			if len(required) != 0 {
				sort.Strings(required)
				def["required"] = required
			}
		case t.Kind() == reflect.String:
			def["type"] = "string"
			if values, ok := protocol.Enums[t]; ok {
				// Open on the wire: the values known at this version. A
				// reader accepts one it does not know (a later minor's)
				// instead of refusing the message, so the schema lists them
				// without "enum", which a validator would enforce.
				def["x-known-values"] = values
			}
		default:
			def["type"] = "integer"
		}
		defs[name(t)] = def
	}
	var methods []schemaMethod
	for _, m := range protocol.Methods {
		sm := schemaMethod{Name: m.Name, Kind: m.Kind, Since: since(m.Since), Capability: string(m.Capability),
			Person: m.Person, Provisional: m.Provisional, Summary: m.Summary, Params: schemaOf(m.Params)}
		if m.Result != nil {
			sm.Result = schemaOf(m.Result)
		}
		methods = append(methods, sm)
	}
	codes := map[string]int{}
	for _, c := range protocol.ErrorCodes {
		codes[c.Name] = int(c.Code)
	}
	doc := map[string]any{
		"$schema":      "https://json-schema.org/draft/2020-12/schema",
		"$id":          "urn:kube-dc:engine-protocol:" + protocol.Current.String(),
		"title":        "Kube-DC engine protocol",
		"description":  "Generated from cli/internal/engine/protocol. Do not edit. Messages are JSON-RPC 2.0, one per line; x-methods lists every method with the types of its params and result. Readers ignore members they do not know, and accept enum values they do not know: the enums list the values known at this version.",
		"x-protocol":   protocol.Current,
		"x-methods":    methods,
		"x-errorCodes": codes,
		"$defs":        defs,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---- TypeScript ----

func tsOf(t reflect.Type) string {
	switch {
	case t == timeType:
		return "string"
	case t.Kind() == reflect.Pointer:
		return tsOf(t.Elem())
	case t.Kind() == reflect.Slice:
		return tsOf(t.Elem()) + "[]"
	case t.Kind() == reflect.Map:
		return "Record<string, " + tsOf(t.Elem()) + ">"
	case t.Name() != "" && t.PkgPath() != "":
		return name(t)
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	default:
		return "number"
	}
}

func comment(b *strings.Builder, indent, text string) {
	if text == "" {
		return
	}
	text = strings.ReplaceAll(text, "*/", "* /")
	fmt.Fprintf(b, "%s/** %s */\n", indent, text)
}

func renderTypeScript(types []reflect.Type, docs Docs) ([]byte, error) {
	var b strings.Builder
	b.WriteString("// Code generated from cli/internal/engine/protocol by schemagen. DO NOT EDIT.\n")
	b.WriteString("//\n// The Kube-DC engine protocol: JSON-RPC 2.0, one message per line.\n")
	b.WriteString("// Timestamps are RFC 3339 strings. Readers ignore members they do not know,\n// and accept enum values they do not know: the enums list the values known\n// at this version.\n\n")
	fmt.Fprintf(&b, "export const PROTOCOL_VERSION = { major: %d, minor: %d } as const;\n\n", protocol.Current.Major, protocol.Current.Minor)

	for _, t := range types {
		switch {
		case t.Kind() == reflect.Struct:
			fs, err := fields(t)
			if err != nil {
				return nil, err
			}
			comment(&b, "", docs[t.Name()])
			if len(fs) == 0 {
				fmt.Fprintf(&b, "export type %s = Record<string, never>;\n\n", name(t))
				continue
			}
			fmt.Fprintf(&b, "export interface %s {\n", name(t))
			for _, f := range fs {
				d := docs[f.GoPath]
				if f.Secret {
					d = strings.TrimSpace(d + " Secret: never log or store it.")
				}
				comment(&b, "  ", d)
				opt := ""
				if f.Optional {
					opt = "?"
				}
				fmt.Fprintf(&b, "  %s%s: %s;\n", f.JSON, opt, tsOf(f.Type))
			}
			b.WriteString("}\n\n")
		case t.Kind() == reflect.String:
			values, ok := protocol.Enums[t]
			if !ok {
				comment(&b, "", docs[t.Name()])
				fmt.Fprintf(&b, "export type %s = string;\n\n", name(t))
				continue
			}
			b.WriteString("/**\n")
			if d := docs[t.Name()]; d != "" {
				fmt.Fprintf(&b, " * %s\n", d)
			}
			for _, v := range values {
				fmt.Fprintf(&b, " * - %q: %s\n", v, docs[t.Name()+"="+v])
			}
			b.WriteString(" */\n")
			quoted := make([]string, len(values))
			for i, v := range values {
				quoted[i] = strconv.Quote(v)
			}
			fmt.Fprintf(&b, "export type %s = %s;\n\n", name(t), strings.Join(quoted, " | "))
		default:
			comment(&b, "", docs[t.Name()])
			fmt.Fprintf(&b, "export type %s = number;\n\n", name(t))
		}
	}

	section := func(title, typeName string, kind protocol.Kind, withResult bool) {
		comment(&b, "", title)
		fmt.Fprintf(&b, "export interface %s {\n", typeName)
		for _, m := range protocol.Methods {
			if m.Kind != kind {
				continue
			}
			summary := m.Summary
			if m.Capability != "" {
				summary += fmt.Sprintf(" Needs capability %q.", m.Capability)
			}
			if m.Person {
				summary += " Only a front end that puts prompts before a person may call it."
			}
			if m.Provisional {
				summary += " Provisional: not part of the stable protocol until an engine offers its capability; do not call it."
			}
			comment(&b, "  ", summary)
			if withResult {
				fmt.Fprintf(&b, "  %q: { params: %s; result: %s };\n", m.Name, tsOf(m.Params), tsOf(m.Result))
			} else {
				fmt.Fprintf(&b, "  %q: %s;\n", m.Name, tsOf(m.Params))
			}
		}
		b.WriteString("}\n\n")
	}
	section("Requests a front end sends and the engine answers.", "EngineRequests", protocol.KindRequest, true)
	section("Events the engine sends. They take no answer.", "EngineEvents", protocol.KindEvent, false)
	section("Requests the engine sends and the front end answers for a person.", "EnginePrompts", protocol.KindPrompt, true)

	comment(&b, "", "The capability an engine must list in engine.hello to offer a method.")
	b.WriteString("export const METHOD_CAPABILITIES = {\n")
	for _, m := range protocol.Methods {
		if m.Capability != "" {
			fmt.Fprintf(&b, "  %q: %q,\n", m.Name, m.Capability)
		}
	}
	b.WriteString("} as const satisfies Partial<Record<keyof EngineRequests, Capability>>;\n\n")

	comment(&b, "", "The requests only a front end that puts prompts before a person may call.")
	b.WriteString("export const PERSON_REQUESTS = [")
	first := true
	for _, m := range protocol.Methods {
		if m.Person {
			if !first {
				b.WriteString(", ")
			}
			first = false
			fmt.Fprintf(&b, "%q", m.Name)
		}
	}
	b.WriteString("] as const satisfies readonly (keyof EngineRequests)[];\n\n")

	comment(&b, "", "The requests that are not part of the stable protocol yet: no engine offers their capability, and their shapes may still change in the minor version that first does.")
	b.WriteString("export const PROVISIONAL_REQUESTS = [")
	first = true
	for _, m := range protocol.Methods {
		if m.Provisional {
			if !first {
				b.WriteString(", ")
			}
			first = false
			fmt.Fprintf(&b, "%q", m.Name)
		}
	}
	b.WriteString("] as const satisfies readonly (keyof EngineRequests)[];\n\n")

	comment(&b, "", "Error codes: JSON-RPC's own, then the engine's.")
	b.WriteString("export const ERROR_CODES = {\n")
	for _, c := range protocol.ErrorCodes {
		fmt.Fprintf(&b, "  %s: %d,\n", c.Name, c.Code)
	}
	b.WriteString("} as const;\n")
	return []byte(b.String()), nil
}
