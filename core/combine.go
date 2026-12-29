package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// Combining two copies of a book that were both edited since they last synced
// (say, writing on the Mac, jotting notes on the phone, then writing on at the
// Mac without getting the notes first). go-git can't merge, but a book is a
// folder of small, mostly-prose files, so the merge is done here, file by file,
// against the last version both copies shared:
//
//   - a file changed on only one side takes that side's version;
//   - a file changed on both sides has GitHub's edits patched into this copy's
//     text, which works whenever the two edited different passages;
//   - where both edited the same passage, nothing is thrown away: this copy's
//     version stays, and a chapter or scene from GitHub is added as a loose
//     scene marked "(other copy)" for the writer to compare;
//   - two new files that happen to share a number (both devices added
//     "chapter-05") both survive, GitHub's under the next free number.
//
// The result is saved as a version with both histories as parents, so either
// side's text is also always in the version history, then backed up.

// ErrDiverged means this copy and GitHub each have versions the other doesn't,
// so neither getting the latest nor backing up can go ahead on its own. Combine
// fixes it.
var ErrDiverged = errors.New("this book has changed both here and on GitHub since it was last synced")

// CombineResult says what Combine had to do by hand: Copies are the files
// added to hold GitHub's version where both copies changed the same passage
// (or both added a file under the same name). Kept are files changed on both
// sides that couldn't be combined or copied (settings, the outline, map
// images): this copy's version was kept, and GitHub's is in the version history.
type CombineResult struct {
	Copies []string `json:"copies"`
	Kept   []string `json:"kept"`
}

// Combine brings this copy and GitHub back into one history: edits not yet
// saved as a version are saved first, then GitHub's versions are fetched and
// combined with this copy's (see above), and the result is backed up. When the
// two haven't actually split, it simply gets the latest or backs up.
func Combine(dir, login, token string) (CombineResult, error) {
	var res CombineResult
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return res, err
	}
	remoteURL := OriginURL(repo)
	if remoteURL == "" {
		return res, fmt.Errorf("this book isn’t connected to GitHub yet")
	}
	branch := CurrentBranch(repo)
	if branch == "" || branch == "HEAD" {
		return res, fmt.Errorf("this book isn’t on a branch, so it can’t be combined")
	}
	if _, err := CommitAll(repo, "Saved before combining with GitHub", login); err != nil {
		return res, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), NetworkTimeout)
	defer cancel()
	if err := fetch(ctx, repo, remoteURL, branch, login, token); err != nil {
		return res, err
	}

	head, err := repo.Reference(plumbing.HEAD, true)
	if err != nil {
		return res, err
	}
	ours, err := repo.CommitObject(head.Hash())
	if err != nil {
		return res, err
	}
	remoteRef, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", branch), true)
	if err != nil {
		return res, Push(dir, login, token) // nothing on GitHub yet: just back up
	}
	theirs, err := repo.CommitObject(remoteRef.Hash())
	if err != nil {
		return res, err
	}
	if behind, _ := ours.IsAncestor(theirs); behind {
		return res, Pull(dir, login, token)
	}
	if ahead, _ := theirs.IsAncestor(ours); ahead || ours.Hash == theirs.Hash {
		return res, Push(dir, login, token)
	}

	var baseTree *object.Tree
	if bases, err := ours.MergeBase(theirs); err == nil && len(bases) > 0 {
		if baseTree, err = bases[0].Tree(); err != nil {
			return res, err
		}
	}
	ourTree, err := ours.Tree()
	if err != nil {
		return res, err
	}
	theirTree, err := theirs.Tree()
	if err != nil {
		return res, err
	}
	writes, deletes, res, err := combineTrees(baseTree, ourTree, theirTree)
	if err != nil {
		return res, err
	}

	for p, content := range writes {
		if err := writeFileAtomic(filepath.Join(dir, filepath.FromSlash(p)), content); err != nil {
			return res, err
		}
	}
	for _, p := range deletes {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil && !os.IsNotExist(err) {
			return res, err
		}
	}
	wt, err := repo.Worktree()
	if err != nil {
		return res, err
	}
	if _, err := stageAll(wt); err != nil {
		return res, err
	}
	if _, err := wt.Commit("Combined with the version on GitHub", &git.CommitOptions{
		Author:            commitAuthor(repo, login),
		Parents:           []plumbing.Hash{ours.Hash, theirs.Hash},
		AllowEmptyCommits: true, // the merge itself must be recorded even if no file changed
	}); err != nil {
		return res, err
	}
	return res, Push(dir, login, token)
}

