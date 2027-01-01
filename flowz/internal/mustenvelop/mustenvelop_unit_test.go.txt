package mustenvelop_test

import . "github.com/infinity6-ai/gox/flowz/internal/mustenvelop"

import (
	"context"
	"errors"
	"testing"

	"github.com/infinity6-ai/gox/flowz/observer"
	"github.com/stretchr/testify/require"
)

func TestUnitEnvelopedError(t *testing.T) {
	type testScenario struct {
		name          string
		inputError    EnvelopedError
		expectedMsg   string
		expectedCause error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		require.Equal(t, s.expectedMsg, s.inputError.Error())
		require.Equal(t, s.expectedCause, s.inputError.Unwrap())
	}

	rootErr := errors.New("connection refused")

	t.Run("formats_with_stage_and_span_when_stage_id_present", func(t *testing.T) {
		check(t, testScenario{
			name: "With stage ID and span ID",
			inputError: EnvelopedError{
				Stage: observer.StageInfo{
					ID:    "resize_stage",
					Index: 1,
				},
				SpanID: "span_123",
				Err:    rootErr,
			},
			expectedMsg:   "[resize_stage/span_123] connection refused",
			expectedCause: rootErr,
		})
	})

	t.Run("formats_with_stage_only_when_span_id_empty", func(t *testing.T) {
		check(t, testScenario{
			name: "With stage ID only",
			inputError: EnvelopedError{
				Stage: observer.StageInfo{
					ID: "source_stage",
				},
				Err: rootErr,
			},
			expectedMsg:   "[source_stage] connection refused",
			expectedCause: rootErr,
		})
	})

	t.Run("formats_as_raw_error_when_stage_id_empty", func(t *testing.T) {
		check(t, testScenario{
			name: "Without stage ID",
			inputError: EnvelopedError{
				Err: rootErr,
			},
			expectedMsg:   "connection refused",
			expectedCause: rootErr,
		})
	})
}

func TestUnitEnvelopAndErrorf(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		// Nil error returns nil
		require.Nil(t, Envelop(context.Background(), nil))

		stage := observer.StageInfo{ID: "db_writer"}
		span := observer.NewSpan("sp_99", "", observer.SpanTypeStage, stage)
		ctx := observer.WithSpan(context.Background(), span)

		rawErr := errors.New("timeout querying postgres")
		envErr := Envelop(ctx, rawErr)
		require.Error(t, envErr)
		require.Equal(t, "[db_writer/sp_99] timeout querying postgres", envErr.Error())
		require.ErrorIs(t, envErr, rawErr)

		// Idempotency: enveloping an already enveloped error preserves origin
		doubleEnveloped := Envelop(context.Background(), envErr)
		require.Equal(t, envErr, doubleEnveloped)

		// Errorf formats and envelops
		formattedErr := Errorf(ctx, "failed after %d attempts", 3)
		require.Equal(t, "[db_writer/sp_99] failed after 3 attempts", formattedErr.Error())
	}

	t.Run("envelop_and_errorf_with_context_span", func(t *testing.T) {
		check(t, testScenario{
			name: "Context span extraction and formatting",
		})
	})
}
