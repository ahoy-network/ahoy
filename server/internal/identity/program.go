package identity

// ProgramKind is what a program is for Ahoy.
type ProgramKind string

// Program kinds.
const (
	ProgramBot       ProgramKind = "bot"
	ProgramConnector ProgramKind = "connector"
)

// Noun is how a sentence calls one.
func (k ProgramKind) Noun() string {
	if k == ProgramConnector {
		return "a connector"
	}
	return "a bot"
}

// Subject is what the events about one call it.
func (k ProgramKind) Subject() string {
	if k == ProgramConnector {
		return "notice_source"
	}
	return "workspace"
}
