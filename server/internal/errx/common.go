package errx

// Common error constructors for convenience. Prefer these over calling
// New directly — they keep call sites reading as intent ("this input is
// invalid") rather than a status code lookup.

func Internal(message string) *Error   { return New(message, TypeInternal) }
func Validation(message string) *Error { return New(message, TypeValidation) }
func NotFound(message string) *Error   { return New(message, TypeNotFound) }

// Unauthorized: the caller has no valid credentials (or none at all).
func Unauthorized(message string) *Error { return New(message, TypeAuthorization) }

// Forbidden: the caller IS authenticated but lacks permission for this
// action. Kept distinct from Unauthorized so clients can tell "log in
// again" apart from "you don't have access".
func Forbidden(message string) *Error {
	err := New(message, TypeAuthorization)
	err.Code = "FORBIDDEN"
	err.HTTPStatus = 403
	return err
}

func Conflict(message string) *Error { return New(message, TypeConflict) }
func Business(message string) *Error { return New(message, TypeBusiness) }
func External(message string) *Error { return New(message, TypeExternal) }
