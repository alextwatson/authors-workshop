package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"authors-workshop/core"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Optional, opt-in version control. A project folder is already a plain
// directory of files, so it maps directly onto a git repository. Git runs
// in-process via go-git rather than the system `git` binary: writers needn't
// install anything, and it works inside the Mac App Store sandbox, which can't
// run outside programs. GitHub sign-in is handled in-app via the OAuth device
// flow (github.go); the token lives in the app's own keychain item and is handed
// to go-git for every network operation on a github.com address.
//
// The one thing go-git can't do is merge, so "get latest" only fast-forwards.
// A book edited in two places since the last sync gets a plain explanation
// rather than a merge.

// GitState is a snapshot of a project's git status for the settings UI.
type GitState struct {
	IsRepo      bool   `json:"isRepo"`      // is the project folder a git repo?
	Branch      string `json:"branch"`      // current branch name
	HasRemote   bool   `json:"hasRemote"`   // is an "origin" remote configured?
	RemoteURL   string `json:"remoteUrl"`   // origin URL, if any
	Dirty       bool   `json:"dirty"`       // are there uncommitted changes?
	ChangeCount int    `json:"changeCount"` // number of changed/untracked paths
	Ahead       int    `json:"ahead"`       // commits not yet pushed to origin
	Behind      int    `json:"behind"`      // commits on origin not yet pulled
	SignedIn    bool   `json:"signedIn"`    // is a GitHub credential available?
	GitHubUser  string `json:"githubUser"`  // the signed-in GitHub username, if known
}

// GitCommitInfo is one entry in the version history.
type GitCommitInfo struct {
	Hash    string `json:"hash"`
	Date    string `json:"date"`
	Message string `json:"message"`
}

// GitStatus reports the project's version-control state. "Not a repo yet" isn't
// an error — it's a flag on the returned struct so the UI can offer to enable
// version control.
func (a *App) GitStatus(projectPath string) (GitState, error) {
	var st GitState
	// The GitHub sign-in belongs to the computer rather than to this project, so
	// it comes from one place.
	if acct := currentAccount(); acct.SignedIn {
		st.SignedIn = true
		st.GitHubUser = acct.Login
	}
	repo, err := git.PlainOpen(projectPath)
	if err != nil {
		return st, nil // not a repo yet
	}
	st.IsRepo = true
	st.Branch = core.CurrentBranch(repo)
	if u := core.OriginURL(repo); u != "" {
		st.HasRemote = true
		st.RemoteURL = u
	}
	if n, err := core.ChangeCount(repo); err == nil && n > 0 {
		st.Dirty = true
		st.ChangeCount = n
	}
	st.Ahead, st.Behind = aheadBehind(repo, st.Branch)
	return st, nil
}

// GitInit turns the project folder into a git repository on a "main" branch,
// adds a .gitignore for the app's temp/OS files, and records an initial commit.
func (a *App) GitInit(projectPath string) (GitState, error) {
	if _, err := git.PlainOpen(projectPath); err == nil {
		return a.GitStatus(projectPath) // already a repo
	}
	repo, err := git.PlainInitWithOptions(projectPath, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	if err != nil {
		return GitState{}, err
	}
	gitignore := filepath.Join(projectPath, ".gitignore")
	if _, err := os.Stat(gitignore); os.IsNotExist(err) {
		// .tmp-* are the in-flight files from writeFileAtomic.
		writeFileAtomic(gitignore, []byte(".tmp-*\n.DS_Store\n"))
	}
	if _, err := commitAll(repo, "Initial version"); err != nil {
		return GitState{}, err
	}
	return a.GitStatus(projectPath)
}

// GitCommit stages every change and records a snapshot. A blank message becomes
// a timestamped default. If nothing has changed it returns the current status
// without error, so the button is always safe to press.
func (a *App) GitCommit(projectPath, message string) (GitState, error) {
	repo, err := git.PlainOpen(projectPath)
	if err != nil {
		return GitState{}, err
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "Snapshot " + nowStamp()
	}
	if _, err := commitAll(repo, msg); err != nil {
		return GitState{}, err
	}
	return a.GitStatus(projectPath)
}

// GitSetRemote points "origin" at the given GitHub URL, adding or updating it as
// needed. An empty URL removes the remote.
func (a *App) GitSetRemote(projectPath, remoteURL string) (GitState, error) {
	remoteURL = strings.TrimSpace(remoteURL)
	repo, err := git.PlainOpen(projectPath)
	if err != nil {
		return GitState{}, err
	}
	_, getErr := repo.Remote("origin")
	if getErr == nil {
		if err := repo.DeleteRemote("origin"); err != nil {
			return GitState{}, err
		}
	}
	if remoteURL != "" {
		if _, err := repo.CreateRemote(&config.RemoteConfig{
			Name: "origin",
			URLs: []string{remoteURL},
		}); err != nil {
			return GitState{}, err
		}
	}
	return a.GitStatus(projectPath)
}

// GitClone clones a repository into a folder the user picks, then opens it as a
// project. Returns nil (no error) if the user cancels the folder picker, and an
// error if the cloned repo isn't an Author's Workshop project.
func (a *App) GitClone(remoteURL string) (*Project, error) {
	remoteURL = strings.TrimSpace(remoteURL)
	if remoteURL == "" {
		return nil, fmt.Errorf("enter a repository URL")
	}
	parent, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose where to clone the project",
		DefaultDirectory:     booksFolder(),
		CanCreateDirectories: true,
	})
	if err != nil {
		return nil, err
	}
	if parent == "" {
		return nil, nil // user cancelled
	}
	if err := checkNotInsideBook(parent); err != nil {
		return nil, err
	}
	name := core.RepoFolderName(remoteURL)
	dest := filepath.Join(parent, name)
	if _, err := os.Stat(dest); err == nil {
		// Picking the same book twice is ordinary now that there's a repo list:
		// if it's already on disk and it's one of ours, just open it.
		meta, err := readProjectMeta(dest)
		if err != nil {
			return nil, fmt.Errorf("a folder named %q already exists there", name)
		}
		rememberFolder(dest)
		return &Project{Path: dest, Meta: meta}, nil
	}
	login, token := githubCredentials()
	if err := core.Clone(dest, remoteURL, login, token); err != nil {
		return nil, err
	}
	meta, err := readProjectMeta(dest)
	if err != nil {
		os.RemoveAll(dest) // not one of our projects — don't leave a stray clone behind
		return nil, fmt.Errorf("that repository isn’t an Author's Workshop project, so the downloaded copy was removed: %w", err)
	}
	rememberFolder(dest)
	return &Project{Path: dest, Meta: meta}, nil
}

