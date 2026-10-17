package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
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

// networkTimeout bounds a clone, push or pull, so a dead connection surfaces as
// an error instead of a settings screen stuck on "busy" forever.
const networkTimeout = 5 * time.Minute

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
	st.Branch = currentBranch(repo)
	if u := originURL(repo); u != "" {
		st.HasRemote = true
		st.RemoteURL = u
	}
	if n, err := changeCount(repo); err == nil && n > 0 {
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
	name := repoFolderName(remoteURL)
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
	ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
	defer cancel()
	if _, err := git.PlainCloneContext(ctx, dest, false, &git.CloneOptions{
		URL:  fetchURL(remoteURL),
		Auth: authFor(fetchURL(remoteURL)),
	}); err != nil {
		os.RemoveAll(dest) // a failed clone can leave a partial dir behind
		return nil, friendlyCloneError(remoteURL, err)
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

// repoFolderName derives a local folder name from a clone URL, stripping any
// trailing slash and ".git" and taking the last path segment. Handles both
// https://host/owner/name(.git) and git@host:owner/name(.git) forms.
func repoFolderName(url string) string {
	s := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if i := strings.LastIndexAny(s, "/:"); i >= 0 {
		s = s[i+1:]
	}
	if s == "" {
		return "cloned-project"
	}
	return s
}

// GitPush publishes local commits to origin, recording the upstream on first
// push so the ahead/behind counts have something to compare against.
func (a *App) GitPush(projectPath string) (GitState, error) {
	repo, err := git.PlainOpen(projectPath)
	if err != nil {
		return GitState{}, err
	}
	remoteURL := originURL(repo)
	if remoteURL == "" {
		return GitState{}, fmt.Errorf("this book isn’t connected to GitHub yet")
	}
	branch := currentBranch(repo)
	ref := plumbing.NewBranchReferenceName(branch)
	ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
	defer cancel()
	err = repo.PushContext(ctx, &git.PushOptions{
		RemoteName: "origin",
		RemoteURL:  fetchURL(remoteURL),
		RefSpecs:   []config.RefSpec{config.RefSpec(ref + ":" + ref)},
		Auth:       authFor(fetchURL(remoteURL)),
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return GitState{}, friendlyPushError(err)
	}
	if cfg, err := repo.Config(); err == nil {
		if _, ok := cfg.Branches[branch]; !ok {
			repo.CreateBranch(&config.Branch{Name: branch, Remote: "origin", Merge: ref})
		}
	}
	return a.GitStatus(projectPath)
}

// GitPull fast-forwards to the latest version on origin. Uncommitted edits are
// refused up front: go-git moves the branch before it updates the files, so a
// pull that stopped halfway would leave the writer's edits looking like they
// undo the incoming changes.
func (a *App) GitPull(projectPath string) (GitState, error) {
	repo, err := git.PlainOpen(projectPath)
	if err != nil {
		return GitState{}, err
	}
	remoteURL := originURL(repo)
	if remoteURL == "" {
		return GitState{}, fmt.Errorf("this book isn’t connected to GitHub yet")
	}
	if n, err := changeCount(repo); err != nil {
		return GitState{}, err
	} else if n > 0 {
		return GitState{}, fmt.Errorf("save a version of your recent changes first, then get the latest")
	}
	wt, err := repo.Worktree()
	if err != nil {
		return GitState{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
	defer cancel()
	err = wt.PullContext(ctx, &git.PullOptions{
		RemoteName:    "origin",
		RemoteURL:     fetchURL(remoteURL),
		ReferenceName: plumbing.NewBranchReferenceName(currentBranch(repo)),
		Auth:          authFor(fetchURL(remoteURL)),
	})
	switch {
	case err == nil, errors.Is(err, git.NoErrAlreadyUpToDate):
	case errors.Is(err, git.ErrNonFastForwardUpdate):
		return GitState{}, fmt.Errorf("this book has changed both here and on GitHub since it was last synced, and Author's Workshop can’t combine the two automatically. Back up from the computer with the newest work, then get the latest everywhere else")
	default:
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

// commitAll stages every change — new, edited and deleted files, respecting
// .gitignore — and commits it. Reports false, with no commit, when nothing changed.
func commitAll(repo *git.Repository, msg string) (bool, error) {
	wt, err := repo.Worktree()
	if err != nil {
		return false, err
	}
	status, err := wt.Status()
	if err != nil {
		return false, err
	}
	changed := false
	for path, fs := range status {
		if fs.Worktree == git.Unmodified {
			changed = changed || fs.Staging != git.Unmodified
			continue
		}
		changed = true
		if fs.Worktree == git.Deleted {
			_, err = wt.Remove(path)
		} else {
			_, err = wt.Add(path)
		}
		if err != nil {
			return false, err
		}
	}
	if !changed {
		return false, nil
	}
	_, err = wt.Commit(msg, &git.CommitOptions{Author: commitAuthor(repo)})
	return err == nil, err
}

// commitAuthor names who made a commit. Git's own identity is used if the writer
// has one set; inside the sandbox there's no ~/.gitconfig to read, so it falls
// back to the GitHub account, then to a neutral name.
func commitAuthor(repo *git.Repository) *object.Signature {
	sig := &object.Signature{When: time.Now()}
	if cfg, err := repo.ConfigScoped(config.GlobalScope); err == nil {
		sig.Name, sig.Email = cfg.User.Name, cfg.User.Email
	}
	if sig.Name == "" || sig.Email == "" {
		if login := currentAccount().Login; login != "" {
			sig.Name, sig.Email = login, login+"@users.noreply.github.com"
		} else {
			sig.Name, sig.Email = "Author's Workshop", "writer@authorsworkshop.invalid"
		}
	}
	return sig
}

// currentBranch is the branch HEAD points at, even before its first commit.
func currentBranch(repo *git.Repository) string {
	ref, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		return ""
	}
	if ref.Type() == plumbing.SymbolicReference {
		return ref.Target().Short()
	}
	return "HEAD" // detached
}

// originURL is the "origin" remote's address, or "" if there isn't one.
func originURL(repo *git.Repository) string {
	remote, err := repo.Remote("origin")
	if err != nil || len(remote.Config().URLs) == 0 {
		return ""
	}
	return remote.Config().URLs[0]
}

// changeCount is the number of new, edited or deleted paths not yet committed.
func changeCount(repo *git.Repository) (int, error) {
	wt, err := repo.Worktree()
	if err != nil {
		return 0, err
	}
	status, err := wt.Status()
	if err != nil {
		return 0, err
	}
	n := 0
	for _, fs := range status {
		if fs.Staging != git.Unmodified || fs.Worktree != git.Unmodified {
			n++
		}
	}
	return n, nil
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

// fetchURL rewrites a GitHub SSH address (git@github.com:owner/repo or
// ssh://git@github.com/owner/repo) to its https:// form. The sandbox can't reach
// ~/.ssh, so a book cloned with the system git would otherwise fail to sync; over
// https it uses the in-app GitHub sign-in instead. The stored remote is left
// alone so the writer's own git keeps using SSH. Other addresses pass through.
func fetchURL(remoteURL string) string {
	var path string
	if rest, ok := strings.CutPrefix(remoteURL, "git@github.com:"); ok {
		path = rest
	} else if u, err := url.Parse(remoteURL); err == nil && u.Scheme == "ssh" && strings.EqualFold(u.Hostname(), "github.com") {
		path = strings.TrimPrefix(u.Path, "/")
	} else {
		return remoteURL
	}
	return "https://github.com/" + path
}

// authFor returns the GitHub token as credentials for an https://github.com
// address, and nothing for any other host, so the token never leaves for a
// server that isn't GitHub.
func authFor(remoteURL string) transport.AuthMethod {
	u, err := url.Parse(remoteURL)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "github.com") {
		return nil
	}
	login, token := githubCredentials()
	if token == "" {
		return nil
	}
	if login == "" {
		login = credentialSentinel
	}
	return &githttp.BasicAuth{Username: login, Password: token}
}

// isAuthError reports a missing, expired or insufficient GitHub sign-in.
func isAuthError(err error) bool {
	return errors.Is(err, transport.ErrAuthenticationRequired) ||
		errors.Is(err, transport.ErrAuthorizationFailed)
}

// isNetworkError reports that the server couldn't be reached at all.
func isNetworkError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded)
}

// friendlyAuthError rewrites credential and connection failures into a plain
// next step, leaving other errors untouched.
func friendlyAuthError(err error) error {
	switch {
	case isAuthError(err):
		return fmt.Errorf("couldn’t sign in to GitHub — you may need to sign in again under “Back up to GitHub”")
	case isNetworkError(err):
		return fmt.Errorf("couldn’t reach GitHub — check your internet connection and try again")
	}
	return err
}

// friendlyPushError adds the one push-specific case — GitHub has commits this
// computer doesn't — to friendlyAuthError.
func friendlyPushError(err error) error {
	if strings.Contains(err.Error(), "non-fast-forward") || errors.Is(err, git.ErrForceNeeded) {
		return fmt.Errorf("GitHub has newer changes than this computer. Get the latest first, then back up again")
	}
	return friendlyAuthError(err)
}

// friendlyCloneError turns clone failures into a concrete next step. Cloning goes
// over https:// using the token from our in-app GitHub sign-in, so the usual
// cause is a missing or expired sign-in.
func friendlyCloneError(remoteURL string, err error) error {
	switch {
	case fetchURL(remoteURL) == remoteURL && (strings.HasPrefix(remoteURL, "git@") || strings.HasPrefix(remoteURL, "ssh://")):
		return fmt.Errorf("that’s an SSH address, which Author's Workshop can’t use. Use the https:// address instead, or sign in to GitHub and pick the book from your list")
	case isAuthError(err):
		return fmt.Errorf("couldn’t sign in to that repository. Sign in to GitHub and try again — your sign-in may have expired")
	case errors.Is(err, transport.ErrRepositoryNotFound):
		// Wrong URL, or a private repo this account can't see (GitHub hides which).
		return fmt.Errorf("couldn’t find that repository. Check the address, and that the GitHub account you signed in with can open it")
	case errors.Is(err, transport.ErrEmptyRemoteRepository):
		return fmt.Errorf("that repository is empty, so there’s no book in it to open")
	case isNetworkError(err):
		return fmt.Errorf("couldn’t reach the server. Check your internet connection and that the address is correct")
	}
	return err
}
