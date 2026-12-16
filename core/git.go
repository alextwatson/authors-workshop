package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// NetworkTimeout bounds a clone, push or pull, so a dead connection surfaces as
// an error instead of a screen stuck on "busy" forever.
const NetworkTimeout = 5 * time.Minute

// Clone clones remoteURL into dest (which must not exist yet), authenticating
// with the GitHub credential if it's a github.com address. A failed clone
// leaves nothing behind.
func Clone(dest, remoteURL, login, token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), NetworkTimeout)
	defer cancel()
	if _, err := git.PlainCloneContext(ctx, dest, false, &git.CloneOptions{
		URL:  FetchURL(remoteURL),
		Auth: Auth(FetchURL(remoteURL), login, token),
	}); err != nil {
		os.RemoveAll(dest) // a failed clone can leave a partial dir behind
		return friendlyCloneError(remoteURL, err)
	}
	return nil
}

// RepoFolderName derives a local folder name from a clone URL, stripping any
// trailing slash and ".git" and taking the last path segment. Handles both
// https://host/owner/name(.git) and git@host:owner/name(.git) forms.
func RepoFolderName(url string) string {
	s := strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if i := strings.LastIndexAny(s, "/:"); i >= 0 {
		s = s[i+1:]
	}
	if s == "" {
		return "cloned-project"
	}
	return s
}

// FetchURL rewrites a GitHub SSH address (git@github.com:owner/repo or
// ssh://git@github.com/owner/repo) to its https:// form. The sandbox can't reach
// ~/.ssh, so a book cloned with the system git would otherwise fail to sync; over
// https it uses the in-app GitHub sign-in instead. The stored remote is left
// alone so the writer's own git keeps using SSH. Other addresses pass through.
func FetchURL(remoteURL string) string {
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

// Auth returns the GitHub token as credentials for an https://github.com
// address, and nothing for any other host, so the token never leaves for a
// server that isn't GitHub.
func Auth(remoteURL, login, token string) transport.AuthMethod {
	u, err := url.Parse(remoteURL)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "github.com") {
		return nil
	}
	if token == "" {
		return nil
	}
	if login == "" {
		login = CredentialSentinel
	}
	return &githttp.BasicAuth{Username: login, Password: token}
}

// IsAuthError reports a missing, expired or insufficient GitHub sign-in.
func IsAuthError(err error) bool {
	return errors.Is(err, transport.ErrAuthenticationRequired) ||
		errors.Is(err, transport.ErrAuthorizationFailed)
}

// IsNetworkError reports that the server couldn't be reached at all.
func IsNetworkError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded)
}

// friendlyCloneError turns clone failures into a concrete next step. Cloning goes
// over https:// using the token from our in-app GitHub sign-in, so the usual
// cause is a missing or expired sign-in.
func friendlyCloneError(remoteURL string, err error) error {
	switch {
	case FetchURL(remoteURL) == remoteURL && (strings.HasPrefix(remoteURL, "git@") || strings.HasPrefix(remoteURL, "ssh://")):
		return fmt.Errorf("that’s an SSH address, which Author's Workshop can’t use. Use the https:// address instead, or sign in to GitHub and pick the book from your list")
	case IsAuthError(err):
		return fmt.Errorf("couldn’t sign in to that repository. Sign in to GitHub and try again — your sign-in may have expired")
	case errors.Is(err, transport.ErrRepositoryNotFound):
		// Wrong URL, or a private repo this account can't see (GitHub hides which).
		return fmt.Errorf("couldn’t find that repository. Check the address, and that the GitHub account you signed in with can open it")
	case errors.Is(err, transport.ErrEmptyRemoteRepository):
		return fmt.Errorf("that repository is empty, so there’s no book in it to open")
	case IsNetworkError(err):
		return fmt.Errorf("couldn’t reach the server. Check your internet connection and that the address is correct")
	}
	return err
}

// ErrLocalChanges means the book has edits that aren't in a saved version yet,
// so getting the latest is refused (see Pull). Each app words it its own way.
var ErrLocalChanges = errors.New("save a version of your recent changes first, then get the latest")

// Pull fast-forwards dir to the latest version on origin, authenticating with
// the GitHub credential if it's a github.com address. Uncommitted edits are
// refused up front: go-git moves the branch before it updates the files, so a
// pull that stopped halfway would leave the writer's edits looking like they
// undo the incoming changes. Already up to date is not an error; a copy that
// has versions GitHub lacks is ErrDiverged (see Combine).
func Pull(dir, login, token string) error {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	remoteURL := OriginURL(repo)
	if remoteURL == "" {
		return fmt.Errorf("this book isn’t connected to GitHub yet")
	}
	if n, err := ChangeCount(repo); err != nil {
		return err
	} else if n > 0 {
		return ErrLocalChanges
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), NetworkTimeout)
	defer cancel()
	err = wt.PullContext(ctx, &git.PullOptions{
		RemoteName:    "origin",
		RemoteURL:     FetchURL(remoteURL),
		ReferenceName: plumbing.NewBranchReferenceName(CurrentBranch(repo)),
		Auth:          Auth(FetchURL(remoteURL), login, token),
	})
	switch {
	case err == nil, errors.Is(err, git.NoErrAlreadyUpToDate):
		return nil
	case errors.Is(err, git.ErrNonFastForwardUpdate):
		return ErrDiverged
	}
	return err
}

