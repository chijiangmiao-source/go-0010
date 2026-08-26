package web

import "net/http"

type healthResponse struct {
	Status  string `json:"status"`
	Summary any    `json:"summary"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Summary: s.service.Summary(),
	})
}
