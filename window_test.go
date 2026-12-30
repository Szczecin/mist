package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMistWindowOpacityStaysConstantAcrossGlassLevels(t *testing.T) {
	if mistWindowOpacity("light") != mistWindowOpacityLight {
		t.Fatalf("light opacity = %d, want %d", mistWindowOpacity("light"), mistWindowOpacityLight)
	}
	if mistWindowOpacity("dark") != mistWindowOpacityDark {
		t.Fatalf("dark opacity = %d, want %d", mistWindowOpacity("dark"), mistWindowOpacityDark)
	}
	if mistWindowOpacityLight >= mistWindowOpacityDark {
		t.Fatal("dark window opacity should be higher than light for white-text contrast")
	}
	// The glass slider only moves CSS glass layers; applying an appearance
	// action must keep the window alpha fixed for every valid level.
	for _, level := range []int{0, 1, 50, 100} {
		if mistWindowApplyAppearance("light", level) {
			t.Fatalf("appearance action must report unavailable without an open window (level %d)", level)
		}
	}
	if mistWindowApplyAppearance("sepia", 50) {
		t.Fatal("invalid theme must be rejected")
	}
	if mistWindowApplyAppearance("dark", -1) || mistWindowApplyAppearance("dark", 101) {
		t.Fatal("out-of-range glass level must be rejected")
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
