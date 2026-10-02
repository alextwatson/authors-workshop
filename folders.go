package main

import (
	"encoding/json"
	"os"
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