// Diverged reports, from what was last fetched (no network), whether this copy
// and GitHub each have versions the other doesn't.
func Diverged(dir string) bool {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return false
	}
	ahead, behind := AheadBehind(repo, CurrentBranch(repo))
	return ahead > 0 && behind > 0
}

// AheadBehind counts commits on the branch and not on GitHub's copy of it as
// last fetched (ahead), and the reverse (behind). With nothing fetched yet both
// are zero. A book's history is small enough to walk both ancestries outright.
func AheadBehind(repo *git.Repository, branch string) (ahead, behind int) {
	local, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return 0, 0
	}
	upstream, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", branch), true)
	if err != nil {
		return 0, 0
	}
	mine, theirs := ancestors(repo, local.Hash()), ancestors(repo, upstream.Hash())
	for h := range mine {
		if !theirs[h] {
			ahead++
		}
	}
	for h := range theirs {
		if !mine[h] {
			behind++
		}
	}
	return ahead, behind
}

// ancestors is the set of commits reachable from h, h included.
func ancestors(repo *git.Repository, h plumbing.Hash) map[plumbing.Hash]bool {
	seen := map[plumbing.Hash]bool{}
	c, err := repo.CommitObject(h)
	if err != nil {
		return seen
	}
	object.NewCommitPreorderIter(c, nil, nil).ForEach(func(c *object.Commit) error {
		seen[c.Hash] = true
		return nil
	})
	return seen
}

// fetch updates this copy's record of GitHub's branch (origin/<branch>)
// without touching the writer's files. Already up to date is not an error.
func fetch(ctx context.Context, repo *git.Repository, remoteURL, branch, login, token string) error {
	ref := plumbing.NewBranchReferenceName(branch)
	err := repo.FetchContext(ctx, &git.FetchOptions{
		RemoteName: "origin",
		RemoteURL:  FetchURL(remoteURL),
		RefSpecs:   []config.RefSpec{config.RefSpec("+" + ref + ":" + plumbing.NewRemoteReferenceName("origin", branch))},
		Auth:       Auth(FetchURL(remoteURL), login, token),
	})
	if err == nil || errors.Is(err, git.NoErrAlreadyUpToDate) {
		return nil
	}
	return err
}

// combineTrees works out the combined book from the shared version (base, nil
// if the two have no history in common), this copy (ours) and GitHub's
// (theirs): the files to write and to delete in this copy's folder.
func combineTrees(base, ours, theirs *object.Tree) (writes map[string][]byte, deletes []string, res CombineResult, err error) {
	b, err := treeFiles(base)
	if err != nil {
		return
	}
	o, err := treeFiles(ours)
	if err != nil {
		return
	}
	t, err := treeFiles(theirs)
	if err != nil {
		return
	}
	writes = map[string][]byte{}
	// Every path the combined book will hold, so a copy's new name is free.
	taken := map[string]bool{}
	for p := range o {
		taken[p] = true
	}
	for p := range t {
		taken[p] = true
	}

	paths := make([]string, 0, len(taken))
	for p := range taken {
		paths = append(paths, p)
	}
	slices.Sort(paths)

	for _, p := range paths {
		bf, of, tf := b[p], o[p], t[p]
		switch {
		case same(of, tf), same(bf, tf):
			continue // GitHub has nothing new here
		case same(bf, of):
			if tf == nil {
				deletes = append(deletes, p) // deleted on GitHub only
				delete(taken, p)
				continue
			}
			data, e := blobBytes(tf)
			if e != nil {
				return nil, nil, res, e
			}
			writes[p] = data // changed on GitHub only
			continue
		case tf == nil:
			continue // edited here, deleted on GitHub: keep the edits
		case of == nil:
			data, e := blobBytes(tf) // deleted here, edited on GitHub: keep the edits
			if e != nil {
				return nil, nil, res, e
			}
			writes[p] = data
			continue
		}

		// Changed on both sides.
		ourData, e := blobBytes(of)
		if e != nil {
			return nil, nil, res, e
		}
		theirData, e := blobBytes(tf)
		if e != nil {
			return nil, nil, res, e
		}
		if bf != nil && isText(p) {
			baseData, e := blobBytes(bf)
			if e != nil {
				return nil, nil, res, e
			}
			if merged, ok := mergeText(string(baseData), string(ourData), string(theirData)); ok &&
				(path.Ext(p) != ".json" || json.Valid([]byte(merged))) {
				writes[p] = []byte(merged)
				continue
			}
		}
		if copyPath, content, ok := conflictCopy(p, theirData, bf == nil, taken); ok {
			writes[copyPath] = content
			taken[copyPath] = true
			res.Copies = append(res.Copies, copyPath)
			continue
		}
		res.Kept = append(res.Kept, p)
	}
	return writes, deletes, res, nil
}

