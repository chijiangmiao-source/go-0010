package app

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"radio-transient-dedispersion-review/internal/store"
)

type Coordinator struct {
	mu            sync.Mutex
	queueCapacity int
	queued        int
}

func NewCoordinator(queueCapacity int) *Coordinator {
	if queueCapacity < 1 {
		queueCapacity = 1
	}
	return &Coordinator{queueCapacity: queueCapacity}
}

func (c *Coordinator) Reserve() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.queued >= c.queueCapacity {
		return false
	}
	c.queued++
	return true
}

func (c *Coordinator) Release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.queued > 0 {
		c.queued--
	}
}

func newTaskID(versionID, idempotencyKey string, now time.Time) string {
	sum := sha256.Sum256([]byte(versionID + "|" + idempotencyKey + "|" + now.UTC().Format(time.RFC3339Nano)))
	return "task_" + hex.EncodeToString(sum[:])[:16]
}

func requestHash(versionID string) string {
	sum := sha256.Sum256([]byte(versionID))
	return hex.EncodeToString(sum[:])
}

func terminal(state store.TaskState) bool {
	return state == store.StateCompleted || state == store.StateCancelled || state == store.StateTimedOut || state == store.StateFailed
}
