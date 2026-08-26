package main

import (
	"os"
	"strconv"
)

type config struct {
	addr          string
	dbPath        string
	queueCapacity int
	workers       int
}

func loadConfig() config {
	return config{
		addr:          envString("ADDR", ":8080"),
		dbPath:        envString("DB_PATH", "radio-review.db"),
		queueCapacity: envInt("QUEUE_CAPACITY", 8),
		workers:       envInt("WORKERS", 1),
	}
}

func envString(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}
