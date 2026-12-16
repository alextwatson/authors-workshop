// Package mobile is the iPhone app's door into package core, bound to Swift by
// gomobile (ios/build-core.sh). gomobile only passes strings, numbers, bools,
// errors and pointers to simple structs, so lists cross as JSON strings. File
// reading and writing stay in Swift, which handles iCloud and sandbox access;
// this package only parses what Swift hands it, plus git and GitHub.
package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"authors-workshop/core"
	"github.com/go-git/go-git/v5"
)

// Doc is a chapter file split into its title and prose.
type Doc struct {
	Title string
	Body  string
}

// SplitDoc separates a chapter file's title from its body (format "md" or "txt").
func SplitDoc(content, format string) *Doc {
	title, body := core.SplitDoc(content, format)
	return &Doc{Title: title, Body: body}
}

// SerializeDoc joins a title and body back into one chapter file.
func SerializeDoc(title, body, format string) string {
	return core.SerializeDoc(title, body, format)
}

func CountWords(content string) int {
	return core.CountWords(content)
}

// FormatForExt maps a file extension (".md", ".txt") to its manuscript format.
func FormatForExt(ext string) string {
	return core.FormatForExt(ext)
}

// OrderChapters sorts chapter filenames (a JSON array) into the order saved in
// manuscript/order.json (its raw content, or "" if there is none), and returns
// {"chapters": [...], "parts": [{"label": ..., "before": ...}]}.
func OrderChapters(filenamesJSON, orderJSON string) (string, error) {
	var names []string
	if err := json.Unmarshal([]byte(filenamesJSON), &names); err != nil {
		return "", err
	}
	var order struct {
		Chapters []string `json:"chapters"`
		Parts    []struct {
			Label  string `json:"label"`
			Before string `json:"before"`
		} `json:"parts"`
	}
	json.Unmarshal([]byte(orderJSON), &order) // a missing or broken order.json just means no order
	core.SortByOrder(names, func(n string) string { return n }, order.Chapters)
	type part struct {
		Label  string `json:"label"`
		Before string `json:"before"`
	}
	out := struct {
		Chapters []string `json:"chapters"`
		Parts    []part   `json:"parts"`
	}{Chapters: names, Parts: []part{}}
	for _, p := range order.Parts {
		out.Parts = append(out.Parts, part(p))
	}
	data, err := json.Marshal(out)
	return string(data), err
}

// Login is the device-flow prompt: show UserCode, send the writer to
// VerificationURI, then call FinishLogin with DeviceCode and Interval.
type Login struct {
	UserCode        string
	VerificationURI string
	DeviceCode      string
	Interval        int
}

func StartLogin() (*Login, error) {
	lg, err := core.StartLogin()
	if err != nil {
		return nil, err
	}
	return &Login{lg.UserCode, lg.VerificationURI, lg.DeviceCode, lg.Interval}, nil
}

// Account is a finished sign-in, for Swift to keep in the keychain. Login may
// be empty if GitHub didn't say who the token belongs to.
type Account struct {
	Login string
	Token string
}

// FinishLogin blocks until the writer confirms the code on github.com (up to
// ~15 minutes), so call it off the main thread.
func FinishLogin(deviceCode string, interval int) (*Account, error) {
	login, token, err := core.FinishLogin(deviceCode, interval)
	if err != nil {
		return nil, err
	}
	return &Account{Login: login, Token: token}, nil
}

// RepoList is the account's repositories as a JSON array of
// {name, fullName, private, cloneUrl, updatedAt}. Expired means GitHub rejected
// the token, so Swift should forget it and offer a fresh sign-in.
type RepoList struct {
	JSON    string
	Expired bool
}

func ListRepos(token string) (*RepoList, error) {
	repos, err := core.ListRepos(token)
	if errors.Is(err, core.ErrSignInExpired) {
		return &RepoList{JSON: "[]", Expired: true}, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(repos)
	if err != nil {
		return nil, err
	}
	return &RepoList{JSON: string(data)}, nil
}

// Clone fetches remoteURL into a new folder inside parentDir and returns its
// path. If that folder is already one of our projects it's simply returned, so
// picking the same book twice just opens it.
func Clone(parentDir, remoteURL, login, token string) (string, error) {
	name := core.RepoFolderName(remoteURL)
	dest := filepath.Join(parentDir, name)
	if _, err := os.Stat(dest); err == nil {
		if isProject(dest) {
			return dest, nil
		}
		return "", fmt.Errorf("a folder named %q already exists", name)
	}
	if err := core.Clone(dest, remoteURL, login, token); err != nil {
		return "", err
	}
	if !isProject(dest) {
		os.RemoveAll(dest) // not one of our projects — don't leave a stray clone behind
		return "", fmt.Errorf("that repository isn’t an Author's Workshop project, so the downloaded copy was removed")
	}
	return dest, nil
}

// Pull fast-forwards a writer's book to the latest version on GitHub. Edits
// made on the phone that GitHub doesn't have are refused, since the phone
// can't back them up yet. Blocks, so call it off the main thread.
func Pull(dir, login, token string) error {
	err := core.Pull(dir, login, token)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, core.ErrLocalChanges):
		return fmt.Errorf("this book has changes made on this iPhone that aren’t on GitHub yet, so getting the latest would overwrite them. Back up first, then get the latest")
	}
	return friendlyGitHubError(err)
}

