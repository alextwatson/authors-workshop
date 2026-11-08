package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"authors-workshop/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails-bound backend. All methods take the project path explicitly
// so the frontend remains the single source of truth for which project is open.
type App struct {
	ctx context.Context

	// The trash lives on disk inside each project; this only serializes the
	// read-modify-write of a project's trash index.
	trashMu sync.Mutex
}

func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	startTips()
}

// CreateProject asks the user where to create a new project, then scaffolds
// the full folder structure there. Returns nil (no error) if the user cancels.
func (a *App) CreateProject(name string) (*Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("project name cannot be empty")
	}
	parent, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose where to create your project",
		DefaultDirectory:     booksFolder(),
		CanCreateDirectories: true,
	})
	if err != nil {
		return nil, err
	}
	if parent == "" {
		return nil, nil
	}
	if err := checkNotInsideBook(parent); err != nil {
		return nil, err
	}
	dir := filepath.Join(parent, slugify(name))
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("a folder named %q already exists there", filepath.Base(dir))
	}
	now := nowStamp()
	meta := ProjectMeta{
		Name:             name,
		WordCountGoal:    80000,
		DailyWordGoal:    500,
		CreatedAt:        now,
		UpdatedAt:        now,
		Focus:            defaultFocusSettings(),
		ManuscriptFormat: "md",
	}
	if err := scaffoldProject(dir, meta); err != nil {
		return nil, fmt.Errorf("could not create project: %w", err)
	}
	rememberFolder(dir)
	return &Project{Path: dir, Meta: meta}, nil
}

// OpenProject asks the user to pick an existing project folder.
// Returns nil (no error) if the user cancels.
func (a *App) OpenProject() (*Project, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Open a project folder",
	})
	if err != nil {
		return nil, err
	}
	if dir == "" {
		return nil, nil
	}
	p, err := a.LoadProject(dir)
	if err == nil {
		rememberFolder(dir)
	}
	return p, err
}

// LoadProject reads a project from a known path (e.g. a recent-projects list),
// first re-opening sandbox access to it if it was picked in an earlier session.
func (a *App) LoadProject(projectPath string) (*Project, error) {
	unlockFolder(projectPath)
	meta, err := readProjectMeta(projectPath)
	if errors.Is(err, fs.ErrPermission) {
		return nil, fmt.Errorf("macOS needs your permission to open this folder again. Use “Open Project” and choose it once more")
	}
	if err != nil {
		return nil, err
	}
	return &Project{Path: projectPath, Meta: meta, Reader: core.IsReaderCopy(projectPath)}, nil
}

// SaveProjectMeta writes project.json, stamping UpdatedAt. Returns the saved meta.
func (a *App) SaveProjectMeta(projectPath string, meta ProjectMeta) (*ProjectMeta, error) {
	meta.UpdatedAt = nowStamp()
	if meta.Focus == nil {
		meta.Focus = defaultFocusSettings()
	}
	meta.ManuscriptFormat = core.NormalizeFormat(meta.ManuscriptFormat)
	if err := writeJSON(filepath.Join(projectPath, projectFile), meta); err != nil {
		return nil, fmt.Errorf("could not save project: %w", err)
	}
	return &meta, nil
}

