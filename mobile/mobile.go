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

	"authors-workshop/core"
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
