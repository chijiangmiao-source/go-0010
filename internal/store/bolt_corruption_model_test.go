package store_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.etcd.io/bbolt"

	"radio-transient-dedispersion-review/internal/store"
)

func TestModel_OpenBoltStoreRejectsCorruptSnapshot(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
	}{
		{name: "truncated snapshot", payload: []byte(`{"tasks":{"task-1":`)},
		{name: "wrong field type", payload: []byte(`{"tasks":"not-a-task-map"}`)},
		{name: "trailing data", payload: []byte(`{} trailing`)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "review.db")
			db, err := bbolt.Open(path, 0o600, nil)
			if err != nil {
				t.Fatalf("create bolt database: %v", err)
			}
			if err := db.Update(func(tx *bbolt.Tx) error {
				bucket, err := tx.CreateBucketIfNotExists([]byte("meta"))
				if err != nil {
					return err
				}
				return bucket.Put([]byte("snapshot"), tt.payload)
			}); err != nil {
				_ = db.Close()
				t.Fatalf("write corrupt snapshot: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("close fixture database: %v", err)
			}

			opened, err := store.OpenBoltStore(path)
			if err == nil {
				_ = opened.Close()
				t.Fatal("OpenBoltStore accepted a corrupt snapshot")
			}
			if !strings.Contains(err.Error(), "storage_corrupt") {
				t.Fatalf("OpenBoltStore error = %q, want storage_corrupt", err)
			}

			probe, probeErr := bbolt.Open(path, 0o600, &bbolt.Options{Timeout: 100 * time.Millisecond})
			if probeErr != nil {
				t.Fatalf("database remains locked after rejected open: %v", probeErr)
			}
			if err := probe.Close(); err != nil {
				t.Fatalf("close lock probe: %v", err)
			}
		})
	}
}