// SetManuscriptFormat switches the whole manuscript between markdown (.md, with
// "# " title headings) and plain text (.txt, title on the first line). Every
// chapter and scene file is rewritten in the new format and renamed, and the
// filename references stored in order.json and outline.json are remapped to
// match so nothing is orphaned. Returns the updated, saved meta.
func (a *App) SetManuscriptFormat(projectPath, format string) (*ProjectMeta, error) {
	newFormat := core.NormalizeFormat(format)
	meta, err := readProjectMeta(projectPath)
	if err != nil {
		return nil, err
	}
	oldFormat := core.NormalizeFormat(meta.ManuscriptFormat)
	if oldFormat == newFormat {
		meta.ManuscriptFormat = newFormat
		return a.SaveProjectMeta(projectPath, meta)
	}
	oldExt := manuscriptExt(oldFormat)
	newExt := manuscriptExt(newFormat)

	// Rewrite + rename every chapter and scene file, recording old->new names.
	renames := map[string]string{}
	for _, dir := range []string{
		filepath.Join(projectPath, manuscriptDir),
		filepath.Join(projectPath, manuscriptDir, scenesSubdir),
	} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(name), oldExt) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				return nil, err
			}
			title, body := core.SplitDoc(string(data), oldFormat)
			newName := strings.TrimSuffix(name, filepath.Ext(name)) + newExt
			if err := writeFileAtomic(filepath.Join(dir, newName), []byte(core.SerializeDoc(title, body, newFormat))); err != nil {
				return nil, err
			}
			if newName != name {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					return nil, err
				}
			}
			renames[name] = newName
		}
	}

	// Remap order.json (chapter/scene lists and Part anchors).
	o := readManuscriptOrder(projectPath)
	remap := func(files []string) {
		for i, f := range files {
			if nn, ok := renames[f]; ok {
				files[i] = nn
			}
		}
	}
	remap(o.Chapters)
	remap(o.Scenes)
	for i := range o.Parts {
		if nn, ok := renames[o.Parts[i].Before]; ok {
			o.Parts[i].Before = nn
		}
	}
	if err := writeJSON(filepath.Join(projectPath, manuscriptDir, orderFile), o); err != nil {
		return nil, err
	}

	// Remap outline.json. It's opaque to Go, but scene/chapter references are
	// stored as quoted filename strings, so a targeted quoted replacement is
	// precise (a bare filename inside prose won't carry surrounding quotes).
	outlinePath := filepath.Join(projectPath, outlineFile)
	if data, err := os.ReadFile(outlinePath); err == nil {
		s := string(data)
		for old, nn := range renames {
			if old != nn {
				s = strings.ReplaceAll(s, `"`+old+`"`, `"`+nn+`"`)
			}
		}
		if err := writeFileAtomic(outlinePath, []byte(s)); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	meta.ManuscriptFormat = newFormat
	return a.SaveProjectMeta(projectPath, meta)
}

// ExportManuscript stitches every chapter, in the user's chosen order and with
// its Part dividers, into a single file in the requested format ("md" or
// "txt"), then saves it wherever the user picks. The export format is
// independent of how the manuscript is stored on disk. Returns the saved path,
// or "" if the user cancels the save dialog.
func (a *App) ExportManuscript(projectPath, format string) (string, error) {
	exportFormat := core.NormalizeFormat(format)
	meta, err := readProjectMeta(projectPath)
	if err != nil {
		return "", err
	}
	storeFormat := core.NormalizeFormat(meta.ManuscriptFormat)

	chapters, err := a.ListChapters(projectPath)
	if err != nil {
		return "", err
	}
	partBefore := map[string]string{}
	for _, p := range readManuscriptOrder(projectPath).Parts {
		if strings.TrimSpace(p.Label) != "" {
			partBefore[p.Before] = strings.TrimSpace(p.Label)
		}
	}
	// With Parts present, chapters sit a level below them in markdown.
	chapterHeading := "# "
	if len(partBefore) > 0 {
		chapterHeading = "## "
	}

	var b strings.Builder
	for _, ch := range chapters {
		if label, ok := partBefore[ch.Filename]; ok {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			if exportFormat == "txt" {
				b.WriteString(strings.ToUpper(label) + "\n\n")
			} else {
				b.WriteString("# " + label + "\n\n")
			}
		}
		data, err := os.ReadFile(filepath.Join(projectPath, manuscriptDir, ch.Filename))
		if err != nil {
			return "", err
		}
		title, body := core.SplitDoc(string(data), storeFormat)
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		if strings.TrimSpace(title) != "" {
			if exportFormat == "txt" {
				b.WriteString(strings.TrimSpace(title) + "\n\n")
			} else {
				b.WriteString(chapterHeading + strings.TrimSpace(title) + "\n\n")
			}
		}
		b.WriteString(strings.TrimRight(body, "\n"))
		b.WriteString("\n")
	}

	defaultName := slugify(meta.Name)
	if defaultName == "untitled-project" {
		defaultName = "manuscript"
	}
	ext := manuscriptExt(exportFormat)
	display := "Markdown (*.md)"
	if exportFormat == "txt" {
		display = "Plain text (*.txt)"
	}
	dest, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:                "Export manuscript",
		DefaultFilename:      defaultName + ext,
		CanCreateDirectories: true,
		Filters:              []runtime.FileFilter{{DisplayName: display, Pattern: "*" + ext}},
	})
	if err != nil {
		return "", err
	}
	if dest == "" {
		return "", nil // user cancelled
	}
	// Written directly, not via writeFileAtomic: the sandbox only grants the
	// file picked in the save dialog, so a temp file beside it is refused.
	if err := os.WriteFile(dest, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

// --- Manuscript ---

func listDocs(dir string) ([]ChapterInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []ChapterInfo{}, nil
		}
		return nil, err
	}
	chapters := []ChapterInfo{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".md" && ext != ".txt" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		title, body := core.SplitDoc(string(data), core.FormatForExt(ext))
		if title == "" {
			title = strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		}
		chapters = append(chapters, ChapterInfo{
			Filename:  entry.Name(),
			Title:     title,
			WordCount: core.CountWords(body),
		})
	}
	sort.Slice(chapters, func(i, j int) bool { return chapters[i].Filename < chapters[j].Filename })
	return chapters, nil
}

