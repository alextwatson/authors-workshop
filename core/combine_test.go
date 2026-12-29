package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
)

// These tests play out what a writer does: one book, two copies (a Mac and a
// phone), each edited before the other's changes arrive. "GitHub" is a bare
// repository in a temp folder, so nothing touches the network.

type files map[string]string

const chapterOne = `# The Harbour

Mara counted the boats twice before she let herself believe the number.

The harbourmaster kept his ledger under the counter, wrapped in oilcloth, and he did not like to be asked about it.

By evening the fog had come in over the wall and taken the far lights one at a time.
`

// twoCopies backs up a book holding base, then clones it twice.
func twoCopies(t *testing.T, base files) (mac, phone string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // don't read the developer's own git settings
	root := t.TempDir()
	github := filepath.Join(root, "github.git")
	if _, err := git.PlainInit(github, true); err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(root, "seed")
	repo, err := git.PlainInit(seed, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{github}}); err != nil {
		t.Fatal(err)
	}
	write(t, seed, base)
	backUp(t, seed)

	mac, phone = filepath.Join(root, "mac"), filepath.Join(root, "phone")
	for _, dir := range []string{mac, phone} {
		if err := Clone(dir, github, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return mac, phone
}

func write(t *testing.T, dir string, fs files) {
	t.Helper()
	for p, content := range fs {
		if err := writeFileAtomic(filepath.Join(dir, p), []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
}

func remove(t *testing.T, dir, p string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, p)); err != nil {
		t.Fatal(err)
	}
}

// backUp saves every change as a version and pushes it.
func backUp(t *testing.T, dir string) {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CommitAll(repo, "Save", ""); err != nil {
		t.Fatal(err)
	}
	if err := Push(dir, "", ""); err != nil {
		t.Fatal(err)
	}
}

func combine(t *testing.T, dir string) CombineResult {
	t.Helper()
	res, err := Combine(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// book reads every file in a copy, leaving out .git.
func book(t *testing.T, dir string) files {
	t.Helper()
	out := files{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantBook(t *testing.T, dir string, want files) {
	t.Helper()
	got := book(t, dir)
	for p, content := range want {
		if g, ok := got[p]; !ok {
			t.Errorf("%s is missing", p)
		} else if g != content {
			t.Errorf("%s:\n got %q\nwant %q", p, g, content)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("unexpected file %s", p)
		}
	}
}

func wantResult(t *testing.T, got CombineResult, copies, kept []string) {
	t.Helper()
	if !slices.Equal(got.Copies, copies) {
		t.Errorf("Copies = %q, want %q", got.Copies, copies)
	}
	if !slices.Equal(got.Kept, kept) {
		t.Errorf("Kept = %q, want %q", got.Kept, kept)
	}
}

func TestCombine(t *testing.T) {
	const (
		ch1     = "manuscript/chapter-01.md"
		ch2     = "manuscript/chapter-02.md"
		ch3     = "manuscript/chapter-03.md"
		scene1  = "manuscript/scenes/scene-01.md"
		scene2  = "manuscript/scenes/scene-02.md"
		entry1  = "worldbuilding/codex/entry-01.json"
		entry2  = "worldbuilding/codex/entry-02.json"
		char1   = "characters/character-01.json"
		char2   = "characters/character-02.json"
		outline = "outline.json"
		mapFile = "worldbuilding/maps/map.png"
	)
	macPassage := strings.Replace(chapterOne, "counted the boats twice", "counted the boats three times", 1)
	phonePassage := strings.Replace(chapterOne, "the far lights one at a time", "the far lights all at once", 1)
	bothPassages := strings.Replace(macPassage, "the far lights one at a time", "the far lights all at once", 1)

	tests := []struct {
		name         string
		base         files
		mac, phone   files  // files written on each side
		macDeletes   string // file deleted on each side, if any
		phoneDeletes string
		want         files
		copies, kept []string
	}{
		{
			name:  "different files changed",
			base:  files{ch1: chapterOne, ch2: "# Two\n\nOld.\n"},
			mac:   files{ch1: macPassage},
			phone: files{ch2: "# Two\n\nNew.\n"},
			want:  files{ch1: macPassage, ch2: "# Two\n\nNew.\n"},
		},
		{
			name:  "different passages of one chapter",
			base:  files{ch1: chapterOne},
			mac:   files{ch1: macPassage},
			phone: files{ch1: phonePassage},
			want:  files{ch1: bothPassages},
		},
		{
			name:  "same edit made on both",
			base:  files{ch1: chapterOne, ch2: "# Two\n"},
			mac:   files{ch1: macPassage, ch2: "# Two, revised\n"},
			phone: files{ch1: macPassage},
			want:  files{ch1: macPassage, ch2: "# Two, revised\n"},
		},
		{
			name:   "same passage rewritten becomes a loose scene",
			base:   files{ch1: "# One\n\nThe old opening line.\n", scene1: "# Loose\n\nKept.\n"},
			mac:    files{ch1: "# One\n\nZebras galloped past Kowloon, humming.\n"},
			phone:  files{ch1: "# One\n\nI drank my quiet tea at dawn; nobody came.\n"},
			copies: []string{scene2},
			want: files{
				ch1:    "# One\n\nZebras galloped past Kowloon, humming.\n",
				scene1: "# Loose\n\nKept.\n",
				scene2: SerializeDoc("One (other copy)", "I drank my quiet tea at dawn; nobody came.\n", "md"),
			},
		},
		{
			name:   "both added the same chapter number",
			base:   files{ch1: chapterOne},
			mac:    files{ch2: "# Mac chapter\n\nFrom the desk.\n"},
			phone:  files{ch2: "# Phone chapter\n\nFrom the train.\n"},
			copies: []string{ch3},
			want: files{
				ch1: chapterOne,
				ch2: "# Mac chapter\n\nFrom the desk.\n",
				ch3: "# Phone chapter\n\nFrom the train.\n",
			},
		},
		{
			name:   "codex entry rewritten on both becomes a second entry",
			base:   files{entry1: `{"body":"old"}`},
			mac:    files{entry1: `{"body":"Zebras galloped past Kowloon, humming."}`},
			phone:  files{entry1: `{"body":"I drank my quiet tea at dawn; nobody came."}`},
			copies: []string{entry2},
			want: files{
				entry1: `{"body":"Zebras galloped past Kowloon, humming."}`,
				entry2: `{"body":"I drank my quiet tea at dawn; nobody came."}`,
			},
		},
		{
			name:   "character rewritten on both becomes a second character",
			base:   files{char1: `{"name":"old"}`},
			mac:    files{char1: `{"name":"Zebras galloped past Kowloon, humming."}`},
			phone:  files{char1: `{"name":"I drank my quiet tea at dawn; nobody came."}`},
			copies: []string{char2},
			want: files{
				char1: `{"name":"Zebras galloped past Kowloon, humming."}`,
				char2: `{"name":"I drank my quiet tea at dawn; nobody came."}`,
			},
		},
		{
			name:  "outline and map changed on both keep this copy's",
			base:  files{outline: `{"a":"old"}`, mapFile: "\x00base"},
			mac:   files{outline: `{"a":"Zebras galloped past Kowloon, humming."}`, mapFile: "\x00mac"},
			phone: files{outline: `{"a":"I drank my quiet tea at dawn; nobody came."}`, mapFile: "\x00phone"},
			kept:  []string{outline, mapFile},
			want:  files{outline: `{"a":"Zebras galloped past Kowloon, humming."}`, mapFile: "\x00mac"},
		},
		{
			name:         "deleted on GitHub, untouched here",
			base:         files{ch1: chapterOne, ch2: "# Two\n"},
			mac:          files{ch1: macPassage},
			phoneDeletes: ch2,
			want:         files{ch1: macPassage},
		},
		{
			name:         "deleted on GitHub, edited here keeps the edits",
			base:         files{ch1: chapterOne, ch2: "# Two\n"},
			mac:          files{ch2: "# Two\n\nMore.\n"},
			phoneDeletes: ch2,
			want:         files{ch1: chapterOne, ch2: "# Two\n\nMore.\n"},
		},
		{
			name:       "deleted here, edited on GitHub keeps the edits",
			base:       files{ch1: chapterOne, ch2: "# Two\n"},
			macDeletes: ch2,
			phone:      files{ch2: "# Two\n\nMore.\n"},
			want:       files{ch1: chapterOne, ch2: "# Two\n\nMore.\n"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mac, phone := twoCopies(t, tt.base)
			write(t, phone, tt.phone)
			if tt.phoneDeletes != "" {
				remove(t, phone, tt.phoneDeletes)
			}
			backUp(t, phone)
			write(t, mac, tt.mac)
			if tt.macDeletes != "" {
				remove(t, mac, tt.macDeletes)
			}

			res := combine(t, mac)
			wantResult(t, res, tt.copies, tt.kept)
			wantBook(t, mac, tt.want)

			// The combined book was backed up, so the phone can simply get it.
			if err := Pull(phone, "", ""); err != nil {
				t.Fatalf("phone couldn't get the combined book: %v", err)
			}
			wantBook(t, phone, tt.want)
		})
	}
}

// A split book can't be pushed or pulled until Combine joins both histories.
func TestCombineFixesDivergedBook(t *testing.T) {
	mac, phone := twoCopies(t, files{"manuscript/chapter-01.md": chapterOne})
	write(t, phone, files{"manuscript/chapter-02.md": "# Phone\n"})
	backUp(t, phone)
	write(t, mac, files{"manuscript/chapter-03.md": "# Mac\n"})
	repo, err := git.PlainOpen(mac)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CommitAll(repo, "Save", ""); err != nil {
		t.Fatal(err)
	}

	if err := Push(mac, "", ""); !errors.Is(err, ErrDiverged) {
		t.Errorf("Push = %v, want ErrDiverged", err)
	}
	if err := Pull(mac, "", ""); !errors.Is(err, ErrDiverged) {
		t.Errorf("Pull = %v, want ErrDiverged", err)
	}
	if !Diverged(mac) {
		t.Error("Diverged = false before combining")
	}

	combine(t, mac)
	if Diverged(mac) {
		t.Error("Diverged = true after combining")
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	c, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	if c.NumParents() != 2 {
		t.Errorf("combined version has %d parents, want 2", c.NumParents())
	}
}

// When only one side changed there is nothing to merge: Combine just gets the
// latest or backs up.
func TestCombineOneSided(t *testing.T) {
	const ch2 = "manuscript/chapter-02.md"
	base := files{"manuscript/chapter-01.md": chapterOne}
	want := files{"manuscript/chapter-01.md": chapterOne, ch2: "# New\n"}

	t.Run("only GitHub changed", func(t *testing.T) {
		mac, phone := twoCopies(t, base)
		write(t, phone, files{ch2: "# New\n"})
		backUp(t, phone)
		wantResult(t, combine(t, mac), nil, nil)
		wantBook(t, mac, want)
	})
	t.Run("only this copy changed", func(t *testing.T) {
		mac, phone := twoCopies(t, base)
		write(t, mac, files{ch2: "# New\n"})
		wantResult(t, combine(t, mac), nil, nil)
		if err := Pull(phone, "", ""); err != nil {
			t.Fatal(err)
		}
		wantBook(t, phone, want)
	})
}

// A new number counts both manuscript formats and skips gaps, so it can't land
// on a name something else in the book uses.
func TestNextFree(t *testing.T) {
	taken := map[string]bool{
		"manuscript/chapter-01.md":      true,
		"manuscript/chapter-07.txt":     true,
		"manuscript/scenes/scene-12.md": true,
	}
	for _, tt := range []struct{ dir, kind, want string }{
		{"manuscript/", "chapter", "manuscript/chapter-08.md"},
		{"manuscript/scenes/", "scene", "manuscript/scenes/scene-13.md"},
		{"characters/", "character", "characters/character-01.md"},
	} {
		if got := nextFree(tt.dir, tt.kind, "md", taken); got != tt.want {
			t.Errorf("nextFree(%s%s) = %s, want %s", tt.dir, tt.kind, got, tt.want)
		}
	}
}
