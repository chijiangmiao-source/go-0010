package main

import (
	"log"
	"net/http"

	"radio-transient-dedispersion-review/internal/app"
	"radio-transient-dedispersion-review/internal/ingest"
	"radio-transient-dedispersion-review/internal/search"
	"radio-transient-dedispersion-review/internal/store"
	"radio-transient-dedispersion-review/internal/web"
)

func main() {
	cfg := loadConfig()
	st, err := store.OpenBoltStore(cfg.dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("close store: %v", err)
		}
	}()
	service := app.NewService(st, search.NewEngine(), app.SystemClock{}, cfg.queueCapacity, cfg.workers)
	for _, recovered := range st.Recover(app.SystemClock{}.Now()) {
		go func(taskID string) {
			if _, err := service.RunTask(taskID); err != nil {
				log.Printf("recover task %s: %v", taskID, err)
			}
		}(recovered.TaskID)
	}
	server := web.NewServerWithBoundary(service, ingest.NewBoundary(ingest.DefaultMaxBodyBytes))
	log.Printf("radio transient review service listening on %s", cfg.addr)
	if err := http.ListenAndServe(cfg.addr, server); err != nil {
		log.Fatal(err)
	}
}
