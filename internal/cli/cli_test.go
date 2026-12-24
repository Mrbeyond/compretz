package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAllowedTypes(t *testing.T) {
	allowed, err := ParseAllowedTypes(".png,*.JPG,webp")
	if err != nil {
		t.Fatal(err)
	}
	for _, extension := range []string{".png", ".jpg", ".webp"} {
		if !allowed[extension] {
			t.Errorf("missing allowed extension %s", extension)
		}
	}
}

func TestCollectSourcesUsesFirstLevelAndLimit(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.jpg", "b.png", "note.txt", "nested"} {
		path := filepath.Join(root, name)
		if name == "nested" {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(path, []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	inputs, err := CollectSources(root, "png,jpg", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 1 {
		t.Fatalf("got %d inputs, want 1", len(inputs))
	}
}

func TestCollectSourcesRejectsMissingSource(t *testing.T) {
	if _, err := CollectSources(filepath.Join(t.TempDir(), "missing"), "png", 20); err == nil {
		t.Fatal("expected missing source error")
	}
}