// OpenURL opens a URL in the user's default browser — used by the "View on
// GitHub" link so a writer can see their backed-up book on the web.
func (a *App) OpenURL(url string) {
	runtime.BrowserOpenURL(a.ctx, url)
}

// GitPush publishes local commits to origin (see core.Push).
func (a *App) GitPush(projectPath string) (GitState, error) {
	login, token := githubCredentials()
	if err := core.Push(projectPath, login, token); err != nil {
		return GitState{}, friendlyPushError(err)
	}
	return a.GitStatus(projectPath)
}

// GitPull fast-forwards to the latest version on origin (see core.Pull).
func (a *App) GitPull(projectPath string) (GitState, error) {
	login, token := githubCredentials()
	if err := core.Pull(projectPath, login, token); err != nil {
		return GitState{}, friendlyAuthError(err)
	}
	return a.GitStatus(projectPath)
}

// GitLog returns the most recent commits, newest first, for the history list.
func (a *App) GitLog(projectPath string, limit int) ([]GitCommitInfo, error) {
	if limit <= 0 {
		limit = 20
	}
	commits := []GitCommitInfo{}
	repo, err := git.PlainOpen(projectPath)
	if err != nil {
		return commits, nil
	}
	iter, err := repo.Log(&git.LogOptions{Order: git.LogOrderCommitterTime})
	if err != nil {
		// An unborn branch (no commits yet) isn't an error for the UI.
		return commits, nil
	}
	defer iter.Close()
	for len(commits) < limit {
		c, err := iter.Next()
		if err != nil {
			break
		}
		subject, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
		commits = append(commits, GitCommitInfo{
			Hash:    c.Hash.String()[:7],
			Date:    c.Author.When.Format("2006-01-02"),
			Message: subject,
		})
	}
	return commits, nil
}

// commitAll commits every change, named for the signed-in GitHub account if
// git has no identity (see core.CommitAll).
func commitAll(repo *git.Repository, msg string) (bool, error) {
	return core.CommitAll(repo, msg, currentAccount().Login)
}

// aheadBehind counts commits on the branch and not its upstream (ahead), and the
// reverse (behind). Without an upstream both are zero. A book's history is
// small enough that walking both ancestries outright is cheap.
func aheadBehind(repo *git.Repository, branch string) (ahead, behind int) {
	cfg, err := repo.Config()
	if err != nil {
		return 0, 0
	}
	b, ok := cfg.Branches[branch]
	if !ok || b.Remote == "" || b.Merge == "" {
		return 0, 0
	}
	local, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return 0, 0
	}
	upstream, err := repo.Reference(plumbing.NewRemoteReferenceName(b.Remote, b.Merge.Short()), true)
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

// friendlyAuthError rewrites credential and connection failures into a plain
// next step, leaving other errors untouched.
func friendlyAuthError(err error) error {
	switch {
	case core.IsAuthError(err):
		return fmt.Errorf("couldn’t sign in to GitHub — you may need to sign in again under “Back up to GitHub”")
	case core.IsNetworkError(err):
		return fmt.Errorf("couldn’t reach GitHub — check your internet connection and try again")
	}
	return err
}

// friendlyPushError adds the one push-specific case — GitHub has commits this
// computer doesn't — to friendlyAuthError.
func friendlyPushError(err error) error {
	if errors.Is(err, core.ErrBehind) {
		return fmt.Errorf("GitHub has newer changes than this computer. Get the latest first, then back up again")
	}
	return friendlyAuthError(err)
}

// authFor returns the stored GitHub credential for remoteURL (see core.Auth).
func authFor(remoteURL string) transport.AuthMethod {
	login, token := githubCredentials()
	return core.Auth(remoteURL, login, token)
}
