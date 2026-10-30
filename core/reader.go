package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
)

// Beta readers. An author shares a book that's backed up to GitHub by giving
// each reader their own read-only deploy key on its repository. The private half
// travels inside a share link, so the reader needs no GitHub account, and
// removing one reader's key cuts off only them. Nothing is stored on any server
// of ours, and the Mac keeps no copy of the key: a lost link is replaced by
// removing the reader and adding them again.
//
// A reader's copy is an ordinary clone with the key saved inside .git (never
// part of the book), which is also what marks the folder as a reader copy.

// ShareLinkBase is where share links point. The website page there explains how
// to open one; the repo and key ride in the #fragment, which browsers never send
// to the server.
const ShareLinkBase = "https://authorsworkshop.app/read"

// readerTitlePrefix marks the deploy keys this app made, so the reader list
// leaves the author's other deploy keys alone.
const readerTitlePrefix = "Beta reader: "

// readerFile holds a reader copy's repo and key, inside .git.
const readerFile = "authors-workshop-reader.json"

// githubHostKeys are GitHub's published SSH host keys (api.github.com/meta).
// Pinning them means a reader's phone never needs a known_hosts file.
var githubHostKeys = []string{
	"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl",
	"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBEmKSENjQEezOmxkZMy7opKgwFB9nkt5YRrYMjNuG5N87uRgg6CLrbo5wAdT/y6v0mKV0U2w0WZ2YB/++Tpockg=",
	"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQCj7ndNxQowgcQnjshcLrqPEiiphnt+VTTvDP6mHBL9j1aNUkY4Ue1gvwnGLVlOhGeYrnZaMgRK6+PKCUXaDbC7qtbW8gIkhL7aGCsOr/C56SJMy/BCZfxd1nWzAOxSDPgVsmerOBYfNqltV9/hWCqBywINIR+5dIg6JTJ72pcEpEjcYgXkE2YEFXV1JHnsKgbLWNlhScqb2UmyRkQyytRLtL+38TGxkxCflmO+5Z8CSSNY7GidjMIZ7Q4zMjA2n1nGrlTDkzwDCsw+wqFPGQA179cnfGWOWRVruj16z6XyvxvjJwbz0wQZ75XK5tKSb7FNyeIEs4TT4jk+S4dhPeAUC5y+bDYirYgM4GC7uEnztnZyaVWQ7B381AK4Qdrwt51ZqExKbQpTUNn+EjqoTwvqNj4kqx5QUCI0ThS/YkOxJCXmPUWZbhjpCg56i+2aB6CmK2JGhn57K5mj0MNdBXA4/WnwH6XoPWJzK5Nyu2zB3nAZp+S5hpQs+p1vN1/wsjk=",
}

func init() {
	// Never let a ~/.ssh/config redirect where a reader copy connects.
	gitssh.DefaultSSHConfig = nil
}

// Reader is one beta reader of a book. Link is only filled in when the reader
// is first added; it can't be shown again.
type Reader struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Added string `json:"added"`
	Link  string `json:"link,omitempty"`
}

// SharedBook is what a share link carries.
type SharedBook struct {
	Repo  string // owner/name on GitHub
	Title string
	Key   string // ed25519 seed, base64url
}

// RepoFromRemote returns "owner/name" for a GitHub remote in any of its forms,
// or "" for anything that isn't on github.com.
func RepoFromRemote(remoteURL string) string {
	u, err := url.Parse(FetchURL(strings.TrimSpace(remoteURL)))
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	repo := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if strings.Count(repo, "/") != 1 {
		return ""
	}
	return repo
}

// ListReaders returns the beta readers of repo, oldest first.
func ListReaders(token, repo string) ([]Reader, error) {
	if token == "" {
		return nil, fmt.Errorf("sign in to GitHub first")
	}
	data, status, err := api("GET", "https://api.github.com/repos/"+repo+"/keys?per_page=100", token, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, deployKeyError(data, status, "listing beta readers")
	}
	var keys []struct {
		ID        int64  `json:"id"`
		Title     string `json:"title"`
		ReadOnly  bool   `json:"read_only"`
		CreatedAt string `json:"created_at"`
	}
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("unexpected response from GitHub")
	}
	readers := []Reader{}
	for _, k := range keys {
		if name, ok := strings.CutPrefix(k.Title, readerTitlePrefix); ok && k.ReadOnly {
			readers = append(readers, Reader{ID: k.ID, Name: name, Added: k.CreatedAt})
		}
	}
	return readers, nil
}