// ErrBehind means GitHub has commits this copy doesn't, so a push was refused.
var ErrBehind = errors.New("GitHub has newer changes than this copy of the book")

// Push publishes local commits to origin, recording the upstream on first push
// so ahead/behind counts have something to compare against. Already up to date
// is not an error; GitHub being ahead is ErrBehind, or ErrDiverged if this copy
// is also ahead of GitHub (see Combine).
func Push(dir, login, token string) error {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	remoteURL := OriginURL(repo)
	if remoteURL == "" {
		return fmt.Errorf("this book isn’t connected to GitHub yet")
	}
	branch := CurrentBranch(repo)
	ref := plumbing.NewBranchReferenceName(branch)
	ctx, cancel := context.WithTimeout(context.Background(), NetworkTimeout)
	defer cancel()
	err = repo.PushContext(ctx, &git.PushOptions{
		RemoteName: "origin",
		RemoteURL:  FetchURL(remoteURL),
		RefSpecs:   []config.RefSpec{config.RefSpec(ref + ":" + ref)},
		Auth:       Auth(FetchURL(remoteURL), login, token),
	})
	switch {
	case err == nil, errors.Is(err, git.NoErrAlreadyUpToDate):
	case strings.Contains(err.Error(), "non-fast-forward"), errors.Is(err, git.ErrForceNeeded):
		// Note what GitHub has, so Diverged can tell whether the two copies split.
		fetch(ctx, repo, remoteURL, branch, login, token)
		if Diverged(dir) {
			return ErrDiverged
		}
		return ErrBehind
	default:
		return err
	}
	if cfg, err := repo.Config(); err == nil {
		if _, ok := cfg.Branches[branch]; !ok {
			repo.CreateBranch(&config.Branch{Name: branch, Remote: "origin", Merge: ref})
		}
	}
	return nil
}

// CommitAll stages every change — new, edited and deleted files, respecting
// .gitignore — and commits it, reporting whether there was anything to commit.
// login is the GitHub account, used to name the author when git has no identity.
func CommitAll(repo *git.Repository, msg, login string) (bool, error) {
	wt, err := repo.Worktree()
	if err != nil {
		return false, err
	}
	changed, err := stageAll(wt)
	if err != nil || !changed {
		return false, err
	}
	_, err = wt.Commit(msg, &git.CommitOptions{Author: commitAuthor(repo, login)})
	return err == nil, err
}

// stageAll stages every change, reporting whether anything is staged.
func stageAll(wt *git.Worktree) (bool, error) {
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
	return changed, nil
}

// commitAuthor names who made a commit. Git's own identity is used if the writer
// has one set; inside the sandbox (or on a phone) there's no ~/.gitconfig to
// read, so it falls back to the GitHub account, then to a neutral name.
func commitAuthor(repo *git.Repository, login string) *object.Signature {
	sig := &object.Signature{When: time.Now()}
	if cfg, err := repo.ConfigScoped(config.GlobalScope); err == nil {
		sig.Name, sig.Email = cfg.User.Name, cfg.User.Email
	}
	if sig.Name == "" || sig.Email == "" {
		if login != "" && login != CredentialSentinel {
			sig.Name, sig.Email = login, login+"@users.noreply.github.com"
		} else {
			sig.Name, sig.Email = "Author's Workshop", "writer@authorsworkshop.invalid"
		}
	}
	return sig
}

// Remote is the "origin" address of the repository at dir, or "" if dir isn't
// a repository or has no remote.
func Remote(dir string) string {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return ""
	}
	return OriginURL(repo)
}

// CurrentBranch is the checked-out branch's short name, or "HEAD" if detached.
func CurrentBranch(repo *git.Repository) string {
	ref, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		return ""
	}
	if ref.Type() == plumbing.SymbolicReference {
		return ref.Target().Short()
	}
	return "HEAD" // detached
}

// OriginURL is the "origin" remote's address, or "" if there isn't one.
func OriginURL(repo *git.Repository) string {
	remote, err := repo.Remote("origin")
	if err != nil || len(remote.Config().URLs) == 0 {
		return ""
	}
	return remote.Config().URLs[0]
}

// ChangeCount is the number of new, edited or deleted paths not yet committed.
func ChangeCount(repo *git.Repository) (int, error) {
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
