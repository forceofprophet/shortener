package storage

import (
	"sync"
	"testing"
)

func TestMemoryStore(t *testing.T) {
	store := NewMemory()
	if !store.Put("abc", "alice", "https://пример.рф", "http://localhost:8080/abc") {
		t.Fatal("first insertion should succeed")
	}
	if store.Put("abc", "bob", "https://другойтест.рф", "http://localhost:8080/abc") {
		t.Fatal("duplicate short ID should not overwrite another URL")
	}
	url, ok := store.Resolve("abc")
	if !ok || url != "https://пример.рф" {
		t.Fatalf("unexpected resolved URL: %q, %v", url, ok)
	}
	if _, ok := store.Resolve("nonexistent"); ok {
		t.Fatal("unknown ID should not resolve")
	}
	links := store.List("alice")
	if len(links) != 1 || len(store.List("bob")) != 0 {
		t.Fatalf("per-user separation failed: Alice=%v, Bob=%v", links, store.List("bob"))
	}
	links[0].OriginalURL = "changed" // Изменяется копия, а не данные хранилища.
	if store.List("alice")[0].OriginalURL != "https://пример.рф" {
		t.Fatal("List exposed a mutable internal slice")
	}
}

func TestConcurrentAccess(t *testing.T) {
	store := NewMemory()
	const workers = 100
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := string(rune('A' + i))
			if !store.Put(id, "user", "https://пример.рф", "http://localhost:8080/"+id) {
				t.Errorf("duplicate ID for %q", id)
			}
			store.List("user")
			store.Resolve(id)
		}(i)
	}
	wg.Wait()
	if got := len(store.List("user")); got != workers {
		t.Fatalf("got %d entries, want %d", got, workers)
	}
}
