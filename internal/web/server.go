package web

import (
	"io/fs"
	"net/http"
	"strings"

	"radio-transient-dedispersion-review/internal/app"
	"radio-transient-dedispersion-review/internal/ingest"
)

type Server struct {
	service *app.Service
	ingest  ingest.Boundary
	mux     *http.ServeMux
}

func NewServer(service *app.Service) *Server {
	return NewServerWithBoundary(service, ingest.NewBoundary(ingest.DefaultMaxBodyBytes))
}

func NewServerWithBoundary(service *app.Service, boundary ingest.Boundary) *Server {
	s := &Server{
		service: service,
		ingest:  boundary,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/v1/health", s.handleHealth)
	s.mux.HandleFunc("/api/v1/observations", s.handleObservations)
	s.mux.HandleFunc("/api/v1/search-tasks", s.handleSearchTasks)
	s.mux.HandleFunc("/api/v1/search-tasks/", s.handleTaskResource)
	static, _ := fs.Sub(assets, "dist")
	s.mux.Handle("/", http.FileServer(http.FS(static)))
}

func taskPath(idAndRest string) (string, string) {
	trimmed := strings.Trim(idAndRest, "/")
	if trimmed == "" {
		return "", ""
	}
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}
