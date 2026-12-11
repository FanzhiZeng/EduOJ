package storage

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestFileStore_DirectSourceWhenCacheDisabled(t *testing.T) {
	src := fstest.MapFS{
		"p1/v1/1.in": {Data: []byte("2\n3\n")},
	}
	store := FileStore{Source: src}
	got, err := store.Version(context.Background(), 10, 1, []string{"p1/v1/1.in"})
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	data, err := fs.ReadFile(got, "p1/v1/1.in")
	if err != nil || string(data) != "2\n3\n" {
		t.Fatalf("ReadFile = %q, %v", data, err)
	}
}

func TestFileStore_AtomicSnapshotAndCacheReuse(t *testing.T) {
	srcDir := t.TempDir()
	caseRel := "python-add/v1/1.in"
	fullSrc := filepath.Join(srcDir, filepath.FromSlash(caseRel))
	if err := os.MkdirAll(filepath.Dir(fullSrc), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullSrc, []byte("10\n20\n"), 0600); err != nil {
		t.Fatal(err)
	}

	cacheDir := t.TempDir()
	store := FileStore{Source: os.DirFS(srcDir), CacheDir: cacheDir}

	snap, err := store.Version(context.Background(), 7, 1, []string{caseRel})
	if err != nil {
		t.Fatalf("initial Version: %v", err)
	}
	data, err := fs.ReadFile(snap, caseRel)
	if err != nil || string(data) != "10\n20\n" {
		t.Fatalf("snapshot read = %q, %v", data, err)
	}

	// Remove source to prove subsequent reads serve the local cached snapshot.
	if err := os.Remove(fullSrc); err != nil {
		t.Fatal(err)
	}
	snap2, err := store.Version(context.Background(), 7, 1, []string{caseRel})
	if err != nil {
		t.Fatalf("cached Version: %v", err)
	}
	data2, err := fs.ReadFile(snap2, caseRel)
	if err != nil || string(data2) != "10\n20\n" {
		t.Fatalf("cached snapshot read = %q, %v", data2, err)
	}
}

func TestFileStore_RejectsPathTraversalAndCleansTempDir(t *testing.T) {
	src := fstest.MapFS{
		"good.in": {Data: []byte("ok\n")},
	}
	cacheDir := t.TempDir()
	store := FileStore{Source: src, CacheDir: cacheDir}

	for _, bad := range []string{"../escape.in", "/etc/passwd", ".", "a/../b"} {
		if _, err := store.Version(context.Background(), 9, 1, []string{"good.in", bad}); err == nil {
			t.Errorf("Version accepted invalid path %q", bad)
		}
	}

	if _, err := os.Stat(filepath.Join(cacheDir, "9", "v1")); !os.IsNotExist(err) {
		t.Errorf("target version directory should not exist after failed snapshot, stat err=%v", err)
	}
	entries, err := os.ReadDir(filepath.Join(cacheDir, "9"))
	if err == nil && len(entries) != 0 {
		t.Errorf("expected failed staging dirs to be cleaned up, found %d entries", len(entries))
	}
}
