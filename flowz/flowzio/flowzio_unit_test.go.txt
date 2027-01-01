package flowzio_test

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziogzip"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziondjson"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/stretchr/testify/require"
)

type sampleEvent struct {
	Event string `json:"event"`
	Count int    `json:"count"`
}

func TestUnitPipeIOSerializerDeserializer(t *testing.T) {
	type testScenario struct {
		name   string
		events []sampleEvent
	}

	check := func(t *testing.T, s testScenario) {
		ctx := context.Background()

		// 1. Create Serializer with NDJSON encoder and Gzip decorator
		serializer := flowzio.NewSerial(
			flowziondjson.Encoder[sampleEvent](),
			flowziogzip.WriterDecorator(),
		)

		// 2. Source
		cursor := 0
		source := func(ctx context.Context, values []sampleEvent) (int, error) {
			if cursor >= len(s.events) {
				return 0, io.EOF
			}
			n := copy(values, s.events[cursor:])
			cursor += n
			if cursor >= len(s.events) {
				return n, io.EOF
			}
			return n, nil
		}

		var wire bytes.Buffer
		err := serializer.Serial(ctx, source, &wire)
		require.NoError(t, err)

		// Check Gzip magic header bytes
		data := wire.Bytes()
		require.GreaterOrEqual(t, len(data), 2)
		require.Equal(t, []byte{0x1F, 0x8B}, data[:2])

		// 3. Create Deserializer with NDJSON decoder and Gunzip decorator
		deserializer := flowzio.NewDeserial(
			flowziondjson.Decoder[sampleEvent](),
			flowziogzip.ReaderDecorator(),
		)

		stream, err := deserializer.Deserial(bytes.NewReader(data))
		require.NoError(t, err)
		defer stream.Close()

		var decoded []sampleEvent
		readBuf := make([]sampleEvent, 2)
		for {
			n, rErr := stream.Read(ctx, readBuf)
			if n > 0 {
				decoded = append(decoded, readBuf[:n]...)
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}
		require.Equal(t, s.events, decoded)
	}

	t.Run("round_trip_gzip_ndjson", func(t *testing.T) {
		check(t, testScenario{
			name: "3 events through gzip and ndjson",
			events: []sampleEvent{
				{Event: "login", Count: 1},
				{Event: "click", Count: 42},
				{Event: "logout", Count: 1},
			},
		})
	})
}

func TestUnitPipeIORegistryByExt(t *testing.T) {
	type testScenario struct {
		name       string
		path       string
		expectGzip bool
		expectErr  bool
	}

	check := func(t *testing.T, s testScenario) {
		ctx := context.Background()

		serial, err := flowzio.ByExt[sampleEvent](nil, s.path)
		if s.expectErr {
			require.Error(t, err)
			return
		}
		require.NoError(t, err)
		require.NotNil(t, serial)
		require.NotNil(t, serial.Serializer)
		require.NotNil(t, serial.Deserializer)

		// Verify round-trip serialization through resolved Serial[T]
		events := []sampleEvent{
			{Event: "click", Count: 10},
		}

		cursor := 0
		source := func(ctx context.Context, values []sampleEvent) (int, error) {
			if cursor >= len(events) {
				return 0, io.EOF
			}
			n := copy(values, events[cursor:])
			cursor += n
			return n, io.EOF
		}

		var buf bytes.Buffer
		err = serial.Serializer.Serial(ctx, source, &buf)
		require.NoError(t, err)

		if s.expectGzip {
			require.GreaterOrEqual(t, len(buf.Bytes()), 2)
			require.Equal(t, []byte{0x1F, 0x8B}, buf.Bytes()[:2])
		}

		stream, err := serial.Deserializer.Deserial(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		defer stream.Close()

		var decoded []sampleEvent
		readBuf := make([]sampleEvent, 2)
		for {
			n, rErr := stream.Read(ctx, readBuf)
			if n > 0 {
				decoded = append(decoded, readBuf[:n]...)
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}
		require.Equal(t, events, decoded)
	}

	t.Run("json_gz", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve .json.gz",
			path:       "events.json.gz",
			expectGzip: true,
			expectErr:  false,
		})
	})

	t.Run("ndjson_gz", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve .ndjson.gz",
			path:       "data/metrics.ndjson.gz",
			expectGzip: true,
			expectErr:  false,
		})
	})

	t.Run("plain_json", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve plain .json",
			path:       "data/users.json",
			expectGzip: false,
			expectErr:  false,
		})
	})

	t.Run("plain_csv", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve plain .csv",
			path:       "data/events.csv",
			expectGzip: false,
			expectErr:  false,
		})
	})

	t.Run("csv_gz", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve .csv.gz",
			path:       "data/events.csv.gz",
			expectGzip: true,
			expectErr:  false,
		})
	})

	t.Run("plain_tsv", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve plain .tsv",
			path:       "data/events.tsv",
			expectGzip: false,
			expectErr:  false,
		})
	})

	t.Run("direct_format_name", func(t *testing.T) {
		check(t, testScenario{
			name:       "resolve format name ndjson",
			path:       "ndjson",
			expectGzip: false,
			expectErr:  false,
		})
	})

	t.Run("unknown_extension", func(t *testing.T) {
		check(t, testScenario{
			name:      "unknown extension fails",
			path:      "file.unknown_ext",
			expectErr: true,
		})
	})
}

