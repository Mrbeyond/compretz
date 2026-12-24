package setup

import (
	"testing"
)

func TestNormalizePolicy(t *testing.T) {
	tests := map[string]string{
		"keep":    "keep",
		"install": "keep",
		"cleanup": "cleanup",
		"temp":    "cleanup",
		"skip":    "skip",
		"unknown": "",
	}
	for input, want := range tests {
		if got := NormalizePolicy(input); got != want {
			t.Errorf("NormalizePolicy(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestMissingRequiredTools(t *testing.T) {
	statuses := []ToolStatus{
		{Name: "oxipng", Available: true},
		{Name: "cwebp", Available: false},
		{Name: "jpegtran", Available: true},
		{Name: "pngquant", Available: false},
	}
	missing := MissingRequiredTools(statuses, "lossless")
	if len(missing) != 1 || missing[0] != "cwebp" {
		t.Fatalf("lossless missing=%v, want [cwebp]", missing)
	}
}

func TestMapBrewPackagesDeduplicates(t *testing.T) {
	packages := MapBrewPackages([]string{"cwebp", "dwebp", "jpegtran", "pngquant"})
	if len(packages) != 3 {
		t.Fatalf("got %v, want 3 packages", packages)
	}
}
