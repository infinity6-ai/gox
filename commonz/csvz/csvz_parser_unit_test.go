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
