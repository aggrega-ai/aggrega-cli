package types

import (
	"encoding/json"
	"strings"
	"testing"

	schemas "github.com/aggrega-ai/aggrega-schemas"
)

// TestSchemaPillarDescriptionNamesNoThreeWayComposition pins that the
// spec.schema description of the Component and Feature schemas does not claim
// the compiler composes spec.schema, usesSchema and featuresSchema into one
// schema: only featuresSchema is projected into the attachment-slot validation,
// and each pillar is validated on its own contract.
func TestSchemaPillarDescriptionNamesNoThreeWayComposition(t *testing.T) {
	for name, raw := range map[string]string{
		"component": schemas.ComponentV1beta1,
		"feature":   schemas.FeatureV1beta1,
	} {
		t.Run(name, func(t *testing.T) {
			var schema map[string]any
			if err := json.Unmarshal([]byte(raw), &schema); err != nil {
				t.Fatalf("decode %s schema: %v", name, err)
			}
			var node any = schema
			for _, key := range []string{"spec", "schema"} {
				props, _ := node.(map[string]any)["properties"].(map[string]any)
				node = props[key]
				if node == nil {
					t.Fatalf("%s schema has no %s property on the path to spec.schema", name, key)
				}
			}
			desc, _ := node.(map[string]any)["description"].(string)
			if desc == "" {
				t.Fatalf("%s spec.schema carries no description", name)
			}
			if strings.Contains(desc, "composes the three") {
				t.Errorf("%s spec.schema description still claims a three-way composition: %q", name, desc)
			}
		})
	}
}
