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
