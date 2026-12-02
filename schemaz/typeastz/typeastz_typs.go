package typeastz

const (
	TypString  = "string"
	TypNumber  = "number"
	TypBoolean = "boolean"
	TypObject  = "object"
	TypAny     = "*"

	TypTime     = "dszTime"
	TypFileStat = "dszFileStat"

	JsonTypString  = "string"
	JsonTypNumber  = "number"
	JsonTypBoolean = "boolean"
	JsonTypArray   = "array"
	JsonTypObject  = "object"
	JsonTypUnknown = "unknown"
)

var typTime = Typedef{Head: &Tuple{Typ: "string", JsonTyp: JsonTypString, Name: TypTime, Summary: "Missing Summary"}}

var typFileStat = Typedef{
	Head: &Tuple{Typ: "object", JsonTyp: JsonTypObject, Name: TypFileStat},
	Properties: NewTuples([]Tuple{
		{Typ: "string", JsonTyp: JsonTypString, Name: "url", Summary: "missing summary"},
		{Typ: "string", JsonTyp: JsonTypString, Name: "content_type", Summary: "missing summary"},
		{Typ: "string", JsonTyp: JsonTypString, Name: "md5", Summary: "missing summary"},
		{Typ: "string", JsonTyp: JsonTypString, Name: "size", Summary: "missing summary"},
		{Typ: "string", JsonTyp: JsonTypString, Name: "etag", Summary: "missing summary"},
		{Typ: TypTime, JsonTyp: JsonTypString, Name: "created_at", Summary: "missing summary"},
		{Typ: TypTime, JsonTyp: JsonTypString, Name: "updated_at", Summary: "missing summary"},
	}),
}

func BasicTypes() *Typedefs {
	var tds Typedefs
	tds.Add([]*Typedef{
		&typTime,
		&typFileStat,
	}...)
	return &tds
}