func (a *App) ListChapters(projectPath string) ([]ChapterInfo, error) {
	docs, err := listDocs(filepath.Join(projectPath, manuscriptDir))
	if err != nil {
		return nil, err
	}
	sortDocsByOrder(docs, readManuscriptOrder(projectPath).Chapters)
	return docs, nil
}

// SetManuscriptOrder persists the user's drag-reordering of chapters or scenes.
func (a *App) SetManuscriptOrder(projectPath, kind string, files []string) error {
	o := readManuscriptOrder(projectPath)
	if kind == "scene" {
		o.Scenes = files
	} else {
		o.Chapters = files
	}
	return writeJSON(filepath.Join(projectPath, manuscriptDir, orderFile), o)
}

func (a *App) ListParts(projectPath string) ([]ManuscriptPart, error) {
	parts := readManuscriptOrder(projectPath).Parts
	if parts == nil {
		parts = []ManuscriptPart{}
	}
	return parts, nil
}

// SetParts persists the Part/Act dividers shown in the chapter list.
func (a *App) SetParts(projectPath string, parts []ManuscriptPart) error {
	o := readManuscriptOrder(projectPath)
	o.Parts = parts
	return writeJSON(filepath.Join(projectPath, manuscriptDir, orderFile), o)
}

func (a *App) ReadChapter(projectPath, filename string) (string, error) {
	name, err := safeName(filename)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(projectPath, manuscriptDir, name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteChapter(projectPath, filename, content string) error {
	name, err := safeName(filename)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(projectPath, manuscriptDir, name), []byte(content))
}

// --- Scenes (manuscript/scenes/) ---

func (a *App) ListScenes(projectPath string) ([]ChapterInfo, error) {
	docs, err := listDocs(filepath.Join(projectPath, manuscriptDir, scenesSubdir))
	if err != nil {
		return nil, err
	}
	sortDocsByOrder(docs, readManuscriptOrder(projectPath).Scenes)
	return docs, nil
}

func (a *App) ReadScene(projectPath, filename string) (string, error) {
	name, err := safeName(filename)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(projectPath, manuscriptDir, scenesSubdir, name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteScene(projectPath, filename, content string) error {
	name, err := safeName(filename)
	if err != nil {
		return err
	}
	dir := filepath.Join(projectPath, manuscriptDir, scenesSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, name), []byte(content))
}

// PromoteSceneToChapter moves a scene file up into the chapters folder.
// Returns the filename it ended up with (renamed only on collision).
func (a *App) PromoteSceneToChapter(projectPath, filename string) (string, error) {
	name, err := safeName(filename)
	if err != nil {
		return "", err
	}
	src := filepath.Join(projectPath, manuscriptDir, scenesSubdir, name)
	destDir := filepath.Join(projectPath, manuscriptDir)
	newName := availableName(destDir, name)
	if err := moveFile(src, filepath.Join(destDir, newName)); err != nil {
		return "", err
	}
	return newName, nil
}

// --- Outline ---

func (a *App) ReadOutline(projectPath string) (string, error) {
	data, err := os.ReadFile(filepath.Join(projectPath, outlineFile))
	if err != nil {
		if os.IsNotExist(err) {
			return defaultOutline, nil
		}
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteOutline(projectPath, content string) error {
	return writeFileAtomic(filepath.Join(projectPath, outlineFile), []byte(content))
}

// --- Note Board ---

func (a *App) ReadNoteBoard(projectPath string) (string, error) {
	data, err := os.ReadFile(filepath.Join(projectPath, noteboardFile))
	if err != nil {
		if os.IsNotExist(err) {
			return defaultNoteboard, nil
		}
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteNoteBoard(projectPath, content string) error {
	return writeFileAtomic(filepath.Join(projectPath, noteboardFile), []byte(content))
}

// --- Characters ---

func (a *App) ListCharacters(projectPath string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(projectPath, charactersDir))
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	names := []string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func (a *App) ReadCharacter(projectPath, filename string) (string, error) {
	name, err := safeName(filename)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(projectPath, charactersDir, name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteCharacter(projectPath, filename, content string) error {
	name, err := safeName(filename)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(projectPath, charactersDir, name), []byte(content))
}

// --- World building ---

func worldFile(filename string) (string, error) {
	if filename != "locations.json" && filename != "lore.json" {
		return "", fmt.Errorf("unknown worldbuilding file: %q", filename)
	}
	return filename, nil
}

func (a *App) ReadWorldFile(projectPath, filename string) (string, error) {
	name, err := worldFile(filename)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(projectPath, worldDir, name))
	if err != nil {
		if os.IsNotExist(err) {
			if name == "locations.json" {
				return defaultLocation, nil
			}
			return defaultLore, nil
		}
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteWorldFile(projectPath, filename, content string) error {
	name, err := worldFile(filename)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(projectPath, worldDir, name), []byte(content))
}

// --- Codex (world-building wiki entries) ---
//
// One JSON file per entry under worldbuilding/codex/, mirroring how characters
// are stored. The frontend owns ids/filenames; we validate and write.

func (a *App) ListCodexEntries(projectPath string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(projectPath, worldDir, codexDir))
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	names := []string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func (a *App) ReadCodexEntry(projectPath, filename string) (string, error) {
	name, err := safeName(filename)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(projectPath, worldDir, codexDir, name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteCodexEntry(projectPath, filename, content string) error {
	name, err := safeName(filename)
	if err != nil {
		return err
	}
	dir := filepath.Join(projectPath, worldDir, codexDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, name), []byte(content))
}

// --- Atlas (the world map) ---
//
// atlas.json holds the map config (which image, plus pins and territory
// regions); the image itself lives as a real file under worldbuilding/maps/.

func (a *App) ReadAtlas(projectPath string) (string, error) {
	data, err := os.ReadFile(filepath.Join(projectPath, worldDir, atlasFile))
	if err != nil {
		if os.IsNotExist(err) {
			return defaultAtlas, nil
		}
		return "", err
	}
	return string(data), nil
}

func (a *App) WriteAtlas(projectPath, content string) error {
	dir := filepath.Join(projectPath, worldDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, atlasFile), []byte(content))
}

func mapImageMime(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

// ImportMapImage opens a native file picker, copies the chosen image into
// worldbuilding/maps/, and returns the stored filename (empty if cancelled).
func (a *App) ImportMapImage(projectPath string) (string, error) {
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose a map image",
		Filters: []runtime.FileFilter{{
			DisplayName: "Images (*.png;*.jpg;*.jpeg;*.gif;*.webp;*.svg)",
			Pattern:     "*.png;*.jpg;*.jpeg;*.gif;*.webp;*.svg",
		}},
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", nil // user cancelled
	}
	data, err := os.ReadFile(selected)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(projectPath, worldDir, mapsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(selected)
	ext := filepath.Ext(base)
	stored := availableName(dir, "map-"+slugify(strings.TrimSuffix(base, ext))+strings.ToLower(ext))
	if err := writeFileAtomic(filepath.Join(dir, stored), data); err != nil {
		return "", err
	}
	return stored, nil
}

// ImportNotesText opens a native file picker for a plain-text file and returns
// its contents (empty if cancelled). The frontend splits it into one sticky
// note per line.
func (a *App) ImportNotesText() (string, error) {
	selected, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Choose a notes file",
		Filters: []runtime.FileFilter{{
			DisplayName: "Text files (*.txt;*.md;*.markdown;*.csv)",
			Pattern:     "*.txt;*.md;*.markdown;*.csv",
		}},
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", nil // user cancelled
	}
	data, err := os.ReadFile(selected)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ReadMapImage returns the stored map image as a data: URL the frontend can
// drop straight into an <img src>.
func (a *App) ReadMapImage(projectPath, filename string) (string, error) {
	name, err := safeName(filename)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(projectPath, worldDir, mapsDir, name))
	if err != nil {
		return "", err
	}
	mime := mapImageMime(filepath.Ext(name))
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}
