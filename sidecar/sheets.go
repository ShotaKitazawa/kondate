package main

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"google.golang.org/api/sheets/v4"
)

const metaSheet = "_meta"

type googleStore struct {
	service       *sheets.Service
	spreadsheetID string
}

func (g *googleStore) sheetIDs(ctx context.Context) (map[string]int64, error) {
	s, err := g.service.Spreadsheets.Get(g.spreadsheetID).Fields("sheets.properties").Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("get spreadsheet: %w", err)
	}
	ids := map[string]int64{}
	for _, sheet := range s.Sheets {
		ids[sheet.Properties.Title] = sheet.Properties.SheetId
	}
	return ids, nil
}

func (g *googleStore) Read(ctx context.Context) (Document, error) {
	ids, err := g.sheetIDs(ctx)
	if err != nil {
		return Document{}, err
	}
	var names []string
	for _, name := range sheetNames() {
		if _, ok := ids[name]; ok {
			names = append(names, name)
		}
	}
	doc := Document{Tables: map[string]Sheet{}}
	if len(names) == 0 {
		return doc, nil
	}
	res, err := g.service.Spreadsheets.Values.BatchGet(g.spreadsheetID).
		Ranges(names...).ValueRenderOption("UNFORMATTED_VALUE").Context(ctx).Do()
	if err != nil {
		return Document{}, fmt.Errorf("get values: %w", err)
	}
	if len(res.ValueRanges) != len(names) {
		return Document{}, fmt.Errorf("got %d ranges, want %d", len(res.ValueRanges), len(names))
	}
	// ValueRanges come back in the order of the requested ranges.
	for i, name := range names {
		sheet := toSheet(res.ValueRanges[i].Values)
		if name != metaSheet {
			doc.Tables[name] = sheet
			continue
		}
		for _, row := range sheet.Rows {
			if len(row) < 2 {
				continue
			}
			switch row[0] {
			case "id":
				doc.ID = fmt.Sprint(row[1])
			case "synced_at":
				doc.SyncedAt = fmt.Sprint(row[1])
			}
		}
	}
	return doc, nil
}

func toSheet(values [][]any) Sheet {
	var sheet Sheet
	for i, row := range values {
		if i == 0 {
			for _, v := range row {
				sheet.Header = append(sheet.Header, fmt.Sprint(v))
			}
			continue
		}
		cells := make([]any, len(row))
		empty := true
		for j, v := range row {
			if v != "" {
				cells[j] = v
				empty = false
			}
		}
		if !empty {
			sheet.Rows = append(sheet.Rows, cells)
		}
	}
	return sheet
}

func sheetNames() []string {
	names := make([]string, 0, len(tables)+1)
	for _, t := range tables {
		names = append(names, t.name)
	}
	return append(names, metaSheet)
}

// Write uses a single batchUpdate, which applies all requests or none.
func (g *googleStore) Write(ctx context.Context, doc Document) error {
	ids, err := g.sheetIDs(ctx)
	if err != nil {
		return err
	}
	content := map[string]Sheet{
		metaSheet: {
			Header: []string{"key", "value"},
			Rows:   [][]any{{"id", doc.ID}, {"synced_at", doc.SyncedAt}},
		},
	}
	for name, sheet := range doc.Tables {
		content[name] = sheet
	}

	var requests []*sheets.Request
	var nextID int64 = 1
	for _, name := range sheetNames() {
		id, ok := ids[name]
		if !ok {
			for slices.Contains(slices.Collect(maps.Values(ids)), nextID) {
				nextID++
			}
			id = nextID
			ids[name] = id
			requests = append(requests, &sheets.Request{AddSheet: &sheets.AddSheetRequest{
				Properties: &sheets.SheetProperties{SheetId: id, Title: name},
			}})
		}
		sheet := content[name]
		requests = append(requests,
			&sheets.Request{UpdateSheetProperties: &sheets.UpdateSheetPropertiesRequest{
				Properties: &sheets.SheetProperties{
					SheetId: id,
					GridProperties: &sheets.GridProperties{
						// A frozen header needs at least one row below it.
						RowCount:       int64(max(len(sheet.Rows)+1, 2)),
						ColumnCount:    int64(len(sheet.Header)),
						FrozenRowCount: 1,
					},
					ForceSendFields: []string{"SheetId"},
				},
				Fields: "gridProperties.rowCount,gridProperties.columnCount,gridProperties.frozenRowCount",
			}},
			&sheets.Request{UpdateCells: &sheets.UpdateCellsRequest{
				// Cells in the range that are not listed in Rows are cleared.
				Range:  &sheets.GridRange{SheetId: id, ForceSendFields: []string{"SheetId"}},
				Rows:   toRowData(sheet),
				Fields: "userEnteredValue",
			}},
		)
	}

	_, err = g.service.Spreadsheets.BatchUpdate(g.spreadsheetID,
		&sheets.BatchUpdateSpreadsheetRequest{Requests: requests}).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("batch update: %w", err)
	}
	return nil
}

func toRowData(sheet Sheet) []*sheets.RowData {
	header := make([]any, len(sheet.Header))
	for i, h := range sheet.Header {
		header[i] = h
	}
	rows := make([]*sheets.RowData, 0, len(sheet.Rows)+1)
	for _, row := range append([][]any{header}, sheet.Rows...) {
		cells := make([]*sheets.CellData, len(row))
		for i, v := range row {
			cells[i] = &sheets.CellData{}
			// Strings are written as stringValue so Sheets never reads them as formulas or dates.
			switch v := v.(type) {
			case nil:
			case int64:
				n := float64(v)
				cells[i].UserEnteredValue = &sheets.ExtendedValue{NumberValue: &n}
			default:
				s := fmt.Sprint(v)
				cells[i].UserEnteredValue = &sheets.ExtendedValue{StringValue: &s}
			}
		}
		rows = append(rows, &sheets.RowData{Values: cells})
	}
	return rows
}
