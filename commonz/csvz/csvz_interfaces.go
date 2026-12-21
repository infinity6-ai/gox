package csvz

// FieldUnmarshaler is the interface implemented by an object that can
// unmarshal a single CSV field description of itself.
type FieldUnmarshaler interface {
	UnmarshalCSV(value string) error
}

// FieldMarshaler is the interface implemented by an object that can
// marshal itself into a valid CSV field string.
type FieldMarshaler interface {
	MarshalCSV() (string, error)
}

// RecordUnmarshaler is the interface implemented by an object that can
// unmarshal an entire CSV row/record given the headers and raw row values.
type RecordUnmarshaler interface {
	UnmarshalCSVRecord(headers []string, record []string) error
}

// RecordMarshaler is the interface implemented by an object that can
// marshal itself into an entire CSV row/record.
type RecordMarshaler interface {
	MarshalCSVRecord() ([]string, error)
}

// RecordHeaderProvider is an optional interface for objects that provide
// custom CSV headers when formatting records.
type RecordHeaderProvider interface {
	CSVHeaders() []string
}
