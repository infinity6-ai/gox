package csvz

// Options configures the CSV parsing and formatting behavior.
type Options struct {
	// Comma is the field delimiter. Defaults to ',' if 0.
	// For TSV, set Comma to '\t'.
	Comma rune

	// Comment, if not 0, is the comment character. Lines beginning with the
	// Comment character without preceding whitespace are ignored.
	Comment rune

	// LazyQuotes, if true, allows quotes to appear in unquoted fields and
	// non-doubled quotes in quoted fields.
	LazyQuotes bool

	// TrimLeadingSpace, if true, trims leading whitespace from fields.
	TrimLeadingSpace bool

	// FieldsPerRecord is the number of expected fields per record.
	// If 0, it behaves leniently and allows variable record lengths.
	FieldsPerRecord int

	// UseCRLF, if true, writes \r\n instead of \n as the line terminator.
	UseCRLF bool
}

func (o *Options) fix() {
	if o.Comma == 0 {
		o.Comma = ','
	}
	if o.FieldsPerRecord == 0 {
		o.FieldsPerRecord = -1
	}
}
