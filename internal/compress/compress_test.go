package compress

import (
	"context"
	"testing"
)

func TestNormalizeMode(t *testing.T) {
	tests := map[string]string{
		"smart":    "smart",
		"lossy":    "smart",
		"web":      "web",
		"near":     "web",
		"lossless": "lossless",
	}
	for input, want := range tests {
		if got := NormalizeMode(input); got != want {
			t.Errorf("NormalizeMode(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestDetectFormat(t *testing.T) {
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 8)...)
	if got := DetectFormat("photo.bin", png); got != "png" {
		t.Fatalf("got %q, want png", got)
	}
	if got := DetectFormat("photo.JPG", []byte{1, 2, 3}); got != "jpeg" {
		t.Fatalf("got %q, want jpeg", got)
	}
}

func TestImageRejectsUnsupportedFormat(t *testing.T) {
	result := Image(context.Background(), "file.txt", []byte("text"), "lossless", false)
	if result.Error == "" {
		t.Fatal("expected unsupported format error")
	}
}
