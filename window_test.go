package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMistWindowOpacityByThemeAndGlass(t *testing.T) {
	cases := []struct {
		theme, glass string
		want         byte
	}{
		{"light", "clear", mistWindowOpacityLightClear},
		{"light", "standard", mistWindowOpacityLightStandard},
		{"light", "solid", mistWindowOpacityLightSolid},
		{"dark", "clear", mistWindowOpacityDarkClear},
		{"dark", "standard", mistWindowOpacityDarkStandard},
		{"dark", "solid", mistWindowOpacityDarkSolid},
		{"light", "", mistWindowOpacityLightStandard}, // fallback = standard
	}
	for _, c := range cases {
		if got := mistWindowOpacity(c.theme, c.glass); got != c.want {
			t.Fatalf("opacity(%q,%q) = %d, want %d", c.theme, c.glass, got, c.want)
		}
	}
	for _, g := range []string{"clear", "standard", "solid"} {
		if mistWindowOpacity("light", g) >= mistWindowOpacity("dark", g) {
			t.Fatalf("glass %q: light should be more transparent than dark", g)
		}
	}
	if mistWindowOpacity("light", "clear") >= mistWindowOpacity("light", "standard") ||
		mistWindowOpacity("light", "standard") >= mistWindowOpacity("light", "solid") {
		t.Fatal("clear < standard < solid should hold")
	}
	if mistWindowApplyAppearance("sepia", "standard") {
		t.Fatal("invalid theme must be rejected")
	}
	if mistWindowApplyAppearance("dark", "bubble") {
		t.Fatal("invalid glass strength must be rejected")
	}
	if mistWindowApplyAppearance("dark", "standard") {
		t.Fatal("appearance action must report unavailable without an open window")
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