func TestUnitPipeIOForceOverride(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		// Custom forced serial
		forced := &flowzio.Serial[sampleEvent]{
			Serializer:   flowzio.NewSerial(flowziondjson.Encoder[sampleEvent]()),
			Deserializer: flowzio.NewDeserial(flowziondjson.Decoder[sampleEvent]()),
		}

		// Passing forced should return it regardless of the filename
		res, err := flowzio.ByExt(forced, "irrelevant_path.xyz")
		require.NoError(t, err)
		require.Same(t, forced, res)

		mustRes := flowzio.MustByExt(forced, "irrelevant_path.xyz")
		require.Same(t, forced, mustRes)
	}

	t.Run("force_override_short_circuits", func(t *testing.T) {
		check(t, testScenario{name: "force non-nil"})
	})
}

func TestUnitPipeIOCustomRegistration(t *testing.T) {
	type customItem struct {
		Value string
	}

	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		ctx := context.Background()

		// 1. Register a custom coder
		customCoder := &flowziospec.Coder[customItem]{
			Encoder: func(ctx context.Context, source flowziospec.Source[customItem], w io.Writer) error {
				buf := make([]customItem, 1)
				for {
					n, err := source(ctx, buf)
					if n > 0 {
						if _, writeErr := w.Write([]byte("ITEM:" + buf[0].Value + "\n")); writeErr != nil {
							return writeErr
						}
					}
					if err != nil {
						if err == io.EOF {
							return nil
						}
						return err
					}
				}
			},
			Decoder: func(r io.Reader) (flowziospec.StreamDecoder[customItem], error) {
				data, err := io.ReadAll(r)
				if err != nil {
					return nil, err
				}
				raw := string(data)
				// Strip ITEM: and \n
				if len(raw) >= 6 && raw[:5] == "ITEM:" {
					raw = raw[5 : len(raw)-1]
				}
				return &customItemStream[customItem]{val: customItem{Value: raw}}, nil
			},
		}

		flowzio.RegisterCoder[customItem]("mycustom", customCoder)

		retrievedCoder, err := flowzio.GetCoderByName[customItem]("mycustom")
		require.NoError(t, err)
		require.NotNil(t, retrievedCoder)

		mustRetrievedCoder := flowzio.MustGetCoderByName[customItem]("mycustom")
		require.NotNil(t, mustRetrievedCoder)

		// 2. Register a custom decorator (attaches and strips a 7-byte header)
		customDecorator := &flowziospec.Decorator{
			Writer: func(w io.Writer) (io.WriteCloser, error) {
				if _, err := w.Write([]byte("HEADER\n")); err != nil {
					return nil, err
				}
				return struct {
					io.Writer
					io.Closer
				}{Writer: w, Closer: io.NopCloser(nil)}, nil
			},
			Reader: func(r io.Reader) (io.Reader, error) {
				header := make([]byte, 7)
				if _, err := io.ReadFull(r, header); err != nil {
					return nil, err
				}
				require.Equal(t, []byte("HEADER\n"), header)
				return r, nil
			},
		}

		flowzio.RegisterDecorator("mydec", customDecorator)

		retrievedDec, err := flowzio.GetDecoratorByName("mydec")
		require.NoError(t, err)
		require.NotNil(t, retrievedDec)

		mustRetrievedDec := flowzio.MustGetDecoratorByName("mydec")
		require.NotNil(t, mustRetrievedDec)

		// 3. Resolve both combined via ByExt: .mycustom.mydec
		serial, err := flowzio.ByExt[customItem](nil, "data.mycustom.mydec")
		require.NoError(t, err)
		require.NotNil(t, serial)

		// 4. Test end-to-end round trip through registered decorator + coder
		original := customItem{Value: "hello_custom"}
		emitted := false
		source := func(ctx context.Context, values []customItem) (int, error) {
			if emitted {
				return 0, io.EOF
			}
			values[0] = original
			emitted = true
			return 1, io.EOF
		}

		var wire bytes.Buffer
		err = serial.Serializer.Serial(ctx, source, &wire)
		require.NoError(t, err)

		// Verify wire data has both the decorator HEADER\n and coder ITEM:...
		require.Contains(t, wire.String(), "HEADER\n")
		require.Contains(t, wire.String(), "ITEM:hello_custom\n")

		stream, err := serial.Deserializer.Deserial(bytes.NewReader(wire.Bytes()))
		require.NoError(t, err)
		defer stream.Close()

		decoded := make([]customItem, 1)
		n, err := stream.Read(ctx, decoded)
		if err != io.EOF {
			require.NoError(t, err)
		}
		require.Equal(t, 1, n)
		require.Equal(t, original, decoded[0])
	}

	t.Run("custom_decorator_and_coder_registration", func(t *testing.T) {
		check(t, testScenario{name: "register, retrieve, and round-trip custom decorator and coder"})
	})
}

