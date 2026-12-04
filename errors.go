package aula

import (
	"net/http"
	"sort"
)

// FormatFieldErrors formats path->message entries in sorted path order, or returns nil when empty.
func FormatFieldErrors(fields map[string]string) []map[string]string {
	if len(fields) == 0 {
		return nil
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]map[string]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, map[string]string{"path": key, "message": fields[key]})
	}
	return out
}

// FieldError reports invalid input against named form fields as HTTP 422.
type FieldError struct {
	Message string
	Fields  map[string]string
}

// FieldErrors creates a 422 field validation error with the given message and field map.
func FieldErrors(message string, fields map[string]string) *FieldError {
	return &FieldError{Message: message, Fields: fields}
}

func (err *FieldError) Error() string {
	if err.Message != "" {
		return err.Message
	}
	if len(err.Fields) > 0 {
		keys := make([]string, 0, len(err.Fields))
		for key := range err.Fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		return err.Fields[keys[0]]
	}
	return "Validation failed"
}

func (err *FieldError) ErrorStatus() int     { return http.StatusUnprocessableEntity }
func (err *FieldError) ErrorCode() string    { return "validation_error" }
func (err *FieldError) ErrorMessage() string { return err.Error() }
func (err *FieldError) ErrorFields() any     { return FormatFieldErrors(err.Fields) }

// HTTPError is a structured domain error carrying an HTTP status, stable code, message, and optional field errors.
type HTTPError struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
}

func (err *HTTPError) Error() string { return err.Message }

func (err *HTTPError) ErrorStatus() int {
	if err.Status > 0 {
		return err.Status
	}
	return http.StatusBadRequest
}

func (err *HTTPError) ErrorCode() string    { return err.Code }
func (err *HTTPError) ErrorMessage() string { return err.Message }
func (err *HTTPError) ErrorFields() any     { return FormatFieldErrors(err.Fields) }