// AddReader makes a new key for a reader called name, registers it on repo as
// read-only, and returns the reader with the link to send them.
func AddReader(token, repo, bookTitle, name string) (Reader, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Reader{}, fmt.Errorf("enter the reader’s name")
	}
	if token == "" {
		return Reader{}, fmt.Errorf("sign in to GitHub first")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Reader{}, err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return Reader{}, err
	}
	body, _ := json.Marshal(map[string]any{
		"title":     readerTitlePrefix + name,
		"key":       strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))),
		"read_only": true,
	})
	data, status, err := api("POST", "https://api.github.com/repos/"+repo+"/keys", token, body)
	if err != nil {
		return Reader{}, err
	}
	if status != http.StatusCreated {
		return Reader{}, deployKeyError(data, status, "adding the reader")
	}
	var k struct {
		ID        int64  `json:"id"`
		CreatedAt string `json:"created_at"`
	}
	json.Unmarshal(data, &k)
	return Reader{
		ID:    k.ID,
		Name:  name,
		Added: k.CreatedAt,
		Link:  ShareLink(SharedBook{Repo: repo, Title: bookTitle, Key: base64.RawURLEncoding.EncodeToString(priv.Seed())}),
	}, nil
}

// RemoveReader deletes a reader's key, so their copy stops getting updates.
func RemoveReader(token, repo string, id int64) error {
	if token == "" {
		return fmt.Errorf("sign in to GitHub first")
	}
	data, status, err := api("DELETE", fmt.Sprintf("https://api.github.com/repos/%s/keys/%d", repo, id), token, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusNotFound { // already gone is fine
		return deployKeyError(data, status, "removing the reader")
	}
	return nil
}

// deployKeyError explains the ways the deploy-key API commonly says no.
func deployKeyError(data []byte, status int, doing string) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrSignInExpired
	case http.StatusNotFound, http.StatusForbidden:
		return fmt.Errorf("GitHub won’t let this account manage who can read this book. Only the book’s owner can share it, and organizations can turn sharing off")
	}
	if status == http.StatusUnprocessableEntity && bytes.Contains(bytes.ToLower(data), []byte("deploy keys are disabled")) {
		return fmt.Errorf("this repository’s organization has turned off read-only keys, so it can’t be shared with beta readers")
	}
	return statusError(data, status, doing)
}

// ShareLink builds the link sent to a reader.
func ShareLink(b SharedBook) string {
	v := url.Values{"repo": {b.Repo}, "key": {b.Key}}
	if b.Title != "" {
		v.Set("title", b.Title)
	}
	return ShareLinkBase + "#" + v.Encode()
}

// ParseShareLink reads a share link, or just the part after its #.
func ParseShareLink(link string) (SharedBook, error) {
	link = strings.TrimSpace(link)
	if _, frag, ok := strings.Cut(link, "#"); ok {
		link = frag
	}
	v, err := url.ParseQuery(link)
	b := SharedBook{Repo: v.Get("repo"), Title: v.Get("title"), Key: v.Get("key")}
	if err != nil || strings.Count(b.Repo, "/") != 1 || b.Key == "" {
		return SharedBook{}, fmt.Errorf("that doesn’t look like a beta reader link. Copy the whole link the author sent you")
	}
	if _, err := readerSigner(b.Key); err != nil {
		return SharedBook{}, fmt.Errorf("that beta reader link is incomplete. Copy the whole link the author sent you")
	}
	return b, nil
}

