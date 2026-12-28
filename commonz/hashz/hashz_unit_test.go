package hashz_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/infinity6-ai/gox/commonz/hashz"
)

type customHasher struct {
	customID uint64
}

func (c customHasher) Hash64() uint64 {
	return c.customID
}

type testUserData struct {
	ID       string
	Age      int
	Score    float64
	Tags     []string
	secretPw string // unexported field
}

func TestUnitHashzCompute(t *testing.T) {
	type testScenario struct {
		name      string
		inputA    any
		inputB    any
		wantEqual bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ha := hashz.Compute(s.inputA)
		hb := hashz.Compute(s.inputB)
		if s.wantEqual {
			require.Equal(t, ha, hb, "hashes should be equal")
		} else {
			require.NotEqual(t, ha, hb, "hashes should differ")
		}
	}

	t.Run("Primitive strings equal", func(t *testing.T) {
		check(t, testScenario{
			inputA:    "hello world",
			inputB:    "hello world",
			wantEqual: true,
		})
	})

	t.Run("Primitive strings differ", func(t *testing.T) {
		check(t, testScenario{
			inputA:    "hello world",
			inputB:    "hello world!",
			wantEqual: false,
		})
	})

	t.Run("Integers of different signed types with same value have equal hash", func(t *testing.T) {
		check(t, testScenario{
			inputA:    int(42),
			inputB:    int64(42),
			wantEqual: true,
		})
	})

	t.Run("Float canonicalization treats negative zero and positive zero equally", func(t *testing.T) {
		check(t, testScenario{
			inputA:    0.0,
			inputB:    -0.0,
			wantEqual: true,
		})
	})

	t.Run("NaN values produce equal canonical hash", func(t *testing.T) {
		check(t, testScenario{
			inputA:    math.NaN(),
			inputB:    math.NaN(),
			wantEqual: true,
		})
	})

	t.Run("Custom Hasher64 interface is respected", func(t *testing.T) {
		check(t, testScenario{
			inputA:    customHasher{customID: 12345},
			inputB:    customHasher{customID: 12345},
			wantEqual: true,
		})
	})

	t.Run("Custom Hasher64 with different IDs differ", func(t *testing.T) {
		check(t, testScenario{
			inputA:    customHasher{customID: 12345},
			inputB:    customHasher{customID: 99999},
			wantEqual: false,
		})
	})

	t.Run("Unexported struct fields are ignored", func(t *testing.T) {
		u1 := testUserData{
			ID:       "user-1",
			Age:      30,
			Score:    99.5,
			Tags:     []string{"admin", "staff"},
			secretPw: "passwordA",
		}
		u2 := testUserData{
			ID:       "user-1",
			Age:      30,
			Score:    99.5,
			Tags:     []string{"admin", "staff"},
			secretPw: "passwordB", // Different unexported field
		}
		check(t, testScenario{
			inputA:    u1,
			inputB:    u2,
			wantEqual: true,
		})
	})

	t.Run("Map insertion order does not affect hash (deterministic cross-process)", func(t *testing.T) {
		m1 := map[string]int{"alpha": 1, "beta": 2, "gamma": 3, "delta": 4}
		m2 := map[string]int{"delta": 4, "gamma": 3, "alpha": 1, "beta": 2}
		check(t, testScenario{
			inputA:    m1,
			inputB:    m2,
			wantEqual: true,
		})
	})

	t.Run("Byte slices equal", func(t *testing.T) {
		check(t, testScenario{
			inputA:    []byte("stream data"),
			inputB:    []byte("stream data"),
			wantEqual: true,
		})
	})
}

func TestUnitHashzNonDeterministic(t *testing.T) {
	type testScenario struct {
		input       any
		errContains string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		_, err := hashz.ComputeE(s.input)
		require.Error(t, err)
		require.ErrorIs(t, err, hashz.ErrNonDeterministic)
		if s.errContains != "" {
			require.Contains(t, err.Error(), s.errContains)
		}

		require.Panics(t, func() {
			hashz.Compute(s.input)
		})
	}

	t.Run("Struct with func field fails", func(t *testing.T) {
		type withFunc struct {
			Name string
			Fn   func()
		}
		check(t, testScenario{
			input:       withFunc{Name: "test", Fn: func() {}},
			errContains: "Fn",
		})
	})

	t.Run("Struct with chan field fails", func(t *testing.T) {
		type withChan struct {
			Ch chan int
		}
		check(t, testScenario{
			input:       withChan{Ch: make(chan int)},
			errContains: "Ch",
		})
	})

	t.Run("Map with pointer keys fails", func(t *testing.T) {
		m := make(map[*int]string)
		x := 10
		m[&x] = "val"
		check(t, testScenario{
			input: m,
		})
	})
}

func TestUnitHashzBucket(t *testing.T) {
	type testScenario struct {
		hash       uint64
		numBuckets int
		wantPanic  bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		if s.wantPanic {
			require.Panics(t, func() {
				hashz.Bucket(s.hash, s.numBuckets)
			})
			return
		}
		bucket := hashz.Bucket(s.hash, s.numBuckets)
		require.GreaterOrEqual(t, bucket, 0)
		require.Less(t, bucket, s.numBuckets)
	}

	t.Run("Valid bucket within range", func(t *testing.T) {
		check(t, testScenario{
			hash:       hashz.Compute("test-key"),
			numBuckets: 10,
		})
	})

	t.Run("Single bucket always returns 0", func(t *testing.T) {
		b := hashz.Bucket(hashz.Compute("anything"), 1)
		require.Equal(t, 0, b)
	})

	t.Run("Zero or negative numBuckets panics", func(t *testing.T) {
		check(t, testScenario{
			hash:       12345,
			numBuckets: 0,
			wantPanic:  true,
		})
	})
}

func TestUnitHashzCompare(t *testing.T) {
	type testScenario struct {
		a    string
		b    string
		want int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got := hashz.Compare(s.a, s.b)
		require.Equal(t, s.want, got)
	}

	t.Run("Identical elements return 0", func(t *testing.T) {
		check(t, testScenario{
			a:    "same",
			b:    "same",
			want: 0,
		})
	})
}