// Combine joins the phone's versions and GitHub's into one history and backs
// it up, for a book edited in two places since it last synced (see
// core.Combine). It returns a sentence for the writer about anything it had to
// set aside, or "" if everything combined cleanly. Blocks, so call it off the
// main thread.
func Combine(dir, login, token string) (string, error) {
	res, err := core.Combine(dir, login, token)
	if err != nil {
		return "", friendlyGitHubError(err)
	}
	var notes []string
	if n := len(res.Copies); n > 0 {
		notes = append(notes, fmt.Sprintf("Where both places changed the same passage, GitHub’s version was added alongside as %s to compare.", plural(n, "a separate copy", fmt.Sprintf("%d separate copies", n))))
	}
	if n := len(res.Kept); n > 0 {
		notes = append(notes, fmt.Sprintf("%d %s (like the outline or settings) kept this iPhone’s version; GitHub’s is still in the version history.", n, plural(n, "file", "files")))
	}
	return strings.Join(notes, " "), nil
}

// NeedsCombine reports, without going online, whether the phone and GitHub
// were last seen each holding versions the other doesn't.
func NeedsCombine(dir string) bool {
	return core.Diverged(dir)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func friendlyGitHubError(err error) error {
	switch {
	case errors.Is(err, core.ErrDiverged):
		return fmt.Errorf("this book changed both on this iPhone and on GitHub since it was last synced. Use Combine both to bring the two together")
	case core.IsAuthError(err):
		return fmt.Errorf("couldn’t sign in to GitHub. Sign in again and try once more")
	case core.IsNetworkError(err):
		return fmt.Errorf("couldn’t reach GitHub. Check your internet connection and try again")
	}
	return err
}

// BackUp saves every edit made on the phone as a version and sends it to
// GitHub. If GitHub has changes the phone doesn't, the edits are still saved
// as a version here, but can't be sent until the book is in step again.
// Blocks, so call it off the main thread.
func BackUp(dir, login, token string) error {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	if _, err := core.CommitAll(repo, "Edited on iPhone "+time.Now().Format("2006-01-02 15:04"), login); err != nil {
		return err
	}
	err = core.Push(dir, login, token)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, core.ErrBehind):
		return fmt.Errorf("GitHub has newer changes than this iPhone. Your edits are saved here as a version; use Combine both to bring the two together")
	}
	return friendlyGitHubError(err)
}

// LocalChanges counts the files edited on the phone since the last version.
func LocalChanges(dir string) int {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return 0
	}
	n, _ := core.ChangeCount(repo)
	return n
}

// GitHubRepo is the "owner/name" of the GitHub repository the book is backed
// up to, or "" if it isn't a repository with a GitHub remote.
func GitHubRepo(dir string) string {
	return core.RepoFromRemote(core.Remote(dir))
}

// ReaderClone downloads the book a beta reader link points to into a new
// folder inside parentDir and returns its path. If that book is already there
// it's brought up to date and returned instead.
func ReaderClone(parentDir, link string) (string, error) {
	b, err := core.ParseShareLink(link)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(parentDir, core.RepoFolderName(b.Repo))
	if _, err := os.Stat(dest); err == nil {
		if core.IsReaderCopy(dest) && isProject(dest) {
			core.ReaderUpdate(dest) // offline is fine: open what's there
			return dest, nil
		}
		return "", fmt.Errorf("a folder named %q already exists", filepath.Base(dest))
	}
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return "", err
	}
	if err := core.ReaderClone(dest, b); err != nil {
		return "", err
	}
	if !isProject(dest) {
		os.RemoveAll(dest)
		return "", fmt.Errorf("that shared repository isn’t an Author's Workshop book")
	}
	return dest, nil
}

// ReaderUpdate fetches the author's latest backup into a reader copy and
// reports whether anything changed. Blocks, so call it off the main thread.
func ReaderUpdate(dir string) (bool, error) {
	return core.ReaderUpdate(dir)
}

func IsReaderCopy(dir string) bool {
	return core.IsReaderCopy(dir)
}

func isProject(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "project.json"))
	return err == nil
}