// ReaderClone downloads a shared book into dest (which must not exist yet) and
// marks it as a reader copy. A failed clone leaves nothing behind.
func ReaderClone(dest string, b SharedBook) error {
	auth, err := readerAuth(b.Key)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), NetworkTimeout)
	defer cancel()
	if _, err := git.PlainCloneContext(ctx, dest, false, &git.CloneOptions{
		URL:  readerURL(b.Repo),
		Auth: auth,
	}); err != nil {
		os.RemoveAll(dest)
		return friendlyReaderError(err)
	}
	data, _ := json.MarshalIndent(map[string]string{"repo": b.Repo, "key": b.Key}, "", "  ")
	if err := os.WriteFile(filepath.Join(dest, ".git", readerFile), data, 0o600); err != nil {
		os.RemoveAll(dest)
		return err
	}
	return nil
}

// IsReaderCopy reports whether dir is a beta reader's copy of a book.
func IsReaderCopy(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git", readerFile))
	return err == nil
}

// ReaderUpdate brings a reader copy up to date with what the author has backed
// up, and reports whether anything changed. The reader never writes, so rather
// than a pull (which would trip over anything changed locally, or over history
// the author rewrote) the copy is simply reset to match GitHub.
func ReaderUpdate(dir string) (changed bool, err error) {
	data, err := os.ReadFile(filepath.Join(dir, ".git", readerFile))
	if err != nil {
		return false, fmt.Errorf("this isn’t a shared book")
	}
	var saved struct{ Repo, Key string }
	json.Unmarshal(data, &saved)
	auth, err := readerAuth(saved.Key)
	if err != nil {
		return false, err
	}
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), NetworkTimeout)
	defer cancel()
	err = repo.FetchContext(ctx, &git.FetchOptions{
		RemoteName: "origin",
		RemoteURL:  readerURL(saved.Repo),
		RefSpecs:   []config.RefSpec{"+refs/heads/*:refs/remotes/origin/*"},
		Auth:       auth,
		Force:      true,
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return false, friendlyReaderError(err)
	}
	head, err := repo.Head()
	if err != nil {
		return false, err
	}
	remote, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", head.Name().Short()), true)
	if err != nil {
		return false, fmt.Errorf("the author’s copy of this book has moved. Ask them for a new link")
	}
	wt, err := repo.Worktree()
	if err != nil {
		return false, err
	}
	if err := wt.Reset(&git.ResetOptions{Commit: remote.Hash(), Mode: git.HardReset}); err != nil {
		return false, err
	}
	return remote.Hash() != head.Hash(), nil
}

// readerURL connects over port 443, which networks that block SSH's usual port
// still allow.
func readerURL(repo string) string {
	return "ssh://git@ssh.github.com:443/" + repo + ".git"
}

func readerSigner(key string) (ssh.Signer, error) {
	seed, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("this book’s reader key is damaged. Ask the author for a new link")
	}
	return ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
}

func readerAuth(key string) (transport.AuthMethod, error) {
	signer, err := readerSigner(key)
	if err != nil {
		return nil, err
	}
	pinned := map[string]bool{}
	for _, line := range githubHostKeys {
		if k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line)); err == nil {
			pinned[string(k.Marshal())] = true
		}
	}
	return &gitssh.PublicKeys{
		User:   "git",
		Signer: signer,
		HostKeyCallbackHelper: gitssh.HostKeyCallbackHelper{
			HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
				if !pinned[string(key.Marshal())] {
					return fmt.Errorf("couldn’t confirm this is really GitHub, so the book wasn’t downloaded")
				}
				return nil
			},
		},
	}, nil
}

// friendlyReaderError explains a failed download in reader terms. A removed key
// fails at sign-in, so that's read as the author no longer sharing.
func friendlyReaderError(err error) error {
	msg := err.Error()
	switch {
	case IsAuthError(err), errors.Is(err, transport.ErrRepositoryNotFound),
		strings.Contains(msg, "unable to authenticate"):
		return fmt.Errorf("the author has stopped sharing this book, or the link is no longer valid")
	case errors.Is(err, transport.ErrEmptyRemoteRepository):
		return fmt.Errorf("the author hasn’t backed up anything to share yet")
	case IsNetworkError(err):
		return fmt.Errorf("couldn’t reach GitHub. Check your internet connection")
	}
	return err
}
