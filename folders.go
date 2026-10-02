package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sync"
)

// Folder access that survives a relaunch. Every project folder the writer picks
// (create, open, clone) gets a bookmark (bookmark_darwin.go), saved in the app's
// own support folder — never in the project. Loading a project by path, as the
// recent-projects list does, re-opens access through its bookmark first.

var (
	foldersMu sync.Mutex
	// unlocked holds the folders already re-opened this session, so each
	// bookmark is resolved once rather than on every load.
	unlocked = map[string]bool{}
)

// bookmarksPath is where bookmarks are kept. In the sandbox the user config dir
// is inside the app's container.
func bookmarksPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "com.authorsworkshop", "bookmarks.json"), nil
}

// loadBookmarks reads the saved bookmarks; a missing or unreadable file is empty.
func loadBookmarks() map[string][]byte {
	m := map[string][]byte{}
	if p, err := bookmarksPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			json.Unmarshal(data, &m)
		}
	}
	return m
}

func saveBookmarks(m map[string][]byte) {
	p, err := bookmarksPath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	writeJSON(p, m)
}

// rememberFolder bookmarks a folder the writer just picked, while the dialog's
// permission still holds. Failing to is harmless outside the sandbox, so it's
// silent.
func rememberFolder(path string) {
	path = filepath.Clean(path)
	data := createBookmark(path)
	if data == nil {
		return
	}
	foldersMu.Lock()
	defer foldersMu.Unlock()
	m := loadBookmarks()
	m[path] = data
	saveBookmarks(m)
	unlocked[path] = true
}

// unlockFolder re-opens access to a folder bookmarked in an earlier session. A
// folder with no bookmark is left alone: outside the sandbox it needs none.
func unlockFolder(path string) {
	path = filepath.Clean(path)
	foldersMu.Lock()
	defer foldersMu.Unlock()
	if unlocked[path] {
		return
	}
	m := loadBookmarks()
	data, ok := m[path]
	if !ok {
		return
	}
	resolved, stale, ok := openBookmark(data)
	if !ok {
		delete(m, path) // the folder is gone
		saveBookmarks(m)
		return
	}
	unlocked[path] = true
	if stale {
		if fresh := createBookmark(resolved); fresh != nil {
			m[path] = fresh
			saveBookmarks(m)
		}
	}
}

// booksFolder is where the "create" and "clone" pickers start: the writer's
// real Documents folder (user.Current, not the sandbox container's home). Left
// to itself the picker reopens wherever it was last — usually inside the book
// that's open — which is how one book ends up nested in another.
func booksFolder() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return filepath.Join(u.HomeDir, "Documents")
	}
	return ""
}

// checkNotInsideBook refuses a destination folder that is a book, or is inside
// one: the new book's files would land in the other book's folder — and in its
// version history and GitHub backup, if it has them.
func checkNotInsideBook(parent string) error {
	for dir := filepath.Clean(parent); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, projectFile)); err == nil {
			return fmt.Errorf("that folder is inside your book “%s”. Choose a folder outside it — Documents works well", filepath.Base(dir))
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}
