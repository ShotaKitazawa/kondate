package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestStaticHandlerServesIndexWithoutRedirect(t *testing.T) {
	const index = "<!doctype html><title>index</title>"
	h := staticHandler(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(index)}})

	for _, target := range []string{"/", "/index.html", "/index.html?code=abc&state=xyz"} {
		t.Run(target, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
			}
			if got := w.Body.String(); got != index {
				t.Errorf("body = %q, want %q", got, index)
			}
		})
	}
}
