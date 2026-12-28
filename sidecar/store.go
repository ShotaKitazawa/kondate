package main

import "context"

// Sheet is one tab of the spreadsheet. A cell is nil, string, int64 or float64.
type Sheet struct {
	Header []string
	Rows   [][]any
}

// Document is the mirrored content of the spreadsheet.
type Document struct {
	ID       string
	SyncedAt string
	Tables   map[string]Sheet
}

func (d Document) hasRows() bool {
	for _, s := range d.Tables {
		if len(s.Rows) > 0 {
			return true
		}
	}
	return false
}

// Store persists a Document.
type Store interface {
	Read(ctx context.Context) (Document, error)
	// Write replaces the whole Document atomically.
	Write(ctx context.Context, doc Document) error
}
