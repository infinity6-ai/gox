package csvz_test

import . "github.com/infinity6-ai/gox/commonz/csvz"

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type customDate time.Time

func (c *customDate) UnmarshalCSV(val string) error {
	t, err := time.Parse("2006-01-02", val)
	if err != nil {
		return err
	}
	*c = customDate(t)
	return nil
}

func (c customDate) MarshalCSV() (string, error) {
	return time.Time(c).Format("2006-01-02"), nil
}

type TestUser struct {
	ID        int        `csv:"id"`
	Name      string     `json:"name"`
	IsActive  bool       `csv:"is_active"`
	Score     float64    `csv:"score"`
	IgnoreMe  string     `csv:"-"`
	Birthday  customDate `csv:"birthday"`
	CreatedAt time.Time  `csv:"created_at"` // Tests standard TextUnmarshaler
}

type CustomLogRecord struct {
	Timestamp string
	Level     string
	Data      map[string]string
}

func (c *CustomLogRecord) UnmarshalCSVRecord(headers []string, record []string) error {
	c.Data = make(map[string]string)
	for i, header := range headers {
		if i >= len(record) {
			break
		}
		val := record[i]
		switch header {
		case "timestamp":
			c.Timestamp = val
		case "level":
			c.Level = val
		default:
			c.Data[header] = val
		}
	}
	return nil
}

func (c CustomLogRecord) CSVHeaders() []string {
	return []string{"timestamp", "level", "message", "source"}
}

func (c CustomLogRecord) MarshalCSVRecord() ([]string, error) {
	return []string{c.Timestamp, c.Level, c.Data["message"], c.Data["source"]}, nil
}

func TestUnitCsvzStreamingParse(t *testing.T) {
	csvData := `id,name,is_active,score,ignore_this,birthday,created_at
1,Alice,true,95.5,foo,1990-05-15,2023-01-01T15:04:05Z
2,Bob,false,82.0,bar,1985-10-20,2023-01-02T15:04:05Z
3,Charlie,true,77.0,baz,2000-01-01,2023-01-03T15:04:05Z`

	t.Run("Stream all records using Parse", func(t *testing.T) {
		var collected []TestUser
		err := Parse[TestUser](strings.NewReader(csvData), Options{}, func(u TestUser) (bool, error) {
			collected = append(collected, u)
			return true, nil
		})
		require.NoError(t, err)
		require.Len(t, collected, 3)
		require.Equal(t, "Alice", collected[0].Name)
		require.Equal(t, "Bob", collected[1].Name)
		require.Equal(t, "Charlie", collected[2].Name)
	})

	t.Run("Stop streaming early when callback returns false", func(t *testing.T) {
		var collected []TestUser
		err := Parse[TestUser](strings.NewReader(csvData), Options{}, func(u TestUser) (bool, error) {
			collected = append(collected, u)
			return len(collected) < 2, nil // stop after 2 items
		})
		require.NoError(t, err)
		require.Len(t, collected, 2)
		require.Equal(t, "Alice", collected[0].Name)
		require.Equal(t, "Bob", collected[1].Name)
	})

	t.Run("Propagate callback error", func(t *testing.T) {
		err := Parse[TestUser](strings.NewReader(csvData), Options{}, func(u TestUser) (bool, error) {
			if u.ID == 2 {
				return false, bytes.ErrTooLarge
			}
			return true, nil
		})
		require.ErrorIs(t, err, bytes.ErrTooLarge)
	})
}

