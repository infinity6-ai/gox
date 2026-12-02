package schemamold_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/schemamold"
	"github.com/infinity6-ai/gox/schemaz/typeastz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

type externalCustomType struct {
	Value string
}

func TestUnitParserInstanceAndAddKnownType(t *testing.T) {
	ctx := t.Context()

	parser := schemamold.New().AddKnownType(externalCustomType{}, "MyCustomJsString")

	var val externalCustomType
	schema := &schemaz.Schema{
		Object: func(_ bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"custom_field": {
					Field: func() any { return &val },
				},
			}
		},
	}

	td, _ := parser.ParseSchema(ctx, "testCustom", schema)
	require.NotNil(t, td)
	require.Len(t, td.Properties.All(), 1)
	require.Equal(t, "custom_field", td.Properties.All()[0].Name)
	require.Equal(t, "MyCustomJsString", td.Properties.All()[0].Typ)
}

func TestUnitDescHelpers(t *testing.T) {
	d := &schemaz.Desc{
		Name:    "TestName",
		Summary: "TestSummary",
	}
	require.Equal(t, "TestName", schemamold.DescName(d))
	require.Equal(t, "TestSummary", schemamold.DescSummary(d))
	require.Equal(t, "", schemamold.DescName(nil))
	require.Equal(t, "", schemamold.DescSummary(nil))
}

func TestUnitParseSchemaNestedObject(t *testing.T) {
	ctx := t.Context()
	var s string
	schema := &schemaz.Schema{
		Object: func(_ bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"params": {
					Object: func(_ bool) map[string]*schemaz.Schema {
						return map[string]*schemaz.Schema{
							"min": {Field: func() any { return &s }},
						}
					},
				},
			}
		},
	}

	parser := schemamold.New()
	td, tds := parser.ParseSchema(ctx, "in", schema)
	require.Equal(t, "inParams", td.Properties.All()[0].Typ, "nested object must be typed, not a bare object")

	var found bool
	for _, d := range tds.All() {
		if d.Head.Name == "inParams" {
			found = true
			require.Equal(t, "string", d.Properties.All()[0].Typ)
		}
	}
	require.True(t, found)
}

type sampleCustomEnum int

func (sampleCustomEnum) JSTypedef() (*typeastz.Typedef, *typeastz.Typedefs) {
	ref := &typeastz.Typedef{
		Head: &typeastz.Tuple{
			Typ:   "SampleCustomEnum",
			GoTyp: "sampleCustomEnum",
		},
	}
	def := &typeastz.Typedef{
		Head: &typeastz.Tuple{
			Name:  "SampleCustomEnum",
			Typ:   "1 | 2 | 4 | number",
			GoTyp: "sampleCustomEnum",
		},
	}
	tds := typeastz.NewTypedefs([]*typeastz.Typedef{def})
	return ref, &tds
}

func TestUnitParseSchemaCustomType(t *testing.T) {
	ctx := t.Context()
	var g sampleCustomEnum
	schema := &schemaz.Schema{
		Object: func(_ bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"custom_enum": {
					Field: func() any { return &g },
				},
			}
		},
	}

	parser := schemamold.New()
	td, tds := parser.ParseSchema(ctx, "testReq", schema)
	require.NotNil(t, td)
	require.Equal(t, "SampleCustomEnum", td.Properties.All()[0].Typ)
	require.Equal(t, typeastz.JsonTypNumber, td.Properties.All()[0].JsonTyp)

	var found bool
	for _, d := range tds.All() {
		if d.Head.Name == "SampleCustomEnum" {
			found = true
			require.Equal(t, "1 | 2 | 4 | number", d.Head.Typ)
			require.Equal(t, "sampleCustomEnum", d.Head.GoTyp)
			require.Equal(t, typeastz.JsonTypNumber, d.Head.JsonTyp)
		}
	}
	require.True(t, found)
}

func TestUnitParseSchemaJsonTyp(t *testing.T) {
	ctx := t.Context()

	var strVal string
	var numVal int64
	var boolVal bool
	var sliceVal []string
	var mapVal map[string]int

	schema := &schemaz.Schema{
		Object: func(_ bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"str_field":   {Field: func() any { return &strVal }},
				"num_field":   {Field: func() any { return &numVal }},
				"bool_field":  {Field: func() any { return &boolVal }},
				"slice_field": {Field: func() any { return &sliceVal }},
				"map_field":   {Field: func() any { return &mapVal }},
			}
		},
	}

	parser := schemamold.New()
	td, _ := parser.ParseSchema(ctx, "sampleReq", schema)
	require.NotNil(t, td)
	require.Equal(t, typeastz.JsonTypObject, td.Head.JsonTyp)

	propMap := make(map[string]typeastz.Tuple)
	for _, p := range td.Properties.All() {
		propMap[p.Name] = p
	}

	require.Equal(t, typeastz.JsonTypString, propMap["str_field"].JsonTyp)
	require.Equal(t, typeastz.JsonTypNumber, propMap["num_field"].JsonTyp)
	require.Equal(t, typeastz.JsonTypBoolean, propMap["bool_field"].JsonTyp)
	require.Equal(t, typeastz.JsonTypArray, propMap["slice_field"].JsonTyp)
	require.Equal(t, typeastz.JsonTypObject, propMap["map_field"].JsonTyp)
}
