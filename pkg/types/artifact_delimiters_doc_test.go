package types

import (
	"encoding/json"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"
)

// findProperty returns the subschema named name under any "properties" object
// of the decoded schema, searching depth first.
func findProperty(node any, name string) (map[string]any, bool) {
	switch v := node.(type) {
	case map[string]any:
		if props, ok := v["properties"].(map[string]any); ok {
			if sub, ok := props[name].(map[string]any); ok {
				return sub, true
			}
		}
		for _, child := range v {
			if found, ok := findProperty(child, name); ok {
				return found, true
			}
		}
	case []any:
		for _, child := range v {
			if found, ok := findProperty(child, name); ok {
				return found, true
			}
		}
	}
	return nil, false
}

// TestArtifactDelimitersDocNamesInlineBodies pins that the delimiter pair's
// documentation, in the Go type doc and in the schema description, names inline
// artifact bodies as well as imported files, because the pair governs both.
func TestArtifactDelimitersDocNamesInlineBodies(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "plugin.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse plugin.go: %v", err)
	}
	pkg, err := doc.NewFromFiles(fset, []*ast.File{file}, "github.com/aggrega-ai/aggrega-cli/pkg/types")
	if err != nil {
		t.Fatalf("doc plugin.go: %v", err)
	}
	var typeDoc string
	for _, ty := range pkg.Types {
		if ty.Name == "PluginArtifactDelimiters" {
			typeDoc = ty.Doc
		}
	}
	if !strings.Contains(typeDoc, "inline") {
		t.Errorf("PluginArtifactDelimiters doc does not name inline artifact bodies: %q", typeDoc)
	}

	var schema any
	if err := json.Unmarshal([]byte(schemas.PluginV1beta1), &schema); err != nil {
		t.Fatalf("decode plugin schema: %v", err)
	}
	prop, ok := findProperty(schema, "artifactDelimiters")
	if !ok {
		t.Fatal("plugin schema has no artifactDelimiters property")
	}
	desc, _ := prop["description"].(string)
	if !strings.Contains(desc, "inline") {
		t.Errorf("artifactDelimiters schema description does not name inline artifact bodies: %q", desc)
	}
}
