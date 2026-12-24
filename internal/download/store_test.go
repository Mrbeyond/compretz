package download

import (
	"testing"
	"time"
)

func TestGetDoesNotConsumeEntry(t *testing.T) {
	store := New()
	id, err := store.Put("image.png", "image/png", []byte("png"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		entry, ok := store.Get(id)
		if !ok || entry.Filename != "image.png" {
			t.Fatalf("Get call %d did not return the stored entry", i+1)
		}
	}
}

func TestExpiredEntryIsUnavailable(t *testing.T) {
	store := New()
	id, err := store.Put("image.png", "image/png", []byte("png"), -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get(id); ok {
		t.Fatal("expired entry was returned")
	}
}
