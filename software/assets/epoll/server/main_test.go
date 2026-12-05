package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFakeHandler(t *testing.T) {
	mux := newMux()

	req := httptest.NewRequest(http.MethodGet, "/fake1/0.01", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ok path=/fake1/0.01") {
		t.Fatalf("unexpected body: %q", rec.Body.String())
	}

	badReq := httptest.NewRequest(http.MethodGet, "/fake1/abc", nil)
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid seconds, got %d", badRec.Code)
	}
}
