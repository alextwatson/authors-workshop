package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"authors-workshop/core"
)

// The trash lives inside the project folder so deleted work survives quitting
// the app and travels with the project when it's synced or backed up.
//
//	<project>/.trash/index.json   what was deleted, when, and where from
//	<project>/.trash/items/…      the deleted content itself
const (
	trashDirName   = ".trash"
	trashItemsDir  = "items"
	trashIndexFile = "index.json"
)

// TrashItem is one deleted thing. Two flavours share this record:
//
//   - whole documents ("chapter", "scene", "character", "codex"), where the
//     file itself is moved into the trash and Filename is its original name;
//   - pieces of a document ("outline-node", "note", "pin"…), where the frontend
//     hands over the item as JSON and Filename is empty. Their payload is
//     opaque to Go, exactly like the documents they came out of.
type TrashItem struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Filename    string `json:"filename"`
	Title       string `json:"title"`
	DeletedAt   string `json:"deletedAt"`
	ProjectPath string `json:"projectPath"`
	// Stored is the item's name under .trash/items/.
	Stored string `json:"stored"`
}

// RestoreResult tells the frontend what came back. A document restores itself
// on disk and reports the name it landed under; a piece of a document comes
// back as JSON for the frontend to slot into its parent, since only the
// frontend knows those schemas.
type RestoreResult struct {
	Kind     string `json:"kind"`
	Filename string `json:"filename"`
	Content  string `json:"content"`
}

// isDocKind reports whether a kind is a whole file living in its own directory,
// as opposed to a piece of a document stored as JSON.
func isDocKind(kind string) bool {
	switch kind {
	case "chapter", "scene", "character", "codex":
		return true
	}
	return false
}

func docDir(projectPath, kind string) string {
	switch kind {
	case "scene":
		return filepath.Join(projectPath, manuscriptDir, scenesSubdir)
	case "character":
		return filepath.Join(projectPath, charactersDir)
	case "codex":
		return filepath.Join(projectPath, worldDir, codexDir)
	default:
		return filepath.Join(projectPath, manuscriptDir)
	}
}

func trashRoot(projectPath string) string {
	return filepath.Join(projectPath, trashDirName)
}

func trashItemPath(projectPath, stored string) string {
	return filepath.Join(projectPath, trashDirName, trashItemsDir, stored)
}

// moveFile renames, falling back to copy+delete for cross-device moves.
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Remove(src)
}

func availableName(dir, name string) string {
	if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s-restored-%d%s", base, i, ext)
		if i == 1 {
			candidate = base + "-restored" + ext
		}
		if _, err := os.Stat(filepath.Join(dir, candidate)); os.IsNotExist(err) {
			return candidate
		}
	}
}

// readTrashIndex returns the project's trash contents. A missing or unreadable
// index reads as an empty trash rather than an error — losing the index should
// never stop the app from opening.
func readTrashIndex(projectPath string) []TrashItem {
	data, err := os.ReadFile(filepath.Join(trashRoot(projectPath), trashIndexFile))
	if err != nil {
		return nil
	}
	var index struct {
		Items []TrashItem `json:"items"`
	}
	if json.Unmarshal(data, &index) != nil {
		return nil
	}
	return index.Items
}

func writeTrashIndex(projectPath string, items []TrashItem) error {
	if err := os.MkdirAll(filepath.Join(trashRoot(projectPath), trashItemsDir), 0o755); err != nil {
		return err
	}
	// ProjectPath is context for the frontend, not something worth persisting —
	// a project folder that gets moved would carry a stale copy of its old path.
	stored := make([]TrashItem, len(items))
	copy(stored, items)
	for i := range stored {
		stored[i].ProjectPath = ""
	}
	return writeJSON(
		filepath.Join(trashRoot(projectPath), trashIndexFile),
		struct {
			Version int         `json:"version"`
			Items   []TrashItem `json:"items"`
		}{1, stored},
	)
}

// trashSeq is an item's position in the project's delete order. IDs are handed
// out in sequence, which makes them a finer-grained ordering than DeletedAt —
// that's only second-precision, so two deletes a moment apart would tie.
func trashSeq(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "trash-"))
	if err != nil {
		return 0
	}
	return n
}

// nextTrashID continues the project's numbering across restarts.
func nextTrashID(items []TrashItem) string {
	high := 0
	for _, it := range items {
		if n := trashSeq(it.ID); n > high {
			high = n
		}
	}
	return fmt.Sprintf("trash-%d", high+1)
}

// docTitle digs a display name out of a document so the trash list reads as
// prose rather than filenames. This is the one place Go looks inside the
// frontend's JSON, and only ever for a title.
func docTitle(kind, name string, data []byte) string {
	fallback := strings.TrimSuffix(name, filepath.Ext(name))
	switch kind {
	case "character":
		var c struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(data, &c) == nil && c.Name != "" {
			return c.Name
		}
	case "codex":
		var c struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(data, &c) == nil && c.Title != "" {
			return c.Title
		}
	default:
		if t, _ := core.SplitDoc(string(data), core.FormatForExt(filepath.Ext(name))); t != "" {
			return t
		}
	}
	return fallback
}

