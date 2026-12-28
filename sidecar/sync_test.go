package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	blockOld = "ffffffff-0000-0000-0000-000000000001"
	blockNew = "00000000-0000-0000-0000-000000000002"
)

type memoryStore struct {
	doc    Document
	writes int
}

func (m *memoryStore) Read(context.Context) (Document, error) { return m.doc, nil }

func (m *memoryStore) Write(_ context.Context, doc Document) error {
	m.doc = doc
	m.writes++
	return nil
}

// newDB creates a database with the schema that kondate uses.
func newDB(t *testing.T) *sql.DB {
	t.Helper()
	schema, err := os.ReadFile("../backend/internal/database/schema.sql")
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "app.db")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	db, err := openDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	return db
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`
		INSERT INTO blocks (id, created_at, archived_at) VALUES
			('` + blockOld + `', '2026-01-01 00:00:00', '2026-01-08 00:00:00'),
			('` + blockNew + `', '2026-01-08 00:00:00', NULL);
		INSERT INTO day_entries (id, block_id, date, note, lunch, dinner) VALUES
			('11111111-0000-0000-0000-000000000001', '` + blockNew + `', '2026-01-09', NULL, '=1+1', 'カレー');
		INSERT INTO shopping_items (id, block_id, name, note, sort_order, checked, created_at) VALUES
			('22222222-0000-0000-0000-000000000001', '` + blockNew + `', '玉ねぎ', '2個', 3, 1, '2026-01-08 01:02:03');
	`)
	require.NoError(t, err)
}

func syncOnce(t *testing.T, db *sql.DB, store Store) {
	t.Helper()
	_, err := (&syncer{db: db, store: store}).sync(context.Background())
	require.NoError(t, err)
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n))
	return n
}

func TestOpenDB_DoesNotCreateMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	db, err := openDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	assert.Error(t, db.Ping())
	assert.NoFileExists(t, path)
}

func TestTables_CoverEveryColumnOfTheSchema(t *testing.T) {
	db := newDB(t)
	mirrored := map[string][]string{}
	for _, tbl := range tables {
		mirrored[tbl.name] = tbl.header()
	}

	rows, err := db.Query(`SELECT m.name, p.name FROM sqlite_master AS m, pragma_table_info(m.name) AS p WHERE m.type = 'table'`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	schema := map[string][]string{}
	for rows.Next() {
		var table, column string
		require.NoError(t, rows.Scan(&table, &column))
		schema[table] = append(schema[table], column)
	}
	require.NoError(t, rows.Err())

	require.Len(t, schema, len(mirrored))
	for name, columns := range schema {
		assert.ElementsMatch(t, columns, mirrored[name], name)
	}
}

func TestSync_WritesOnlyWhenDataChanges(t *testing.T) {
	db := newDB(t)
	seed(t, db)
	store := &memoryStore{}
	s := &syncer{db: db, store: store}

	for range 2 {
		_, err := s.sync(context.Background())
		require.NoError(t, err)
	}
	assert.Equal(t, 1, store.writes)

	_, err := db.Exec(`UPDATE shopping_items SET checked = 0`)
	require.NoError(t, err)
	_, err = s.sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, store.writes)
}

func TestSync_OmitsRowsOfDeletedBlocks(t *testing.T) {
	db := newDB(t)
	seed(t, db)
	_, err := db.Exec(`DELETE FROM blocks WHERE id = ?`, blockNew)
	require.NoError(t, err)
	store := &memoryStore{}

	syncOnce(t, db, store)

	assert.Empty(t, store.doc.Tables["day_entries"].Rows)
	assert.Empty(t, store.doc.Tables["shopping_items"].Rows)
}

func TestSync_DoesNotOverwriteAfterDatabaseIsLost(t *testing.T) {
	original := newDB(t)
	seed(t, original)
	store := &memoryStore{}
	syncOnce(t, original, store)

	replaced := newDB(t)
	_, err := (&syncer{db: replaced, store: store}).sync(context.Background())

	assert.ErrorIs(t, err, errForeignData)
	assert.Equal(t, 1, store.writes)
}

func TestRestore_RebuildsDatabaseAndResumesSync(t *testing.T) {
	original := newDB(t)
	seed(t, original)
	store := &memoryStore{}
	syncOnce(t, original, store)

	replaced := newDB(t)
	// kondate creates an empty block on the first request after a data loss.
	_, err := replaced.Exec(`INSERT INTO blocks (id) VALUES ('33333333-0000-0000-0000-000000000001')`)
	require.NoError(t, err)
	require.NoError(t, restore(context.Background(), replaced, store, false))

	want, err := export(context.Background(), original)
	require.NoError(t, err)
	got, err := export(context.Background(), replaced)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	var latest string
	require.NoError(t, replaced.QueryRow(`SELECT id FROM blocks ORDER BY rowid DESC LIMIT 1`).Scan(&latest))
	assert.Equal(t, blockNew, latest)

	syncOnce(t, replaced, store)
}

func TestRestore_RefusesToReplaceDataWithoutForce(t *testing.T) {
	db := newDB(t)
	seed(t, db)
	store := &memoryStore{}
	syncOnce(t, db, store)
	_, err := db.Exec(`UPDATE day_entries SET dinner = '鍋'`)
	require.NoError(t, err)

	assert.ErrorIs(t, restore(context.Background(), db, store, false), errNotEmpty)
	require.NoError(t, restore(context.Background(), db, store, true))

	var dinner string
	require.NoError(t, db.QueryRow(`SELECT dinner FROM day_entries`).Scan(&dinner))
	assert.Equal(t, "カレー", dinner)
}

func TestRestore_LeavesDatabaseUntouchedOnInvalidSheet(t *testing.T) {
	tests := map[string]func(Document){
		"malformed ID":   func(d Document) { d.Tables["day_entries"].Rows[0][4] = "x" },
		"malformed date": func(d Document) { d.Tables["day_entries"].Rows[0][0] = "1/9" },
		"unknown block":  func(d Document) { d.Tables["shopping_items"].Rows[0][7] = "44444444-0000-0000-0000-000000000001" },
		"bad category":   func(d Document) { d.Tables["shopping_items"].Rows[0][1] = "drink" },
		"missing sheet":  func(d Document) { delete(d.Tables, "shopping_items") },
		"no blocks":      func(d Document) { d.Tables["blocks"] = Sheet{Header: d.Tables["blocks"].Header} },
		"missing column": func(d Document) { d.Tables["blocks"].Header[2] = "uuid" },
		"not an integer": func(d Document) { d.Tables["shopping_items"].Rows[0][3] = 0.5 },
	}
	for name, breakSheet := range tests {
		t.Run(name, func(t *testing.T) {
			source := newDB(t)
			seed(t, source)
			store := &memoryStore{}
			syncOnce(t, source, store)
			breakSheet(store.doc)
			target := newDB(t)
			_, err := target.Exec(`INSERT INTO blocks (id) VALUES ('33333333-0000-0000-0000-000000000001')`)
			require.NoError(t, err)

			assert.Error(t, restore(context.Background(), target, store, false))

			assert.Equal(t, 1, count(t, target, "blocks"))
			assert.Zero(t, count(t, target, "shopping_items"))
		})
	}
}
