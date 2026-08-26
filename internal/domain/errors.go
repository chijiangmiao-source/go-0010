package domain

import (
	"fmt"
	"sort"
	"strings"
)

// PathError is a stable field-level validation error.
type PathError struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

// ValidationError groups all request-boundary errors in deterministic order.
type ValidationError struct {
	Errors []PathError `json:"errors"`
}

func (e *ValidationError) Error() string {
	if e == nil || len(e.Errors) == 0 {
		return "validation failed"
	}
	parts := make([]string, len(e.Errors))
	for i, err := range e.Errors {
		parts[i] = fmt.Sprintf("%s:%s", err.Path, err.Code)
	}
	return "validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) add(path, code string) {
	e.Errors = append(e.Errors, PathError{Path: path, Code: code})
}

func (e *ValidationError) sort() {
	sort.Slice(e.Errors, func(i, j int) bool {
		if e.Errors[i].Path == e.Errors[j].Path {
			return e.Errors[i].Code < e.Errors[j].Code
		}
		return e.Errors[i].Path < e.Errors[j].Path
	})
}

func (e *ValidationError) nilIfEmpty() error {
	if e == nil || len(e.Errors) == 0 {
		return nil
	}
	e.sort()
	return e
}
