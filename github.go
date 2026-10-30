package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"authors-workshop/core"
)

// In-app GitHub sign-in via the OAuth device flow (core/github.go). We keep the
// token in the app's own macOS keychain item (keychain_darwin.go), and hand it
// to go-git and the GitHub API, so cloning, backing up and the repository list
// all authenticate without any further prompting.
//
// Nothing here takes a project path. The credential belongs to the computer, not
// to one book, so the startup screen can sign in before any project exists.

// GitHubLogin is the device-flow prompt shown to the user: enter UserCode at
// VerificationURI. DeviceCode + Interval are passed back to GitHubFinishLogin.
type GitHubLogin struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	DeviceCode      string `json:"deviceCode"`
	Interval        int    `json:"interval"`
}

// GitHubAccount is app-level sign-in state, for surfaces with no project open.
type GitHubAccount struct {
	SignedIn bool   `json:"signedIn"`
	Login    string `json:"login"`
}

// GitHubRepo is one repository in the "open from GitHub" picker.
type GitHubRepo struct {
	Name      string `json:"name"`
	FullName  string `json:"fullName"`
	Private   bool   `json:"private"`
	CloneURL  string `json:"cloneUrl"`
	UpdatedAt string `json:"updatedAt"`
}

// GitHubStartLogin asks GitHub for a device + user code to begin sign-in.
func (a *App) GitHubStartLogin() (GitHubLogin, error) {
	lg, err := core.StartLogin()
	return GitHubLogin(lg), err
}

// GitHubFinishLogin waits for the user to authorize the device code in their
// browser, then stores the resulting token in the keychain. It blocks
// until GitHub responds, the code expires, or a ~15-minute safety timeout
// elapses. Wails dispatches every frontend call on its own goroutine, so this
// blocking wait doesn't hold up autosave or anything else.
func (a *App) GitHubFinishLogin(deviceCode string, interval int) (GitHubAccount, error) {
	login, token, err := core.FinishLogin(deviceCode, interval)
	if err != nil {
		return GitHubAccount{}, err
	}
	if err := storeCredentials(login, token); err != nil {
		return GitHubAccount{}, fmt.Errorf("signed in, but couldn’t save your GitHub credential: %w", err)
	}
	return currentAccount(), nil
}

// GitHubStatus reports whether a GitHub credential is available to the app, for
// screens that have no project open. Named to match GitStatus.
func (a *App) GitHubStatus() (GitHubAccount, error) {
	return currentAccount(), nil
}

// GitHubListRepos returns the signed-in account's repositories, most recently
// updated first, for the "open from GitHub" picker.
func (a *App) GitHubListRepos() ([]GitHubRepo, error) {
	_, token := githubCredentials()
	list, err := core.ListRepos(token)
	if errors.Is(err, core.ErrSignInExpired) {
		// The stored token was revoked on github.com. Clear it, so the next screen
		// offers a fresh sign-in instead of failing this way forever.
		eraseCredentials()
	}
	if err != nil {
		return nil, err
	}
	repos := make([]GitHubRepo, 0, len(list))
	for _, r := range list {
		repos = append(repos, GitHubRepo(r))
	}
	return repos, nil
}

// GitCreateRepo creates a private GitHub repository via the API, wires it up as
// "origin", and pushes the current branch. Requires a signed-in GitHub account.
func (a *App) GitCreateRepo(projectPath string) (GitState, error) {
	if _, err := os.Stat(filepath.Join(projectPath, ".git")); err != nil {
		return GitState{}, fmt.Errorf("turn on version history before backing up to GitHub")
	}
	_, token := githubCredentials()
	cloneURL, err := core.CreateRepo(token, filepath.Base(projectPath))
	if err != nil {
		return GitState{}, err
	}
	if _, err := a.GitSetRemote(projectPath, cloneURL); err != nil {
		return GitState{}, err
	}
	return a.GitPush(projectPath)
}

// currentAccount describes the GitHub credential stored in the keychain.
func currentAccount() GitHubAccount {
	login, token := githubCredentials()
	if token == "" {
		return GitHubAccount{}
	}
	if login == core.CredentialSentinel {
		login = "" // a working token, but no name worth showing
	}
	return GitHubAccount{SignedIn: true, Login: login}
}

// githubCredentials returns the stored username and token. An empty token means
// "not signed in".
func githubCredentials() (login, token string) {
	login, token, _ = keychainRead()
	return login, token
}

// storeCredentials saves the GitHub token to the keychain, replacing any older
// one, so future clones and backups authenticate silently.
func storeCredentials(login, token string) error {
	if login == "" {
		login = core.CredentialSentinel
	}
	return keychainWrite(login, token)
}

// eraseCredentials drops the stored token, so one GitHub no longer accepts
// doesn't leave the user stuck "signed in" to an account that fails every request.
func eraseCredentials() {
	keychainErase()
}