type customItemStream[T any] struct {
	val  T
	done bool
}

func (s *customItemStream[T]) Read(ctx context.Context, values []T) (int, error) {
	if s.done || len(values) == 0 {
		return 0, io.EOF
	}
	values[0] = s.val
	s.done = true
	return 1, io.EOF
}

func (s *customItemStream[T]) Close() error {
	return nil
}

func TestUnitPipeIORegistryErrors(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		// 1. Missing decorator
		_, err := flowzio.GetDecoratorByName("non_existent_decorator")
		require.Error(t, err)
		require.Panics(t, func() {
			flowzio.MustGetDecoratorByName("non_existent_decorator")
		})

		// 2. Missing coder
		_, err = flowzio.GetCoderByName[sampleEvent]("non_existent_coder")
		require.Error(t, err)
		require.Panics(t, func() {
			flowzio.MustGetCoderByName[sampleEvent]("non_existent_coder")
		})

		// 3. Nil registrations
		require.Panics(t, func() {
			flowzio.RegisterDecorator("bad_dec", nil)
		})
		require.Panics(t, func() {
			flowzio.RegisterCoder[sampleEvent]("bad_coder", nil)
		})

		// 4. Empty name in ByExt
		_, err = flowzio.ByExt[sampleEvent](nil, "")
		require.Error(t, err)
	}

	t.Run("registry_error_and_panic_paths", func(t *testing.T) {
		check(t, testScenario{name: "verify error returns and panic invariants on invalid registry lookups"})
	})
}

type trackCloser struct {
	io.Reader
	closed bool
}

func (tc *trackCloser) Close() error {
	tc.closed = true
	return nil
}

type trackWriteCloser struct {
	io.Writer
	closed bool
}

func (twc *trackWriteCloser) Close() error {
	twc.closed = true
	return nil
}

func TestUnitPipeIODeferzDecoratorCleanup(t *testing.T) {
	t.Run("deserializer_decorator_wrap_error_closes_earlier_decorator", func(t *testing.T) {
		tc := &trackCloser{Reader: bytes.NewReader([]byte("test"))}
		dec1 := func(r io.Reader) (io.Reader, error) {
			return tc, nil
		}
		dec2 := func(r io.Reader) (io.Reader, error) {
			return nil, io.ErrUnexpectedEOF
		}

		decoder := func(r io.Reader) (flowziospec.StreamDecoder[string], error) {
			return nil, nil
		}

		deserial := flowzio.NewDeserial(decoder, dec1, dec2)
		stream, err := deserial.Deserial(bytes.NewReader([]byte("data")))
		require.Error(t, err)
		require.Nil(t, stream)
		require.True(t, tc.closed, "must close earlier decorator reader on subsequent decorator wrap failure")
	})

	t.Run("deserializer_decoder_error_closes_decorator", func(t *testing.T) {
		tc := &trackCloser{Reader: bytes.NewReader([]byte("test"))}
		dec := func(r io.Reader) (io.Reader, error) {
			return tc, nil
		}

		decoder := func(r io.Reader) (flowziospec.StreamDecoder[string], error) {
			return nil, io.ErrClosedPipe
		}

		deserial := flowzio.NewDeserial(decoder, dec)
		stream, err := deserial.Deserial(bytes.NewReader([]byte("data")))
		require.Error(t, err)
		require.Nil(t, stream)
		require.True(t, tc.closed, "must close decorator reader when decoder returns error")
	})

	t.Run("serializer_decorator_wrap_error_closes_earlier_decorator", func(t *testing.T) {
		twc := &trackWriteCloser{Writer: &bytes.Buffer{}}
		dec1 := func(w io.Writer) (io.WriteCloser, error) {
			return twc, nil
		}
		dec2 := func(w io.Writer) (io.WriteCloser, error) {
			return nil, io.ErrUnexpectedEOF
		}

		encoder := func(ctx context.Context, src flowziospec.Source[string], w io.Writer) error {
			return nil
		}

		serial := flowzio.NewSerial(encoder, dec1, dec2)
		source := func(ctx context.Context, out []string) (int, error) {
			return 0, io.EOF
		}
		var buf bytes.Buffer
		err := serial.Serial(context.Background(), source, &buf)
		require.Error(t, err)
		require.True(t, twc.closed, "deferz must close earlier decorator writer on subsequent decorator wrap failure")
	})

	t.Run("serializer_encoder_error_closes_decorator", func(t *testing.T) {
		twc := &trackWriteCloser{Writer: &bytes.Buffer{}}
		dec := func(w io.Writer) (io.WriteCloser, error) {
			return twc, nil
		}

		encoder := func(ctx context.Context, src flowziospec.Source[string], w io.Writer) error {
			return io.ErrClosedPipe
		}

		serial := flowzio.NewSerial(encoder, dec)
		source := func(ctx context.Context, out []string) (int, error) {
			return 0, io.EOF
		}
		var buf bytes.Buffer
		err := serial.Serial(context.Background(), source, &buf)
		require.Error(t, err)
		require.True(t, twc.closed, "deferz must close decorator writer when encoder returns error")
	})
}
