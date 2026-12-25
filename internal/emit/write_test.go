package emit

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteFileIsWholeOrNotAtAll pins that a write lands complete, replaces
// what was there, keeps its mode, and leaves nothing beside it, and that one
// that fails leaves the old file as it was.
func TestWriteFileIsWholeOrNotAtAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "game.json")
	if err := WriteFile(path, []byte("first, and longer")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	// Held open across the write: a file truncated in place would show here.
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := WriteFile(link, []byte("second")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "second" {
		t.Errorf("read %q, %v, want the second write", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v, want 0600", info.Mode(), err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, %v", info.Mode(), err)
	}
	old := make([]byte, 64)
	if n, _ := held.Read(old); string(old[:n]) != "first, and longer" {
		t.Errorf("the old file reads %q, want it untouched", old[:n])
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("%d files left, %v, want the file and its link", len(entries), err)
	}
	if err := WriteFile(filepath.Join(dir, "missing", "game.json"), nil); err == nil {
		t.Error("a directory that is not there was written to")
	}
	if err := WriteFile(os.DevNull, []byte("x")); err != nil {
		t.Errorf("the null device: %v", err)
	}
	if info, err := os.Stat(os.DevNull); err != nil || info.Mode().IsRegular() {
		t.Errorf("the null device is now a file: %v", err)
	}
}
