package reflectz_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/infinity6-ai/gox/commonz/reflectz"
)

type samplePerson struct {
	Name    string
	Age     int
	secret  string // unexported, must be skipped
	Address *sampleAddress
}

type sampleAddress struct {
	City string
}

type recursiveNode struct {
	Value string
	Next  *recursiveNode
}

func TestUnitReflectzWalk(t *testing.T) {
	type testScenario struct {
		input       any
		expectedLog []string
		expectErr   bool
		errContains string
		customWalk  func(t *testing.T, v any)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		if s.customWalk != nil {
			s.customWalk(t, s.input)
			return
		}

		var log []string
		err := reflectz.Walk(s.input, func(entry reflectz.Entry) error {
			switch entry.Kind {
			case reflectz.KindFieldStart:
				log = append(log, "FieldStart:"+entry.FieldName)
			case reflectz.KindFieldEnd:
				log = append(log, "FieldEnd:"+entry.FieldName)
			case reflectz.KindStructStart:
				log = append(log, "StructStart")
			case reflectz.KindStructEnd:
				log = append(log, "StructEnd")
			case reflectz.KindLeaf:
				log = append(log, "Leaf:"+entry.Value.Kind().String())
			case reflectz.KindNil:
				log = append(log, "Nil")
			case reflectz.KindSliceStart:
				log = append(log, "SliceStart")
			case reflectz.KindSliceEnd:
				log = append(log, "SliceEnd")
			case reflectz.KindMapKey:
				log = append(log, "MapKey:"+entry.Value.String())
			}
			return nil
		})

		if s.expectErr {
			require.Error(t, err)
			if s.errContains != "" {
				require.Contains(t, err.Error(), s.errContains)
			}
			return
		}
		require.NoError(t, err)
		if s.expectedLog != nil {
			require.Equal(t, s.expectedLog, log)
		}
	}

	t.Run("Primitive leaf value", func(t *testing.T) {
		check(t, testScenario{
			input:       "hello",
			expectedLog: []string{"Leaf:string"},
		})
	})

	t.Run("Nil interface and pointer", func(t *testing.T) {
		var ptr *sampleAddress
		check(t, testScenario{
			input:       ptr,
			expectedLog: []string{"Nil"},
		})
	})

	t.Run("Struct skips unexported fields and walks exported fields in order", func(t *testing.T) {
		p := samplePerson{
			Name:   "Alice",
			Age:    30,
			secret: "classified",
			Address: &sampleAddress{
				City: "Zurich",
			},
		}
		check(t, testScenario{
			input: p,
			expectedLog: []string{
				"StructStart",
				"FieldStart:Name",
				"Leaf:string",
				"FieldEnd:Name",
				"FieldStart:Age",
				"Leaf:int",
				"FieldEnd:Age",
				"FieldStart:Address",
				"StructStart",
				"FieldStart:City",
				"Leaf:string",
				"FieldEnd:City",
				"StructEnd",
				"FieldEnd:Address",
				"StructEnd",
			},
		})
	})

	t.Run("Map keys are traversed in deterministic sorted order regardless of insertion", func(t *testing.T) {
		check(t, testScenario{
			customWalk: func(t *testing.T, _ any) {
				m1 := map[string]int{"z": 1, "a": 2, "m": 3}
				m2 := map[string]int{"a": 2, "m": 3, "z": 1}

				collectKeys := func(m any) []string {
					var keys []string
					err := reflectz.Walk(m, func(entry reflectz.Entry) error {
						if entry.Kind == reflectz.KindMapKey {
							keys = append(keys, entry.Value.String())
						}
						return nil
					})
					require.NoError(t, err)
					return keys
				}

				require.Equal(t, []string{"a", "m", "z"}, collectKeys(m1))
				require.Equal(t, []string{"a", "m", "z"}, collectKeys(m2))
			},
		})
	})

	t.Run("Pointer cycle returns ErrCycleDetected", func(t *testing.T) {
		n1 := &recursiveNode{Value: "1"}
		n2 := &recursiveNode{Value: "2"}
		n1.Next = n2
		n2.Next = n1 // Cycle

		check(t, testScenario{
			input:       n1,
			expectErr:   true,
			errContains: reflectz.ErrCycleDetected.Error(),
		})
	})

	t.Run("SkipChildren aborts descending into struct", func(t *testing.T) {
		p := samplePerson{
			Name: "Bob",
			Age:  25,
		}
		var visitedFields []string
		err := reflectz.Walk(p, func(entry reflectz.Entry) error {
			if entry.Kind == reflectz.KindStructStart {
				return reflectz.SkipChildren
			}
			if entry.Kind == reflectz.KindFieldStart {
				visitedFields = append(visitedFields, entry.FieldName)
			}
			return nil
		})
		require.NoError(t, err)
		require.Empty(t, visitedFields)
	})

	t.Run("Entry.Path and Entry.Parent reconstruct full breadcrumb hierarchy", func(t *testing.T) {
		type department struct {
			Name      string
			Employees []samplePerson
		}
		dept := department{
			Name: "Engineering",
			Employees: []samplePerson{
				{
					Name: "Dave",
					Address: &sampleAddress{
						City: "Geneva",
					},
				},
			},
		}

		var cityPath string
		var cityParentField string
		err := reflectz.Walk(dept, func(entry reflectz.Entry) error {
			if entry.Kind == reflectz.KindLeaf && entry.Value.Kind() == reflect.String && entry.Value.String() == "Geneva" {
				cityPath = entry.Path()
				if entry.Parent != nil {
					cityParentField = entry.Parent.FieldName
				}
			}
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, "Employees[0].Address.City", cityPath)
		require.Equal(t, "City", cityParentField)
	})

	t.Run("Entry.Deterministic flags non-deterministic types and map keys", func(t *testing.T) {
		type invalidData struct {
			Callback func()
			Queue    chan int
			PtrMap   map[*int]string
			ValidStr string
		}

		v := invalidData{
			Callback: func() {},
			Queue:    make(chan int),
			PtrMap:   map[*int]string{},
			ValidStr: "stable",
		}

		detMap := make(map[string]bool)
		err := reflectz.Walk(v, func(entry reflectz.Entry) error {
			if entry.Kind == reflectz.KindFieldStart {
				detMap[entry.FieldName] = entry.Deterministic
			}
			return nil
		})
		require.NoError(t, err)
		require.False(t, detMap["Callback"], "func should be non-deterministic")
		require.False(t, detMap["Queue"], "chan should be non-deterministic")
		require.False(t, detMap["PtrMap"], "map with pointer key should be non-deterministic")
		require.True(t, detMap["ValidStr"], "string should be deterministic")
	})
}

func TestUnitReflectzCompareValues(t *testing.T) {
	type testScenario struct {
		a    any
		b    any
		want int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		va := reflect.ValueOf(s.a)
		vb := reflect.ValueOf(s.b)
		got := reflectz.CompareValues(va, vb)
		require.Equal(t, s.want, got)
	}

	t.Run("Equal strings return 0", func(t *testing.T) {
		check(t, testScenario{
			a:    "apple",
			b:    "apple",
			want: 0,
		})
	})

	t.Run("Lesser string returns -1", func(t *testing.T) {
		check(t, testScenario{
			a:    "apple",
			b:    "banana",
			want: -1,
		})
	})

	t.Run("Greater int returns 1", func(t *testing.T) {
		check(t, testScenario{
			a:    100,
			b:    50,
			want: 1,
		})
	})

	t.Run("Equal floats including positive and negative zero return 0", func(t *testing.T) {
		check(t, testScenario{
			a:    0.0,
			b:    -0.0,
			want: 0,
		})
	})

	t.Run("NaN comparisons return 0", func(t *testing.T) {
		check(t, testScenario{
			a:    math.NaN(),
			b:    math.NaN(),
			want: 0,
		})
	})

	t.Run("Structs compared by exported fields", func(t *testing.T) {
		type point struct {
			X int
			Y int
		}
		check(t, testScenario{
			a:    point{X: 1, Y: 2},
			b:    point{X: 1, Y: 3},
			want: -1,
		})
	})
}