func TestUnitCsvzParseInto(t *testing.T) {
	csvData := `id,name,is_active,score,ignore_this,birthday,created_at
1,Alice,true,95.5,foo,1990-05-15,2023-01-01T15:04:05Z
2,Bob,false,82.0,bar,1985-10-20,2023-01-02T15:04:05Z`

	t.Run("Parse into struct slice using ParseInto and ParseDataInto", func(t *testing.T) {
		var users []TestUser
		count, err := ParseDataInto(csvData, &users, Options{})
		require.NoError(t, err)
		require.Equal(t, 2, count)
		require.Len(t, users, 2)

		require.Equal(t, 1, users[0].ID)
		require.Equal(t, "Alice", users[0].Name)
		require.Equal(t, true, users[0].IsActive)
		require.Equal(t, 95.5, users[0].Score)
		require.Equal(t, "", users[0].IgnoreMe)
		require.Equal(t, "1990-05-15", time.Time(users[0].Birthday).Format("2006-01-02"))
		require.Equal(t, "2023-01-01T15:04:05Z", users[0].CreatedAt.Format(time.RFC3339))

		require.Equal(t, 2, users[1].ID)
		require.Equal(t, "Bob", users[1].Name)
		require.Equal(t, false, users[1].IsActive)
	})

	t.Run("Parse TSV with Comma option", func(t *testing.T) {
		tsvData := "id\tname\n3\tCharlie\n"
		var users []TestUser
		count, err := ParseDataInto(tsvData, &users, Options{Comma: '\t'})
		require.NoError(t, err)
		require.Equal(t, 1, count)
		require.Len(t, users, 1)
		require.Equal(t, 3, users[0].ID)
		require.Equal(t, "Charlie", users[0].Name)
	})

	t.Run("Parse with Comment and TrimLeadingSpace options", func(t *testing.T) {
		csvCommentData := `id,name
# This is a comment
4,  Dave`
		var users []TestUser
		count, err := ParseDataInto(csvCommentData, &users, Options{
			Comment:          '#',
			TrimLeadingSpace: true,
		})
		require.NoError(t, err)
		require.Equal(t, 1, count)
		require.Len(t, users, 1)
		require.Equal(t, 4, users[0].ID)
		require.Equal(t, "Dave", users[0].Name)
	})

	t.Run("Parse into map string any", func(t *testing.T) {
		raw := `id,name,score
1,Alice,95.5`
		var rows []map[string]any
		count, err := ParseDataInto(raw, &rows, Options{})
		require.NoError(t, err)
		require.Equal(t, 1, count)
		require.Len(t, rows, 1)
		require.Equal(t, "1", rows[0]["id"])
		require.Equal(t, "Alice", rows[0]["name"])
		require.Equal(t, "95.5", rows[0]["score"])
	})

	t.Run("Parse into pointers to struct", func(t *testing.T) {
		raw := `id,name
1,Alice`
		var users []*TestUser
		count, err := ParseDataInto(raw, &users, Options{})
		require.NoError(t, err)
		require.Equal(t, 1, count)
		require.Len(t, users, 1)
		require.Equal(t, 1, users[0].ID)
		require.Equal(t, "Alice", users[0].Name)
	})

	t.Run("Nil destination slice returns error", func(t *testing.T) {
		var users *[]TestUser
		_, err := ParseInto(strings.NewReader(csvData), users, Options{})
		require.Error(t, err)
		require.Contains(t, err.Error(), "destination slice pointer cannot be nil")
	})
}

func TestUnitCsvzRecordMarshalerUnmarshaler(t *testing.T) {
	t.Run("Parse into struct implementing RecordUnmarshaler", func(t *testing.T) {
		raw := `timestamp,level,message,source
2026-03-31T12:00:00Z,INFO,Server started,main.go
2026-03-31T12:01:00Z,ERROR,Database down,db.go`

		var logs []CustomLogRecord
		count, err := ParseDataInto(raw, &logs, Options{})
		require.NoError(t, err)
		require.Equal(t, 2, count)

		require.Len(t, logs, 2)
		require.Equal(t, "2026-03-31T12:00:00Z", logs[0].Timestamp)
		require.Equal(t, "INFO", logs[0].Level)
		require.Equal(t, "Server started", logs[0].Data["message"])
		require.Equal(t, "main.go", logs[0].Data["source"])
	})

	t.Run("Format struct implementing RecordMarshaler and RecordHeaderProvider", func(t *testing.T) {
		logs := []CustomLogRecord{
			{
				Timestamp: "2026-03-31T12:00:00Z",
				Level:     "INFO",
				Data: map[string]string{
					"message": "Connected",
					"source":  "app.go",
				},
			},
		}

		blob, err := Format(logs, Options{})
		require.NoError(t, err)

		expected := "timestamp,level,message,source\n2026-03-31T12:00:00Z,INFO,Connected,app.go\n"
		require.Equal(t, expected, blob.String())
	})
}

