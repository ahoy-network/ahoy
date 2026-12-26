package errx

import (
	"encoding/json"
	"net/http"
)

// HTTPErrorResponse is the wire shape sent to clients. StatusCode is
// duplicated into the body (in addition to the actual HTTP status line)
// so clients parsing only the JSON body still get it.
type HTTPErrorResponse struct {
	Code       string                 `json:"code"`
	Message    string                 `json:"message"`
	Type       string                 `json:"type"`
	Details    map[string]interface{} `json:"details,omitempty"`
	StatusCode int                    `json:"status_code"`
}

func (e *Error) ToHTTPResponse() HTTPErrorResponse {
	return HTTPErrorResponse{
		Code:       e.Code,
		Message:    e.Message,
		Type:       string(e.Type),
		Details:    e.Details,
		StatusCode: e.HTTPStatus,
	}
}

func (e *Error) WriteHTTP(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.HTTPStatus)
	_ = json.NewEncoder(w).Encode(e.ToHTTPResponse())
}

// HandleError is the single place that decides what an error not already
// typed as *Error becomes at the boundary. Its message is intentionally
// generic — never echo an unknown error's raw message to the client, only
// log it server-side.
func HandleError(w http.ResponseWriter, err error) {
	var customErr *Error
	if As(err, &customErr) {
		customErr.WriteHTTP(w)
		return
	}
	New("an unexpected error occurred", TypeInternal).WriteHTTP(w)
}
