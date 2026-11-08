package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"authors-workshop/core"
	"github.com/go-git/go-git/v5"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Beta readers (core/reader.go). An author gives each reader their own
// read-only key to the book's GitHub repository, sent as a link; a reader opens
// that link to get a read-only copy that updates from the author's backups.

// BetaReader is one reader of the open book. Link is only set right after the
// reader is added, the one time it can be shown.
type BetaReader struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Added string `json:"added"`
	Link  string `json:"link"`
}

// BetaReaders lists who the book is shared with.
func (a *App) BetaReaders(projectPath string) ([]BetaReader, error) {
	repo, token, err := shareTarget(projectPath)
	if err != nil {
		return nil, err
	}
	list, err := core.ListReaders(token, repo)
	if err != nil {
		return nil, signInError(err)
	}
	readers := make([]BetaReader, 0, len(list))
	for _, r := range list {
		readers = append(readers, BetaReader(r))
	}
	return readers, nil
}

// AddBetaReader shares the book with a new reader and returns them with the
// link to send.
func (a *App) AddBetaReader(projectPath, name string) (BetaReader, error) {
	repo, token, err := shareTarget(projectPath)
	if err != nil {
		return BetaReader{}, err
	}
	title := filepath.Base(projectPath)
	if meta, err := readProjectMeta(projectPath); err == nil && meta.Name != "" {
		title = meta.Name
	}
	r, err := core.AddReader(token, repo, title, name)
	if err != nil {
		return BetaReader{}, signInError(err)
	}
	return BetaReader(r), nil
}

// RemoveBetaReader stops sharing the book with one reader.
func (a *App) RemoveBetaReader(projectPath string, id int64) error {
	repo, token, err := shareTarget(projectPath)
	if err != nil {
		return err
	}
	return signInError(core.RemoveReader(token, repo, id))
}

// OpenSharedBook downloads the book a beta reader link points to into a folder
// the reader picks, or opens it if it's already there. Returns nil (no error)
// if the folder picker is cancelled.
func (a *App) OpenSharedBook(link string) (*Project, error) {
	book, err := core.ParseShareLink(link)
	if err != nil {
		return nil, err
	}
	parent, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose where to keep the shared book",
		DefaultDirectory:     booksFolder(),
		CanCreateDirectories: true,
	})
	if err != nil {
		return nil, err
	}
	if parent == "" {
		return nil, nil // cancelled
	}
	if err := checkNotInsideBook(parent); err != nil {
		return nil, err
	}
	dest := filepath.Join(parent, core.RepoFolderName(book.Repo))
	if _, err := os.Stat(dest); err == nil {
		if !core.IsReaderCopy(dest) {
			return nil, fmt.Errorf("a folder named %q already exists there", filepath.Base(dest))
		}
		core.ReaderUpdate(dest) // offline is fine: open what's there
	} else if err := core.ReaderClone(dest, book); err != nil {
		return nil, err
	}
	p, err := a.LoadProject(dest)
	if err != nil {
		os.RemoveAll(dest) // not one of our books — don't leave a stray copy behind
		return nil, fmt.Errorf("that shared repository isn’t an Author's Workshop book")
	}
	rememberFolder(dest)
	return p, nil
}

// UpdateSharedBook fetches the author's latest backup into a reader copy and
// reports whether anything changed.
func (a *App) UpdateSharedBook(projectPath string) (bool, error) {
	return core.ReaderUpdate(projectPath)
}

// shareTarget finds the GitHub repository a book backs up to and the token to
// manage it with.
func shareTarget(projectPath string) (repo, token string, err error) {
	r, err := git.PlainOpen(projectPath)
	if err != nil {
		return "", "", fmt.Errorf("back up this book to GitHub before sharing it")
	}
	repo = core.RepoFromRemote(core.OriginURL(r))
	if repo == "" {
		return "", "", fmt.Errorf("back up this book to GitHub before sharing it")
	}
	if _, token = githubCredentials(); token == "" {
		return "", "", fmt.Errorf("sign in to GitHub to share this book")
	}
	return repo, token, nil
}

// signInError forgets a token GitHub has stopped accepting, as
// GitHubListRepos does, so the next screen offers a fresh sign-in.
func signInError(err error) error {
	if errors.Is(err, core.ErrSignInExpired) {
		eraseCredentials()
	}
	return err
}
