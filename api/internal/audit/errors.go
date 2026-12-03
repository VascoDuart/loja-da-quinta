package audit

// ValidationError is an invalid search, with the message for the person
// using the app (422).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }
