package ingest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const DefaultMaxBodyBytes int64 = 32 << 20

type Boundary struct {
	MaxBodyBytes int64
}

func NewBoundary(maxBodyBytes int64) Boundary {
	if maxBodyBytes <= 0 {
		maxBodyBytes = DefaultMaxBodyBytes
	}
	return Boundary{MaxBodyBytes: maxBodyBytes}
}

type DecodeError struct {
	Status int
	Code   string
}

func (e DecodeError) Error() string {
	return e.Code
}

func DecodeStrictJSON(r *http.Request, out any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBodyBytes
	}
	if r.Body == nil {
		return DecodeError{Status: http.StatusBadRequest, Code: "empty_body"}
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBytes+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return classifyDecodeError(err)
	}
	var extra any
	if err := decoder.Decode(&extra); err == nil {
		return DecodeError{Status: http.StatusBadRequest, Code: "multiple_json_values"}
	} else if !errors.Is(err, io.EOF) {
		return classifyDecodeError(err)
	}
	return nil
}

func (b Boundary) DecodeStrictJSON(r *http.Request, out any) error {
	return DecodeStrictJSON(r, out, b.MaxBodyBytes)
}

func classifyDecodeError(err error) error {
	var syntax *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		return DecodeError{Status: http.StatusBadRequest, Code: "invalid_json_syntax"}
	case errors.As(err, &typeErr):
		return DecodeError{Status: http.StatusUnprocessableEntity, Code: fmt.Sprintf("json_type:%s", typeErr.Field)}
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return DecodeError{Status: http.StatusBadRequest, Code: "unknown_field"}
	case errors.Is(err, io.EOF):
		return DecodeError{Status: http.StatusBadRequest, Code: "empty_body"}
	default:
		return DecodeError{Status: http.StatusBadRequest, Code: "invalid_json"}
	}
}
