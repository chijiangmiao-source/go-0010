package store

import (
	"sort"
	"time"
)

func (s *MemoryStore) Recover(now time.Time) []SearchTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	var enqueue []SearchTask
	ids := make([]string, 0, len(s.tasks))
	for id := range s.tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		task := s.tasks[id]
		switch task.State {
		case StateQueued:
			enqueue = append(enqueue, task)
		case StateRunning:
			task.State = StateInterrupted
			task.UpdatedAt = now.UTC()
			s.tasks[id] = task
			s.appendLocked(OperationEvent{
				TaskID:        task.TaskID,
				EventType:     "task_interrupted",
				FromState:     StateRunning,
				ToState:       StateInterrupted,
				RunGeneration: task.RunGeneration,
				PayloadDigest: digestJSON(task),
				OccurredAt:    task.UpdatedAt,
			})
			if !task.DeadlineAt.IsZero() && !task.DeadlineAt.After(now) {
				task.State = StateTimedOut
			} else {
				task.State = StateQueued
				task.RunGeneration++
				enqueue = append(enqueue, task)
			}
			task.UpdatedAt = now.UTC()
			s.tasks[id] = task
			s.appendLocked(OperationEvent{
				TaskID:        task.TaskID,
				EventType:     "task_recovered",
				FromState:     StateInterrupted,
				ToState:       task.State,
				RunGeneration: task.RunGeneration,
				PayloadDigest: digestJSON(task),
				OccurredAt:    task.UpdatedAt,
			})
		case StateInterrupted:
			from := task.State
			if !task.DeadlineAt.IsZero() && !task.DeadlineAt.After(now) {
				task.State = StateTimedOut
			} else {
				task.State = StateQueued
				task.RunGeneration++
				enqueue = append(enqueue, task)
			}
			task.UpdatedAt = now.UTC()
			s.tasks[id] = task
			s.appendLocked(OperationEvent{
				TaskID:        task.TaskID,
				EventType:     "task_recovered",
				FromState:     from,
				ToState:       task.State,
				RunGeneration: task.RunGeneration,
				PayloadDigest: digestJSON(task),
				OccurredAt:    task.UpdatedAt,
			})
		}
	}
	return enqueue
}
