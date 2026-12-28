package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

// openDB opens the database that kondate owns.
func openDB(path string) (*sql.DB, error) {
	// Not mode=rwc: an empty database created here would look like real data loss.
	db, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// databaseID returns the ID that ties this database to a spreadsheet, creating it on first use.
func databaseID(ctx context.Context, db *sql.DB) (string, error) {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS sheets_sync_meta (id TEXT NOT NULL)`); err != nil {
		return "", err
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO sheets_sync_meta (id) SELECT ? WHERE NOT EXISTS (SELECT 1 FROM sheets_sync_meta)`,
		uuid.NewString()); err != nil {
		return "", err
	}
	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM sheets_sync_meta`).Scan(&id)
	return id, err
}

// export reads every mirrored table in a single transaction.
func export(ctx context.Context, db *sql.DB) (map[string]Sheet, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	result := make(map[string]Sheet, len(tables))
	for _, t := range tables {
		sheet, err := exportTable(ctx, tx, t)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", t.name, err)
		}
		result[t.name] = sheet
	}
	return result, nil
}

func exportTable(ctx context.Context, tx *sql.Tx, t table) (_ Sheet, err error) {
	exprs := make([]string, len(t.columns))
	for i, c := range t.columns {
		if c.kind == integer {
			exprs[i] = "t." + c.name
		} else {
			// Not the bare column: the driver would reformat DATETIME values.
			exprs[i] = "CAST(t." + c.name + " AS TEXT)"
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+strings.Join(exprs, ", ")+" FROM "+t.name+" AS t "+t.clause)
	if err != nil {
		return Sheet{}, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	sheet := Sheet{Header: t.header()}
	for rows.Next() {
		values := make([]any, len(t.columns))
		dest := make([]any, len(values))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return Sheet{}, err
		}
		sheet.Rows = append(sheet.Rows, values)
	}
	return sheet, rows.Err()
}