// mergeText patches the changes GitHub made to base into ours. It fails if any
// change can't be placed, i.e. both copies rewrote the same passage.
func mergeText(base, ours, theirs string) (string, bool) {
	dmp := diffmatchpatch.New()
	dmp.MatchThreshold = 0.3 // prose repeats itself; don't place an edit loosely
	dmp.PatchDeleteThreshold = 0.3
	merged, applied := dmp.PatchApply(dmp.PatchMake(base, theirs), ours)
	for _, ok := range applied {
		if !ok {
			return "", false
		}
	}
	return merged, true
}

// numbered matches the app's numbered files: chapters, scenes, characters and
// codex entries.
var numbered = regexp.MustCompile(`^(manuscript/|manuscript/scenes/|characters/|worldbuilding/codex/)(chapter|scene|character|entry)-(\d+)\.(md|txt|json)$`)

// conflictCopy finds a home for GitHub's version of a file both copies changed.
// A chapter or scene edited on both sides becomes a loose scene titled
// "… (other copy)", where the writer can compare it without it landing in the
// manuscript. A file both sides added under the same name (both devices made a
// "chapter-05") keeps its kind, under the next free number. Other files — the
// outline, settings, maps — have no sensible second copy; ok is false.
func conflictCopy(p string, theirs []byte, addedOnBoth bool, taken map[string]bool) (copyPath string, content []byte, ok bool) {
	m := numbered.FindStringSubmatch(p)
	if m == nil {
		return "", nil, false
	}
	dir, kind, ext := m[1], m[2], m[4]
	content = theirs
	// A character or codex entry edited on both sides simply becomes a second
	// entry under a new number, which keeps GitHub's version visible in the app.
	if !addedOnBoth && (kind == "chapter" || kind == "scene") {
		format := FormatForExt("." + ext)
		title, body := SplitDoc(string(theirs), format)
		if title == "" {
			title = strings.ToUpper(kind[:1]) + kind[1:] + " " + strings.TrimLeft(m[3], "0")
		}
		content = []byte(SerializeDoc(title+" (other copy)", body, format))
		dir, kind = "manuscript/scenes/", "scene"
	}
	return nextFree(dir, kind, ext, taken), content, true
}

// nextFree is the next "<kind>-NN.<ext>" in dir that no file of the combined
// book uses, counting both manuscript extensions like the app does.
func nextFree(dir, kind, ext string, taken map[string]bool) string {
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(dir+kind) + `-(\d+)\.(md|txt|json)$`)
	max := 0
	for p := range taken {
		if m := re.FindStringSubmatch(p); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > max {
				max = n
			}
		}
	}
	return fmt.Sprintf("%s%s-%02d.%s", dir, kind, max+1, ext)
}

func isText(p string) bool {
	switch path.Ext(p) {
	case ".md", ".txt", ".json":
		return true
	}
	return path.Base(p) == ".gitignore"
}

func same(a, b *object.File) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Hash == b.Hash
}

func treeFiles(t *object.Tree) (map[string]*object.File, error) {
	files := map[string]*object.File{}
	if t == nil {
		return files, nil
	}
	err := t.Files().ForEach(func(f *object.File) error {
		files[f.Name] = f
		return nil
	})
	return files, err
}

func blobBytes(f *object.File) ([]byte, error) {
	s, err := f.Contents()
	return []byte(s), err
}

// writeFileAtomic writes via a temp file and rename, so an interrupted combine
// never leaves a half-written chapter.
func writeFileAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
