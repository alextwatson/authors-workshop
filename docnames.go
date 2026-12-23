package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// docPrefix maps a document kind to the start of its numbered filenames.
var docPrefix = map[string]string{
	"chapter":   "chapter",
	"scene":     "scene",
	"character": "character",
	"codex":     "entry",
}

// NextFilename picks the filename for a new document ("chapter", "scene",
// "character" or "codex"): one past the highest number still in use.
//
// Map pins, outline cards, Part dividers and the like point at documents by
// filename, so a deleted document's name can't be handed to a new one while
// anything still mentions it. "In use" therefore covers the files on disk,
// everything in the trash, and every link saved in the project. Links are found
// as quoted filename strings, the way SetManuscriptFormat remaps them, so Go
// still needn't know the frontend's schemas.
func (a *App) NextFilename(projectPath, kind string) (string, error) {
	prefix, ok := docPrefix[kind]
	if !ok {
		return "", fmt.Errorf("unknown document kind: %q", kind)
	}
	ext := ".json"
	if kind == "chapter" || kind == "scene" {
		meta, err := readProjectMeta(projectPath)
		if err != nil {
			return "", err
		}
		ext = manuscriptExt(meta.ManuscriptFormat)
	}

	a.trashMu.Lock()
	defer a.trashMu.Unlock()

	// Extensions are interchangeable: switching manuscript format renames files.
	pattern := regexp.MustCompile(`"` + prefix + `-(\d+)(?:-restored(?:-\d+)?)?\.(?:md|txt|json)"`)
	high := 0
	note := func(text string) {
		for _, m := range pattern.FindAllStringSubmatch(text, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil && n > high {
				high = n
			}
		}
	}

	manuscript := filepath.Join(projectPath, manuscriptDir)
	for _, dir := range []string{
		projectPath,
		manuscript,
		// A scene made into a chapter keeps its scene-NN name, so both
		// manuscript folders count for both kinds.
		filepath.Join(manuscript, scenesSubdir),
		filepath.Join(projectPath, charactersDir),
		filepath.Join(projectPath, worldDir),
		filepath.Join(projectPath, worldDir, codexDir),
		trashRoot(projectPath),
		filepath.Join(trashRoot(projectPath), trashItemsDir),
	} {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			note(`"` + entry.Name() + `"`)
			// Links only live in JSON; chapter and scene text is prose.
			if !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return "", err
			}
			note(string(data))
		}
	}
	return fmt.Sprintf("%s-%02d%s", prefix, high+1, ext), nil
}