func (a *App) trashDoc(projectPath, kind, filename string) error {
	name, err := safeName(filename)
	if err != nil {
		return err
	}
	a.trashMu.Lock()
	defer a.trashMu.Unlock()

	if err := os.MkdirAll(filepath.Join(trashRoot(projectPath), trashItemsDir), 0o755); err != nil {
		return err
	}
	src := filepath.Join(docDir(projectPath, kind), name)
	title := strings.TrimSuffix(name, filepath.Ext(name))
	if data, err := os.ReadFile(src); err == nil {
		title = docTitle(kind, name, data)
	}

	items := readTrashIndex(projectPath)
	id := nextTrashID(items)
	stored := id + "-" + name
	if err := moveFile(src, trashItemPath(projectPath, stored)); err != nil {
		return err
	}
	items = append(items, TrashItem{
		ID:        id,
		Kind:      kind,
		Filename:  name,
		Title:     title,
		DeletedAt: nowStamp(),
		Stored:    stored,
	})
	return writeTrashIndex(projectPath, items)
}

func (a *App) DeleteChapter(projectPath, filename string) error {
	return a.trashDoc(projectPath, "chapter", filename)
}

func (a *App) DeleteScene(projectPath, filename string) error {
	return a.trashDoc(projectPath, "scene", filename)
}

func (a *App) DeleteCharacter(projectPath, filename string) error {
	return a.trashDoc(projectPath, "character", filename)
}

func (a *App) DeleteCodexEntry(projectPath, filename string) error {
	return a.trashDoc(projectPath, "codex", filename)
}

// DeleteItem files away a piece of a document — an outline story point, a
// sticky note, a map pin — that the frontend has just removed from its parent.
// `content` is whatever JSON the frontend needs handed back to put it where it
// was; Go never looks inside it.
func (a *App) DeleteItem(projectPath, kind, title, content string) error {
	if isDocKind(kind) {
		return fmt.Errorf("%q is a document kind; use its Delete method", kind)
	}
	if strings.TrimSpace(kind) == "" {
		return fmt.Errorf("a trashed item needs a kind")
	}
	a.trashMu.Lock()
	defer a.trashMu.Unlock()

	if err := os.MkdirAll(filepath.Join(trashRoot(projectPath), trashItemsDir), 0o755); err != nil {
		return err
	}
	items := readTrashIndex(projectPath)
	id := nextTrashID(items)
	stored := id + ".json"
	if err := writeFileAtomic(trashItemPath(projectPath, stored), []byte(content)); err != nil {
		return err
	}
	items = append(items, TrashItem{
		ID:        id,
		Kind:      kind,
		Title:     strings.TrimSpace(title),
		DeletedAt: nowStamp(),
		Stored:    stored,
	})
	return writeTrashIndex(projectPath, items)
}

// ListTrash returns the project's deleted items, most recently deleted first.
func (a *App) ListTrash(projectPath string) ([]TrashItem, error) {
	a.trashMu.Lock()
	defer a.trashMu.Unlock()
	items := readTrashIndex(projectPath)
	out := make([]TrashItem, 0, len(items))
	for _, it := range items {
		it.ProjectPath = projectPath
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool { return trashSeq(out[i].ID) > trashSeq(out[j].ID) })
	return out, nil
}

// RestoreTrashItem takes an item back out of the trash. Documents are moved
// back into place (under a "-restored" name if the original is taken); pieces
// of a document are handed to the frontend to slot back in.
func (a *App) RestoreTrashItem(projectPath, id string) (RestoreResult, error) {
	a.trashMu.Lock()
	defer a.trashMu.Unlock()

	items := readTrashIndex(projectPath)
	for i, item := range items {
		if item.ID != id {
			continue
		}
		src := trashItemPath(projectPath, item.Stored)
		result := RestoreResult{Kind: item.Kind}

		if isDocKind(item.Kind) {
			dir := docDir(projectPath, item.Kind)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return RestoreResult{}, err
			}
			name := availableName(dir, item.Filename)
			if err := moveFile(src, filepath.Join(dir, name)); err != nil {
				return RestoreResult{}, err
			}
			result.Filename = name
		} else {
			data, err := os.ReadFile(src)
			if err != nil {
				return RestoreResult{}, fmt.Errorf("could not read the trashed item: %w", err)
			}
			result.Content = string(data)
			os.Remove(src)
		}

		items = append(items[:i], items[i+1:]...)
		if err := writeTrashIndex(projectPath, items); err != nil {
			return RestoreResult{}, err
		}
		return result, nil
	}
	return RestoreResult{}, fmt.Errorf("that item is no longer in the trash")
}

// DiscardTrashItem permanently removes a single item.
func (a *App) DiscardTrashItem(projectPath, id string) error {
	a.trashMu.Lock()
	defer a.trashMu.Unlock()
	items := readTrashIndex(projectPath)
	for i, item := range items {
		if item.ID == id {
			os.Remove(trashItemPath(projectPath, item.Stored))
			return writeTrashIndex(projectPath, append(items[:i], items[i+1:]...))
		}
	}
	return nil
}

func (a *App) EmptyTrash(projectPath string) error {
	a.trashMu.Lock()
	defer a.trashMu.Unlock()
	for _, item := range readTrashIndex(projectPath) {
		os.Remove(trashItemPath(projectPath, item.Stored))
	}
	return writeTrashIndex(projectPath, nil)
}
