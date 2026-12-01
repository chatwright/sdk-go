package schemagen

import (
	"bytes"
	jsonv1 "encoding/json"
	"testing"

	"github.com/invopop/jsonschema"
)

func TestSchemaMarshalLegacyCompatibility(t *testing.T) {
	generated, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	for name, schema := range map[string]*jsonschema.Schema{
		"generated":                 generated,
		"nil":                       nil,
		"custom marshaler and maps": {Extras: map[string]any{"z": []string(nil), "a": map[string]any{"html": "<>&\u2028\u2029\xff", "nil": map[string]string(nil)}}},
	} {
		t.Run(name, func(t *testing.T) {
			legacy, err := jsonv1.MarshalIndent(schema, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got, err := Marshal(schema)
			if err != nil {
				t.Fatal(err)
			}
			want := append(legacy, '\n')
			if !bytes.Equal(got, want) {
				t.Fatalf("schema bytes changed\ngot: %s\nwant: %s", got, want)
			}
		})
	}
}
