package problem

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tonyifeosame/sbs-backend/internal/platform/requestctx"
)

func TestWrite(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/missing?token=x", nil)
	r = r.WithContext(requestctx.WithRequestID(r.Context(), "req-1"))
	w := httptest.NewRecorder()
	Write(w, r, NotFound)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != ContentType {
		t.Fatalf("content type %q", ct)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("problems must not be cached")
	}
	var got Problem
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := Problem{Type: "urn:sbs:problem:not-found", Title: "Not found", Status: 404,
		Detail: NotFound.Detail, Instance: "/api/v1/missing", RequestID: "req-1"}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestForStatus(t *testing.T) {
	for _, s := range []int{400, 403, 404, 405, 413, 429, 500, 418} {
		p := ForStatus(s)
		if p.Status != s || p.Type == "" || p.Title == "" {
			t.Fatalf("%d: %+v", s, p)
		}
	}
}
