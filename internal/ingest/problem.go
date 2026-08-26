package ingest

import (
	"errors"
	"net/http"
)

type Problem struct {
	Error string `json:"error"`
}

func ProblemFromError(err error) (int, Problem) {
	var decode DecodeError
	if errors.As(err, &decode) {
		status := decode.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		return status, Problem{Error: decode.Code}
	}
	return http.StatusBadRequest, Problem{Error: err.Error()}
}

func (b Boundary) ProblemFromError(err error) (int, Problem) {
	return ProblemFromError(err)
}
