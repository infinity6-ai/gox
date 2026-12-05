package linewriterchannelz_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/infinity6-ai/gox/commonz/constraintz/linez"
	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz/linewriterchannelz"
	"github.com/stretchr/testify/require"
)

func TestUnitLineWriterChannel(t *testing.T) {
	type testScenario struct {
		name string
		fn   func(t *testing.T)
	}

	scenarios := []testScenario{
		{
			name: "Single writer lifecycle emits Open, Line, and Close",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](10)
				defer func() {
					require.NoError(t, hub.Close())
				}()

				w, err := hub.NewWriter("writer-1")
				require.NoError(t, err)
				require.NotNil(t, w)

				n, err := w.Write([]byte("line one\n"))
				require.NoError(t, err)
				require.Equal(t, 9, n)

				require.NoError(t, w.Close())

				// Drain events from channel
				events := hub.Channel()

				e1 := <-events
				require.Equal(t, linewriterchannelz.EventWriterOpen, e1.Type)
				require.Equal(t, "writer-1", e1.State)
				require.Equal(t, w, e1.Writer)

				e2 := <-events
				require.Equal(t, linewriterchannelz.EventLine, e2.Type)
				require.Equal(t, "writer-1", e2.State)
				require.Equal(t, &linez.Line{Line: "line one", Incomplete: false}, e2.Line)

				e3 := <-events
				require.Equal(t, linewriterchannelz.EventWriterClose, e3.Type)
				require.Equal(t, "writer-1", e3.State)
			},
		},
		{
			name: "Multiple writers multiplex into same channel",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](20)

				wStdout, err := hub.NewWriter("stdout")
				require.NoError(t, err)

				wStderr, err := hub.NewWriter("stderr")
				require.NoError(t, err)

				_, err = wStdout.Write([]byte("hello stdout\n"))
				require.NoError(t, err)

				_, err = wStderr.Write([]byte("hello stderr\n"))
				require.NoError(t, err)

				require.NoError(t, wStdout.Close())
				require.NoError(t, wStderr.Close())
				require.NoError(t, hub.Close())

				var collected []linewriterchannelz.Event[string]
				for event := range hub.Channel() {
					collected = append(collected, event)
				}

				require.Len(t, collected, 6)
				require.Equal(t, linewriterchannelz.EventWriterOpen, collected[0].Type)
				require.Equal(t, "stdout", collected[0].State)

				require.Equal(t, linewriterchannelz.EventWriterOpen, collected[1].Type)
				require.Equal(t, "stderr", collected[1].State)

				require.Equal(t, linewriterchannelz.EventLine, collected[2].Type)
				require.Equal(t, "stdout", collected[2].State)
				require.Equal(t, "hello stdout", collected[2].Line.Line)

				require.Equal(t, linewriterchannelz.EventLine, collected[3].Type)
				require.Equal(t, "stderr", collected[3].State)
				require.Equal(t, "hello stderr", collected[3].Line.Line)

				require.Equal(t, linewriterchannelz.EventWriterClose, collected[4].Type)
				require.Equal(t, "stdout", collected[4].State)

				require.Equal(t, linewriterchannelz.EventWriterClose, collected[5].Type)
				require.Equal(t, "stderr", collected[5].State)
			},
		},
		{
			name: "Writer with custom Max limit chunks lines through channel",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](10)

				w, err := hub.NewWriter("chunker", 5)
				require.NoError(t, err)

				_, err = w.Write([]byte("1234567\n"))
				require.NoError(t, err)
				require.NoError(t, w.Close())
				require.NoError(t, hub.Close())

				var collected []linewriterchannelz.Event[string]
				for event := range hub.Channel() {
					collected = append(collected, event)
				}

				// Events: Open, Line("12345", incomplete=true), Line("67", incomplete=false), Close
				require.Len(t, collected, 4)
				require.Equal(t, linewriterchannelz.EventWriterOpen, collected[0].Type)

				require.Equal(t, linewriterchannelz.EventLine, collected[1].Type)
				require.Equal(t, "12345", collected[1].Line.Line)
				require.True(t, collected[1].Line.Incomplete)

				require.Equal(t, linewriterchannelz.EventLine, collected[2].Type)
				require.Equal(t, "67", collected[2].Line.Line)
				require.False(t, collected[2].Line.Incomplete)

				require.Equal(t, linewriterchannelz.EventWriterClose, collected[3].Type)
			},
		},
		{
			name: "Close is idempotent",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](5)
				require.False(t, hub.IsClosed())

				require.NoError(t, hub.Close())
				require.True(t, hub.IsClosed())

				// Repeat Close should be a no-op returning nil
				require.NoError(t, hub.Close())
				require.True(t, hub.IsClosed())
			},
		},
		{
			name: "NewWriter after Close returns error",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](5)
				require.NoError(t, hub.Close())

				w, err := hub.NewWriter("late")
				require.Nil(t, w)
				require.Error(t, err)
				require.Contains(t, err.Error(), "line writer channel is closed")
			},
		},
		{
			name: "Write after hub Close returns error",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](5)
				w, err := hub.NewWriter("w1")
				require.NoError(t, err)

				require.NoError(t, hub.Close())

				_, err = w.Write([]byte("too late\n"))
				require.Error(t, err)
				require.Contains(t, err.Error(), "line writer channel is closed")
			},
		},
		{
			name: "Writer Close after hub Close returns error",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](5)
				w, err := hub.NewWriter("w1")
				require.NoError(t, err)

				require.NoError(t, hub.Close())

				err = w.Close()
				require.Error(t, err)
				require.Contains(t, err.Error(), "line writer channel is closed")
			},
		},
		{
			name: "Concurrent writers into LineWriterChannel",
			fn: func(t *testing.T) {
				const numWriters = 10
				const linesPerWriter = 20

				hub := linewriterchannelz.New[int](numWriters * linesPerWriter * 3)

				var wg sync.WaitGroup
				for i := 0; i < numWriters; i++ {
					wg.Add(1)
					go func(id int) {
						defer wg.Done()
						w, err := hub.NewWriter(id)
						require.NoError(t, err)

						for j := 0; j < linesPerWriter; j++ {
							_, err := w.Write([]byte(fmt.Sprintf("msg-%d-%d\n", id, j)))
							require.NoError(t, err)
						}
						require.NoError(t, w.Close())
					}(i)
				}

				wg.Wait()
				require.NoError(t, hub.Close())

				eventCountByType := make(map[linewriterchannelz.EventType]int)
				for event := range hub.Channel() {
					eventCountByType[event.Type]++
				}

				require.Equal(t, numWriters, eventCountByType[linewriterchannelz.EventWriterOpen])
				require.Equal(t, numWriters*linesPerWriter, eventCountByType[linewriterchannelz.EventLine])
				require.Equal(t, numWriters, eventCountByType[linewriterchannelz.EventWriterClose])
			},
		},
		{
			name: "EventType String representation",
			fn: func(t *testing.T) {
				require.Equal(t, "WriterOpen", linewriterchannelz.EventWriterOpen.String())
				require.Equal(t, "Line", linewriterchannelz.EventLine.String())
				require.Equal(t, "WriterClose", linewriterchannelz.EventWriterClose.String())
				require.Equal(t, "EventType(99)", linewriterchannelz.EventType(99).String())
			},
		},
		{
			name: "Unbuffered LineWriterChannel with consumer goroutine",
			fn: func(t *testing.T) {
				hub := linewriterchannelz.New[string](0)

				var received []linewriterchannelz.Event[string]
				done := make(chan struct{})

				go func() {
					for event := range hub.Channel() {
						received = append(received, event)
					}
					close(done)
				}()

				w, err := hub.NewWriter("unbuffered")
				require.NoError(t, err)

				_, err = w.Write([]byte("direct line\n"))
				require.NoError(t, err)

				require.NoError(t, w.Close())
				require.NoError(t, hub.Close())

				<-done
				require.Len(t, received, 3)
			},
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, sc.fn)
	}
}
