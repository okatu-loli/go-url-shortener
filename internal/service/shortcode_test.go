package service

import (
	"regexp"
	"testing"
)

func TestGenerateCode_LengthAndCharset(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-Za-z]+$`)
	for i := 0; i < 100; i++ {
		code, err := generateCode(7)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(code) != 7 {
			t.Fatalf("expected length 7, got %d (%q)", len(code), code)
		}
		if !re.MatchString(code) {
			t.Fatalf("code %q contains non-base62 chars", code)
		}
	}
}

func TestGenerateCode_Unique(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 1000; i++ {
		code, err := generateCode(8)
		if err != nil {
			t.Fatal(err)
		}
		if seen[code] {
			t.Fatalf("duplicate code generated: %q", code)
		}
		seen[code] = true
	}
}
