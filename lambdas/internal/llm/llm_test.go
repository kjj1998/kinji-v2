package llm

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// testCategories is a small fixed list, so tests don't depend on the seeded categories table.
var testCategories = []Category{
	{Name: "Food", Description: "Restaurants and cafes.", Type: "expense"},
	{Name: "Shopping", Description: "General retail.", Type: "expense"},
}

// The schema's properties and required list must match Extraction's json tags exactly, so a
// field added to one but not the other fails here instead of in production.
func TestSchemaMatchesExtraction(t *testing.T) {
	typ := reflect.TypeFor[Extraction]()
	fields := make([]string, typ.NumField())

	for i := range typ.NumField() {
		fields[i] = typ.Field(i).Tag.Get("json")
	}
	slices.Sort(fields)

	s := Schema(testCategories)
	props, ok := s["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties is %T, want map[string]any", s["properties"])
	}
	required, ok := s["required"].([]string)
	if !ok {
		t.Fatalf("required is %T, want []string", s["required"])
	}

	if got := sortedKeys(props); !slices.Equal(fields, got) {
		t.Errorf("properties = %v, want %v", got, fields)
	}
	if !slices.Equal(fields, required) {
		t.Errorf("required = %v, want %v", required, fields)
	}

	if s["additionalProperties"] != false {
		t.Errorf("additionalProperties = %v, want false", s["additionalProperties"])
	}

	if s["type"] != "object" {
		t.Errorf("type = %v, want object", s["type"])
	}
}

// The category enum must be exactly the names passed in, in the same order.
func TestSchemaCategoryEnum(t *testing.T) {
	s := Schema(testCategories)

	props, ok := s["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties is %T, want map[string]any", s["properties"])
	}

	category, ok := props["category"].(map[string]any)
	if !ok {
		t.Fatalf("category is %T, want map[string]any", props["category"])
	}

	anyOf, ok := category["anyOf"].([]any)
	if !ok || len(anyOf) != 2 {
		t.Fatalf("anyOf = %#v, want 2 branches", category["anyOf"])
	}

	branch, ok := anyOf[0].(map[string]any)
	if !ok {
		t.Fatalf("anyOf[0] is %T, want map[string]any", anyOf[0])
	}

	enum, ok := branch["enum"].([]string)
	if !ok {
		t.Fatalf("enum is %T, want []string", branch["enum"])
	}

	if want := []string{"Food", "Shopping"}; !slices.Equal(enum, want) {
		t.Errorf("enum = %v, want %v", enum, want)
	}

	if !reflect.DeepEqual(anyOf[1], map[string]any{"type": "null"}) {
		t.Errorf("anyOf[1] = %#v, want {type: null}", anyOf[1])
	}
}

// The schema must encode to valid JSON: the SDK marshals it before sending.
func TestSchemaEncodes(t *testing.T) {
	b, err := json.Marshal(Schema(testCategories))
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}

	var result map[string]any
	if err := json.Unmarshal(b, &result); err != nil {
		t.Fatalf("json.Unmarshal(%q) unexpected error: %v", b, err)
	}

	b2, _ := json.Marshal(Schema(testCategories))

	if !bytes.Equal(b, b2) {
		t.Errorf("marshal twice do not give same results")
	}
}
