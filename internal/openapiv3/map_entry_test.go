package openapiv3_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	k8syaml "sigs.k8s.io/yaml"
)

// TestSyntheticMapEntriesNotEmitted verifies that protoc's synthetic map-entry
// messages (for example FieldsEntry generated for `map<string, string> fields`)
// never leak into components.schemas, where their bare names collide with
// user-defined messages.
func TestSyntheticMapEntriesNotEmitted(t *testing.T) {
	pluginPath := "./protoc-gen-openapiv3-map-entry-test"
	buildCmd := exec.Command("go", "build", "-o", pluginPath, "../../cmd/protoc-gen-openapiv3")
	if output, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("Failed to build plugin: %v\n%s", err, output)
	}
	defer os.Remove(pluginPath)

	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			tempDir := t.TempDir()

			cmd := exec.Command("protoc",
				"--plugin=protoc-gen-openapiv3="+pluginPath,
				"--openapiv3_out="+tempDir,
				"--openapiv3_opt=format="+format,
				"--proto_path=testdata/proto",
				"--proto_path=../../proto",
				"testdata/proto/map_entry_collision.proto",
			)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("protoc failed: %v\n%s", err, output)
			}

			data, err := os.ReadFile(filepath.Join(tempDir, "DemoService.openapi."+format))
			if err != nil {
				t.Fatalf("Failed to read generated file: %v", err)
			}

			schemas := openAPISchemas(t, decodeOpenAPIDoc(t, format, data))

			// The user-defined FieldsEntry must survive intact instead of being
			// overwritten by the map field's synthetic FieldsEntry message.
			fieldsEntryProps := schemaProperties(t, requireSchema(t, schemas, "FieldsEntry"))
			if _, ok := fieldsEntryProps["customUserField"]; !ok {
				t.Errorf("FieldsEntry lost customUserField; properties = %v", fieldsEntryProps)
			}
			if _, ok := fieldsEntryProps["key"]; ok {
				t.Errorf("FieldsEntry was overwritten by the synthetic map entry; properties = %v", fieldsEntryProps)
			}

			// Synthetic entry schemas with no user-defined collision must not be emitted.
			for _, leaked := range []string{"LabelsEntry", "ItemsEntry"} {
				if _, ok := schemas[leaked]; ok {
					t.Errorf("synthetic map-entry schema %q leaked into components.schemas", leaked)
				}
			}

			// Map value messages must still be collected and referenced.
			requireSchema(t, schemas, "Item")
			containerProps := schemaProperties(t, requireSchema(t, schemas, "Container"))
			items := requireObject(t, containerProps, "items")
			additional := requireObject(t, items, "additionalProperties")
			if ref, _ := additional["$ref"].(string); ref != "#/components/schemas/Item" {
				t.Errorf("Container.items additionalProperties $ref = %q, want #/components/schemas/Item", ref)
			}
		})
	}
}

func decodeOpenAPIDoc(t *testing.T, format string, data []byte) map[string]any {
	t.Helper()

	jsonData := data
	if format == "yaml" {
		converted, err := k8syaml.YAMLToJSON(data)
		if err != nil {
			t.Fatalf("Failed to convert YAML output to JSON: %v", err)
		}
		jsonData = converted
	}

	var doc map[string]any
	if err := json.Unmarshal(jsonData, &doc); err != nil {
		t.Fatalf("Failed to decode OpenAPI document: %v", err)
	}
	return doc
}

func openAPISchemas(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()

	components := requireObject(t, doc, "components")
	return requireObject(t, components, "schemas")
}

func requireSchema(t *testing.T, schemas map[string]any, name string) map[string]any {
	t.Helper()

	if _, ok := schemas[name]; !ok {
		t.Fatalf("components.schemas.%s is missing", name)
	}
	return requireObject(t, schemas, name)
}

func schemaProperties(t *testing.T, schema map[string]any) map[string]any {
	t.Helper()
	return requireObject(t, schema, "properties")
}

func requireObject(t *testing.T, parent map[string]any, key string) map[string]any {
	t.Helper()

	raw, ok := parent[key]
	if !ok {
		t.Fatalf("key %q is missing from %v", key, parent)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("key %q is %T, want object", key, raw)
	}
	return obj
}
