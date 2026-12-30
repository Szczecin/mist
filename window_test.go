package main

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMistWindowOpacityByThemeAndGlassLevel(t *testing.T) {
	cases := []struct {
		theme string
		level int
		want  byte
	}{
		{"light", 0, mistWindowOpacityLightMin},
		{"light", 100, mistWindowOpacityLightMax},
		{"dark", 0, mistWindowOpacityDarkMin},
		{"dark", 100, mistWindowOpacityDarkMax},
		{"light", defaultGlassLevel, byte(math.Round(float64(mistWindowOpacityLightMin) + float64(mistWindowOpacityLightMax-mistWindowOpacityLightMin)*float64(defaultGlassLevel)/100))},
		{"dark", defaultGlassLevel, byte(math.Round(float64(mistWindowOpacityDarkMin) + float64(mistWindowOpacityDarkMax-mistWindowOpacityDarkMin)*float64(defaultGlassLevel)/100))},
	}
	for _, c := range cases {
		if got := mistWindowOpacity(c.theme, c.level); got != c.want {
			t.Fatalf("opacity(%q,%d) = %d, want %d", c.theme, c.level, got, c.want)
		}
	}
	// Linear: equal slider steps should produce (almost) equal opacity steps.
	lightMid := int(mistWindowOpacity("light", 50))
	if d1, d2 := lightMid-int(mistWindowOpacity("light", 0)), int(mistWindowOpacity("light", 100))-lightMid; d1-d2 > 1 || d2-d1 > 1 {
		t.Fatalf("light opacity should be linear: step1=%d step2=%d", d1, d2)
	}
	for _, level := range []int{0, 25, 55, 90} {
		if mistWindowOpacity("light", level) >= mistWindowOpacity("dark", level) {
			t.Fatalf("level %d: light should be more transparent than dark", level)
		}
	}
	if mistWindowOpacity("light", 99) > mistWindowOpacity("dark", 99) {
		t.Fatal("dark opacity must never be lower than light opacity")
	}
	if mistWindowOpacity("light", 100) != 255 || mistWindowOpacity("dark", 100) != 255 {
		t.Fatal("level 100 should be fully opaque in both themes")
	}
	prev := mistWindowOpacity("light", 0)
	for level := 1; level <= 100; level++ {
		cur := mistWindowOpacity("light", level)
		if cur < prev {
			t.Fatalf("opacity should not decrease with level %d (%d < %d)", level, cur, prev)
		}
		prev = cur
	}
	if mistWindowApplyAppearance("sepia", 50) {
		t.Fatal("invalid theme must be rejected")
	}
	if mistWindowApplyAppearance("dark", -1) || mistWindowApplyAppearance("dark", 101) {
		t.Fatal("out-of-range glass level must be rejected")
	}
	if mistWindowApplyAppearance("dark", 50) {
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
