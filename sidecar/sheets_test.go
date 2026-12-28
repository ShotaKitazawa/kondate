package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

func newGoogleStore(t *testing.T, handler http.HandlerFunc) *googleStore {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	service, err := sheets.NewService(context.Background(),
		option.WithEndpoint(server.URL), option.WithoutAuthentication())
	require.NoError(t, err)
	return &googleStore{service: service, spreadsheetID: "sid"}
}

func TestGoogleStore_Write_ReplacesEverySheetInOneRequest(t *testing.T) {
	var bodies []string
	store := newGoogleStore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"sheets":[{"properties":{"sheetId":0,"title":"blocks"}}]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		_, _ = io.WriteString(w, `{}`)
	})

	err := store.Write(context.Background(), Document{ID: "db", Tables: map[string]Sheet{
		"blocks":         {Header: []string{"id"}, Rows: [][]any{{"=A1"}}},
		"day_entries":    {Header: []string{"note"}, Rows: [][]any{{nil}}},
		"shopping_items": {Header: []string{"checked"}, Rows: [][]any{{int64(0)}}},
	}})

	require.NoError(t, err)
	require.Len(t, bodies, 1)
	var req struct {
		Requests []map[string]json.RawMessage `json:"requests"`
	}
	require.NoError(t, json.Unmarshal([]byte(bodies[0]), &req))
	kinds := map[string]int{}
	for _, r := range req.Requests {
		for k := range r {
			kinds[k]++
		}
	}
	assert.Equal(t, map[string]int{"addSheet": 3, "updateSheetProperties": 4, "updateCells": 4}, kinds)
	assert.Contains(t, bodies[0], `"range":{"sheetId":0}`)
	assert.Contains(t, bodies[0], `{"stringValue":"=A1"}`)
	assert.Contains(t, bodies[0], `{"numberValue":0}`)
	assert.NotContains(t, bodies[0], "formulaValue")
}

func TestGoogleStore_Read_ParsesExistingSheets(t *testing.T) {
	store := newGoogleStore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v4/spreadsheets/sid" {
			_, _ = io.WriteString(w, `{"sheets":[{"properties":{"title":"day_entries"}},{"properties":{"sheetId":1,"title":"_meta"}}]}`)
			return
		}
		assert.Equal(t, []string{"day_entries", "_meta"}, r.URL.Query()["ranges"])
		_, _ = io.WriteString(w, `{"valueRanges":[
			{"values":[["date","lunch","dinner"],["2026-01-09","","鍋"],[]]},
			{"values":[["key","value"],["id","db"]]}]}`)
	})

	doc, err := store.Read(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "db", doc.ID)
	assert.Equal(t, [][]any{{"2026-01-09", nil, "鍋"}}, doc.Tables["day_entries"].Rows)
}
