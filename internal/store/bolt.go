package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"go.etcd.io/bbolt"

	"radio-transient-dedispersion-review/internal/domain"
	"radio-transient-dedispersion-review/internal/review"
	"radio-transient-dedispersion-review/internal/search"
)

var (
	bucketMeta = []byte("meta")
	keySnap    = []byte("snapshot")
)

type BoltStore struct {
	mu   sync.Mutex
	db   *bbolt.DB
	mem  *MemoryStore
	path string
}

func OpenBoltStore(path string) (*BoltStore, error) {
	if path == "" {
		return nil, errors.New("empty_bolt_path")
	}
	db, err := bbolt.Open(filepath.Clean(path), 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	st := &BoltStore{db: db, mem: NewMemoryStore(), path: filepath.Clean(path)}
	if err := st.load(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

func (s *BoltStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *BoltStore) Path() string {
	return s.path
}

func (s *BoltStore) PutObservation(version domain.ObservationVersion) (domain.ObservationVersion, bool, error) {
	return s.PutObservationWithIdempotency(version, "")
}

func (s *BoltStore) PutObservationWithIdempotency(version domain.ObservationVersion, idempotencyKey string) (domain.ObservationVersion, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.mem.Snapshot()
	stored, existed, err := s.mem.PutObservationWithIdempotency(version, idempotencyKey)
	if err != nil {
		return stored, existed, err
	}
	if err := s.persistLocked(); err != nil {
		s.mem = NewMemoryStoreFromSnapshot(before)
		return domain.ObservationVersion{}, false, err
	}
	return stored, existed, nil
}

func (s *BoltStore) Observation(versionID string) (domain.ObservationVersion, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Observation(versionID)
}

func (s *BoltStore) TaskByIdempotency(idempotencyKey string) (SearchTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.TaskByIdempotency(idempotencyKey)
}

func (s *BoltStore) CreateTask(task SearchTask) (SearchTask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.mem.Snapshot()
	created, existed, err := s.mem.CreateTask(task)
	if err != nil || existed {
		return created, existed, err
	}
	if err := s.persistLocked(); err != nil {
		s.mem = NewMemoryStoreFromSnapshot(before)
		return SearchTask{}, false, err
	}
	return created, existed, nil
}

func (s *BoltStore) Task(taskID string) (SearchTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Task(taskID)
}

func (s *BoltStore) UpdateTask(task SearchTask, eventType string, from TaskState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.mem.Snapshot()
	if err := s.mem.UpdateTask(task, eventType, from); err != nil {
		return err
	}
	if err := s.persistLocked(); err != nil {
		s.mem = NewMemoryStoreFromSnapshot(before)
		return err
	}
	return nil
}

func (s *BoltStore) PutArtifact(task SearchTask, artifact search.Artifact, revision review.HandoffRevision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.mem.Snapshot()
	if err := s.mem.PutArtifact(task, artifact, revision); err != nil {
		return err
	}
	if err := s.persistLocked(); err != nil {
		s.mem = NewMemoryStoreFromSnapshot(before)
		return err
	}
	return nil
}

func (s *BoltStore) Artifact(taskID string) (search.Artifact, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Artifact(taskID)
}

func (s *BoltStore) PutReview(taskID string, event review.ReviewEvent, revision review.HandoffRevision) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.mem.Snapshot()
	if err := s.mem.PutReview(taskID, event, revision); err != nil {
		return err
	}
	if err := s.persistLocked(); err != nil {
		s.mem = NewMemoryStoreFromSnapshot(before)
		return err
	}
	return nil
}

func (s *BoltStore) Reviews(taskID string) []review.ReviewEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Reviews(taskID)
}

func (s *BoltStore) Revision(taskID string, no int) (review.HandoffRevision, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Revision(taskID, no)
}

func (s *BoltStore) Events(taskID string) []OperationEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Events(taskID)
}

func (s *BoltStore) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Snapshot()
}

func (s *BoltStore) Replay(taskID string, throughSequence int64) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Replay(taskID, throughSequence)
}

func (s *BoltStore) Recover(now time.Time) []SearchTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.mem.Snapshot()
	tasks := s.mem.Recover(now)
	if err := s.persistLocked(); err != nil {
		s.mem = NewMemoryStoreFromSnapshot(before)
		return nil
	}
	return tasks
}

func (s *BoltStore) load() error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists(bucketMeta)
		if err != nil {
			return err
		}
		raw := bucket.Get(keySnap)
		if len(raw) == 0 {
			return nil
		}
		var snapshot Snapshot
		if err := json.Unmarshal(raw, &snapshot); err != nil {
			return fmt.Errorf("storage_corrupt: %w", err)
		}
		s.mem = NewMemoryStoreFromSnapshot(snapshot)
		return nil
	})
}

func (s *BoltStore) persistLocked() error {
	if s.db == nil {
		return errors.New("bolt_store_closed")
	}
	snapshot := s.mem.Snapshot()
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	check := bytes.Clone(payload)
	return s.db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists(bucketMeta)
		if err != nil {
			return err
		}
		if !bytes.Equal(payload, check) {
			return errors.New("snapshot_changed_during_encode")
		}
		return bucket.Put(keySnap, payload)
	})
}
