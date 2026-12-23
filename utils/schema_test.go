package utils

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestComposeJSONSchemaValid(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal([]byte(ComposeJSONSchema()), &m); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	if m["$schema"] == nil {
		t.Error("missing $schema")
	}
	props, ok := m["properties"].(map[string]any)
	if !ok {
		t.Fatal("missing properties object")
	}
	if props["services"] == nil || props["db_services"] == nil {
		t.Error("schema missing top-level services/db_services")
	}
}

func yamlFieldNames(t reflect.Type) []string {
	var names []string
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}
	return names
}

func TestSchemaNamesEveryRunnerField(t *testing.T) {
	var schema struct {
		Definitions struct {
			Runner struct {
				OneOf []struct {
					Properties map[string]any `json:"properties"`
				} `json:"oneOf"`
			} `json:"runner"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal([]byte(ComposeJSONSchema()), &schema); err != nil {
		t.Fatal(err)
	}
	properties := map[string]any{}
	for _, shape := range schema.Definitions.Runner.OneOf {
		for name, value := range shape.Properties {
			properties[name] = value
		}
	}
	for _, name := range yamlFieldNames(reflect.TypeOf(Runner{})) {
		if _, ok := properties[name]; !ok {
			t.Errorf("runner.%s is a compose field the schema does not name, so an editor or an agent reads it as a mistake", name)
		}
	}
}
