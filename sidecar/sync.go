package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var errForeignData = errors.New("the spreadsheet holds data that did not come from this database; " +
	"run the restore subcommand, or clear the sheets to discard their content")

type syncer struct {
	db    *sql.DB
	store Store
	last  [sha256.Size]byte
}

// sync writes the database to the store if it changed since the last successful write.
func (s *syncer) sync(ctx context.Context) (bool, error) {
	id, err := databaseID(ctx, s.db)
	if err != nil {
		return false, err
	}
	data, err := export(ctx, s.db)
	if err != nil {
		return false, err
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return false, err
	}
	hash := sha256.Sum256(encoded)
	if hash == s.last {
		return false, nil
	}

	current, err := s.store.Read(ctx)
	if err != nil {
		return false, err
	}
	if current.hasRows() && current.ID != id {
		return false, errForeignData
	}
	doc := Document{ID: id, SyncedAt: time.Now().UTC().Format(time.RFC3339), Tables: data}
	if err := s.store.Write(ctx, doc); err != nil {
		return false, err
	}
	s.last = hash
	return true, nil
}