func TestUnitCsvzCustomHeaders(t *testing.T) {
	t.Run("Parse headerless CSV with explicit Options.Headers", func(t *testing.T) {
		raw := `10,Dave,true
20,Eve,false`

		var users []TestUser
		count, err := ParseDataInto(raw, &users, Options{
			Headers: []string{"id", "name", "is_active"},
		})
		require.NoError(t, err)
		require.Equal(t, 2, count)

		require.Len(t, users, 2)
		require.Equal(t, 10, users[0].ID)
		require.Equal(t, "Dave", users[0].Name)
		require.Equal(t, true, users[0].IsActive)

		require.Equal(t, 20, users[1].ID)
		require.Equal(t, "Eve", users[1].Name)
		require.Equal(t, false, users[1].IsActive)
	})

	t.Run("Format with custom Options.Headers", func(t *testing.T) {
		users := []TestUser{
			{ID: 1, Name: "Alice", Score: 99.5},
		}

		blob, err := Format(users, Options{
			Headers: []string{"name", "score"},
		})
		require.NoError(t, err)

		expected := "name,score\nAlice,99.5\n"
		require.Equal(t, expected, blob.String())
	})
}

func TestUnitCsvzStreamingFormat(t *testing.T) {
	users := []TestUser{
		{ID: 1, Name: "Alice", Score: 95.0},
		{ID: 2, Name: "Bob", Score: 85.0},
	}

	t.Run("FormatStream writes rows one by one", func(t *testing.T) {
		var buf bytes.Buffer
		i := 0
		err := FormatStream(&buf, Options{Headers: []string{"id", "name"}}, func() (TestUser, bool, error) {
			if i >= len(users) {
				return TestUser{}, false, nil
			}
			u := users[i]
			i++
			return u, true, nil
		})
		require.NoError(t, err)
		expected := "id,name\n1,Alice\n2,Bob\n"
		require.Equal(t, expected, buf.String())
	})

	t.Run("FormatReadCloser streams via io.Pipe", func(t *testing.T) {
		i := 0
		rc := FormatReadCloser(Options{Headers: []string{"id", "name"}}, func() (TestUser, bool, error) {
			if i >= len(users) {
				return TestUser{}, false, nil
			}
			u := users[i]
			i++
			return u, true, nil
		})
		defer rc.Close()

		var buf bytes.Buffer
		_, err := buf.ReadFrom(rc)
		require.NoError(t, err)
		expected := "id,name\n1,Alice\n2,Bob\n"
		require.Equal(t, expected, buf.String())
	})

	t.Run("FormatReader streams to consumer callback", func(t *testing.T) {
		i := 0
		var buf bytes.Buffer
		err := FormatReader(Options{Headers: []string{"id", "name"}}, func() (TestUser, bool, error) {
			if i >= len(users) {
				return TestUser{}, false, nil
			}
			u := users[i]
			i++
			return u, true, nil
		}, func(r io.Reader) error {
			_, e := buf.ReadFrom(r)
			return e
		})
		require.NoError(t, err)
		expected := "id,name\n1,Alice\n2,Bob\n"
		require.Equal(t, expected, buf.String())
	})

	t.Run("FormatStream propagates generator error", func(t *testing.T) {
		var buf bytes.Buffer
		err := FormatStream(&buf, Options{Headers: []string{"id"}}, func() (TestUser, bool, error) {
			return TestUser{}, false, bytes.ErrTooLarge
		})
		require.ErrorIs(t, err, bytes.ErrTooLarge)
	})
}

func TestUnitCsvzMust(t *testing.T) {
	t.Run("MustParseDataInto success and panic", func(t *testing.T) {
		raw := `id,name
1,Alice`
		var users []TestUser
		count := MustParseDataInto(raw, &users, Options{})
		require.Equal(t, 1, count)
		require.Len(t, users, 1)

		require.Panics(t, func() {
			MustParseDataInto[TestUser](raw, nil, Options{})
		})
	})
}
