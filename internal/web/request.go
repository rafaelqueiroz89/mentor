package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/rafaelqueiroz89/mentor/internal/profile"
)

// maxBody bounds request bodies; Mentor's payloads are tiny.
const maxBody = 64 << 10

var (
	errBadRequest  = errors.New("bad request")
	errTooLarge    = errors.New("request body too large")
	errUnsupported = errors.New("unsupported content type")
)

// statusOf maps domain errors to HTTP status codes and a message safe to show the client.
func (s *Server) statusOf(r *http.Request, err error) (int, string) {
	switch {
	case errors.Is(err, profile.ErrNotFound):
		return http.StatusNotFound, err.Error()
	case errors.Is(err, errTooLarge):
		return http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, errUnsupported):
		return http.StatusUnsupportedMediaType, err.Error()
	case errors.Is(err, profile.ErrInvalid), errors.Is(err, errBadRequest):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, "request canceled or timed out"
	default:
		s.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		return http.StatusInternalServerError, "internal error"
	}
}

// decode reads exactly one JSON value from the body, rejecting unknown fields, trailing data and
// bodies over maxBody (the limit itself is applied by limitBody for every request).
func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return bodyError(err)
	}
	// A second Decode must hit EOF: More() would accept a stray "]" or "}" and hide read errors.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil || !isTooLarge(err) {
			return fmt.Errorf("%w: body must be a single JSON value", errBadRequest)
		}
		return bodyError(err)
	}
	return nil
}

// parseForm accepts an empty body or a URL-encoded form, parses it, and maps failures to
// errUnsupported, errBadRequest or errTooLarge. ParseForm silently ignores other content types,
// so they are refused here rather than reaching a handler. Handlers then read r.PostForm only,
// so query-string values never change state.
func parseForm(r *http.Request) error {
	if ct := r.Header.Get("Content-Type"); ct != "" || r.ContentLength != 0 {
		if mt, _, err := mime.ParseMediaType(ct); err != nil || mt != "application/x-www-form-urlencoded" {
			return fmt.Errorf("%w: send application/x-www-form-urlencoded, not %q", errUnsupported, ct)
		}
	}
	if err := r.ParseForm(); err != nil {
		return bodyError(err)
	}
	return nil
}

func bodyError(err error) error {
	if isTooLarge(err) {
		return fmt.Errorf("%w: limit is %d bytes", errTooLarge, maxBody)
	}
	return fmt.Errorf("%w: malformed body: %v", errBadRequest, err)
}

func isTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v) // the status is already sent; a write error means the client went away
}

// skillIDParam reads the {skillID} path value.
func skillIDParam(r *http.Request) (int, error) {
	return positiveInt("skill id", r.PathValue("skillID"))
}

// formInt reads a positive integer from the parsed POST form.
func formInt(r *http.Request, name string) (int, error) {
	v := r.PostForm.Get(name)
	if strings.TrimSpace(v) == "" {
		return 0, fmt.Errorf("%w: choose a value for %s", errBadRequest, name)
	}
	return positiveInt(name, v)
}

func positiveInt(name, v string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %s %q is not a positive integer", errBadRequest, name, v)
	}
	return n, nil
}
