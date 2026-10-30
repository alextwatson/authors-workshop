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
