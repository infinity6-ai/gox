package csvz

import (
	"bytes"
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

func TestUnitCsvzParser(t *testing.T) {
	t.Run("Parse into struct slice with default options", func(t *testing.T) {
		csvData := `id,name,is_active,score,ignore_this,birthday,created_at
1,Alice,true,95.5,foo,1990-05-15,2023-01-01T15:04:05Z
2,Bob,false,82.0,bar,1985-10-20,2023-01-02T15:04:05Z`

		var users []TestUser
		err := ParseInto(csvData, &users, Options{})
		require.NoError(t, err)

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
		err := ParseInto(tsvData, &users, Options{Comma: '\t'})
		require.NoError(t, err)
		require.Len(t, users, 1)
		require.Equal(t, 3, users[0].ID)
		require.Equal(t, "Charlie", users[0].Name)
	})

	t.Run("Parse with Comment and TrimLeadingSpace options", func(t *testing.T) {
		csvData := `id,name
# This is a comment
4,  Dave`
		var users []TestUser
		err := ParseInto(csvData, &users, Options{
			Comment:          '#',
			TrimLeadingSpace: true,
		})
		require.NoError(t, err)
		require.Len(t, users, 1)
		require.Equal(t, 4, users[0].ID)
		require.Equal(t, "Dave", users[0].Name)
	})

	t.Run("Parse into map string any", func(t *testing.T) {
		csvData := `id,name,score
1,Alice,95.5`
		var rows []map[string]any
		err := ParseInto(csvData, &rows, Options{})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, "1", rows[0]["id"])
		require.Equal(t, "Alice", rows[0]["name"])
		require.Equal(t, "95.5", rows[0]["score"])
	})

	t.Run("Parse into pointers to struct", func(t *testing.T) {
		csvData := `id,name
1,Alice`
		var users []*TestUser
		err := ParseInto(csvData, &users, Options{})
		require.NoError(t, err)
		require.Len(t, users, 1)
		require.Equal(t, 1, users[0].ID)
		require.Equal(t, "Alice", users[0].Name)
	})
}

func TestUnitCsvzFormat(t *testing.T) {
	t.Run("Format slice of structs with default options", func(t *testing.T) {
		bd, _ := time.Parse("2006-01-02", "1990-05-15")
		ca, _ := time.Parse(time.RFC3339, "2023-01-01T15:04:05Z")

		users := []TestUser{
			{
				ID:        1,
				Name:      "Alice",
				IsActive:  true,
				Score:     95.5,
				IgnoreMe:  "foo",
				Birthday:  customDate(bd),
				CreatedAt: ca,
			},
		}

		blob, err := Format(users, Options{})
		require.NoError(t, err)

		expected := "id,name,is_active,score,birthday,created_at\n1,Alice,true,95.5,1990-05-15,2023-01-01T15:04:05Z\n"
		require.Equal(t, expected, blob.String())
	})

	t.Run("Format with TSV and CRLF options", func(t *testing.T) {
		users := []TestUser{
			{ID: 2, Name: "Bob"},
		}
		blob, err := Format(users, Options{Comma: '\t', UseCRLF: true})
		require.NoError(t, err)
		require.Contains(t, blob.String(), "id\tname\t")
		require.Contains(t, blob.String(), "\r\n")
	})

	t.Run("Format pointers to structs", func(t *testing.T) {
		users := []*TestUser{
			{ID: 2, Name: "Bob"},
		}
		var buf bytes.Buffer
		err := FormatWriter(&buf, users, Options{})
		require.NoError(t, err)

		require.Contains(t, buf.String(), "2,Bob")
	})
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

func TestUnitCsvzRecordMarshalerUnmarshaler(t *testing.T) {
	t.Run("Parse into struct slice implementing RecordUnmarshaler", func(t *testing.T) {
		csvData := `timestamp,level,message,source
2026-03-31T12:00:00Z,INFO,Server started,main.go
2026-03-31T12:01:00Z,ERROR,Database down,db.go`

		var logs []CustomLogRecord
		err := ParseInto(csvData, &logs, Options{})
		require.NoError(t, err)

		require.Len(t, logs, 2)
		require.Equal(t, "2026-03-31T12:00:00Z", logs[0].Timestamp)
		require.Equal(t, "INFO", logs[0].Level)
		require.Equal(t, "Server started", logs[0].Data["message"])
		require.Equal(t, "main.go", logs[0].Data["source"])

		require.Equal(t, "2026-03-31T12:01:00Z", logs[1].Timestamp)
		require.Equal(t, "ERROR", logs[1].Level)
		require.Equal(t, "Database down", logs[1].Data["message"])
		require.Equal(t, "db.go", logs[1].Data["source"])
	})

	t.Run("Format struct slice implementing RecordMarshaler and RecordHeaderProvider", func(t *testing.T) {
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
		// No header in CSV text!
		csvData := `10,Dave,true
20,Eve,false`

		var users []TestUser
		err := ParseInto(csvData, &users, Options{
			Headers: []string{"id", "name", "is_active"},
		})
		require.NoError(t, err)

		require.Len(t, users, 2)
		require.Equal(t, 10, users[0].ID)
		require.Equal(t, "Dave", users[0].Name)
		require.Equal(t, true, users[0].IsActive)

		require.Equal(t, 20, users[1].ID)
		require.Equal(t, "Eve", users[1].Name)
		require.Equal(t, false, users[1].IsActive)
	})

	t.Run("Format with custom Options.Headers for column reordering/subset", func(t *testing.T) {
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


