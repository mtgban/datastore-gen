package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPagedCardsRefusesACycle pins that a list whose next links never end is
// an error, not a list cut short.
func TestPagedCardsRefusesACycle(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"data":[{"slug":"a"}],"meta":{"next":%q}}`, server.URL)
	}))
	defer server.Close()
	if data, err := pagedCards(server.URL); err == nil {
		t.Errorf("a cycle read as a list of %d bytes", len(data))
	}
}
