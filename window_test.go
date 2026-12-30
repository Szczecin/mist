package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMistWindowOpacityByTheme(t *testing.T) {
	if got := mistWindowOpacity("light"); got != mistWindowOpacityLight {
		t.Fatalf("light opacity = %d, want %d", got, mistWindowOpacityLight)
	}
	if got := mistWindowOpacity("dark"); got != mistWindowOpacityDark {
		t.Fatalf("dark opacity = %d, want %d", got, mistWindowOpacityDark)
	}
	if got := mistWindowOpacity("anything-else"); got != mistWindowOpacityLight {
		t.Fatalf("fallback opacity = %d, want light %d", got, mistWindowOpacityLight)
	}
	if mistWindowOpacityLight >= mistWindowOpacityDark {
		t.Fatalf("light opacity (%d) should be more transparent than dark (%d)", mistWindowOpacityLight, mistWindowOpacityDark)
	}
	if mistWindowApplyTheme("sepia") {
		t.Fatal("invalid theme must be rejected")
	}
	if mistWindowApplyTheme("dark") {
		t.Fatal("theme action must report unavailable without an open window")
	}
}

func TestRequestShowExistingWindow(t *testing.T) {
	var gotPath, gotMethod, gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod, gotToken = r.URL.Path, r.Method, r.Header.Get("X-Mist-Token")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if !requestShowExistingWindow(srv.URL+"/", "tok-123") {
		t.Fatal("expected true for 200 response")
	}
	if gotPath != "/api/window/show" || gotMethod != http.MethodPost || gotToken != "tok-123" {
		t.Fatalf("unexpected request: %s %s token=%q", gotMethod, gotPath, gotToken)
	}

	denied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer denied.Close()
	if requestShowExistingWindow(denied.URL, "bad") {
		t.Fatal("expected false for 403 response")
	}
	if requestShowExistingWindow("http://127.0.0.1:1", "tok") {
		t.Fatal("expected false when no server is listening")
	}
}
