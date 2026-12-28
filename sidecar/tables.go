package main

type kind int

const (
	text kind = iota
	nullableText
	integer
)

type column struct {
	name string
	kind kind
}

type table struct {
	name    string
	columns []column
	// clause follows "SELECT ... FROM <name> AS t".
	clause string
}

func (t table) header() []string {
	h := make([]string, len(t.columns))
	for i, c := range t.columns {
		h[i] = c.name
	}
	return h
}

// Columns are listed in the order a person reads them on the sheet.
// blocks must stay in rowid order: kondate uses it as the order of blocks.
var tables = []table{
	{
		name: "blocks",
		columns: []column{
			{"created_at", text},
			{"archived_at", nullableText},
			{"id", text},
		},
		clause: "ORDER BY t.rowid",
	},
	{
		name: "day_entries",
		columns: []column{
			{"date", text},
			{"lunch", nullableText},
			{"dinner", nullableText},
			{"note", nullableText},
			{"id", text},
			{"block_id", text},
		},
		clause: "JOIN blocks AS b ON b.id = t.block_id ORDER BY t.date, b.rowid",
	},
	{
		name: "shopping_items",
		columns: []column{
			{"name", text},
			{"category", text},
			{"note", nullableText},
			{"checked", integer},
			{"sort_order", integer},
			{"created_at", text},
			{"id", text},
			{"block_id", text},
		},
		clause: "JOIN blocks AS b ON b.id = t.block_id ORDER BY b.rowid, t.sort_order, t.created_at",
	},
}
