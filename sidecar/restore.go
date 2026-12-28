package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errNotEmpty = errors.New("the database already has day entries or shopping items; use --force to replace them")

// restore replaces the database content with the content of the store.
func restore(ctx context.Context, db *sql.DB, store Store, force bool) error {
	doc, err := store.Read(ctx)
	if err != nil {
		return err
	}
	if len(doc.Tables["blocks"].Rows) == 0 {
		return errors.New("the spreadsheet has no blocks to restore")
	}
	data, err := parseDocument(doc)
	if err != nil {
		return err
	}
	// Creates sheets_sync_meta before the transaction below needs it.
	if _, err := databaseID(ctx, db); err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if !force {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT (SELECT COUNT(*) FROM day_entries) + (SELECT COUNT(*) FROM shopping_items)`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return errNotEmpty
		}
	}
	for _, t := range slices.Backward(tables) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t.name); err != nil {
			return err
		}
	}
	for _, t := range tables {
		placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(t.columns)), ", ")
		query := "INSERT INTO " + t.name + " (" + strings.Join(t.header(), ", ") + ") VALUES (" + placeholders + ")"
		for i, row := range data[t.name] {
			if _, err := tx.ExecContext(ctx, query, row...); err != nil {
				return fmt.Errorf("%s row %d: %w", t.name, i+2, err)
			}
		}
	}
	if doc.ID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE sheets_sync_meta SET id = ?`, doc.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// parseDocument validates the sheets and returns rows in the column order of tables.
func parseDocument(doc Document) (map[string][][]any, error) {
	result := make(map[string][][]any, len(tables))
	blockIDs := map[any]bool{}
	for _, t := range tables {
		sheet, ok := doc.Tables[t.name]
		if !ok {
			return nil, fmt.Errorf("sheet %s is missing", t.name)
		}
		for i, cells := range sheet.Rows {
			row := make([]any, len(t.columns))
			for j, c := range t.columns {
				at := slices.Index(sheet.Header, c.name)
				if at < 0 {
					return nil, fmt.Errorf("sheet %s: column %s is missing", t.name, c.name)
				}
				var cell any
				if at < len(cells) {
					cell = cells[at]
				}
				v, err := parseCell(c, cell)
				if err != nil {
					// +2: the header row, and sheet rows start at 1.
					return nil, fmt.Errorf("sheet %s row %d column %s: %w", t.name, i+2, c.name, err)
				}
				row[j] = v
				switch {
				case t.name == "blocks" && c.name == "id":
					blockIDs[v] = true
				case c.name == "block_id" && !blockIDs[v]:
					return nil, fmt.Errorf("sheet %s row %d: block %v is not in the blocks sheet", t.name, i+2, v)
				}
			}
			result[t.name] = append(result[t.name], row)
		}
	}
	return result, nil
}

func parseCell(c column, cell any) (any, error) {
	if c.kind == integer {
		switch v := cell.(type) {
		case int64:
			return v, nil
		case float64:
			if v == math.Trunc(v) {
				return int64(v), nil
			}
		case string:
			return strconv.ParseInt(v, 10, 64)
		}
		return nil, fmt.Errorf("%v is not an integer", cell)
	}

	var s string
	switch v := cell.(type) {
	case nil:
		if c.kind == nullableText {
			return nil, nil
		}
	case string:
		s = v
	default:
		s = fmt.Sprint(v)
	}
	// kondate panics on a malformed ID and fails to read a malformed time.
	var err error
	switch c.name {
	case "id", "block_id":
		_, err = uuid.Parse(s)
	case "date":
		_, err = time.Parse(time.DateOnly, s)
	case "created_at", "archived_at":
		_, err = time.Parse(time.DateTime, s)
	}
	return s, err
}
