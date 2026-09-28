package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"
)

// In-app GitHub sign-in via the OAuth device flow — the same mechanism the gh
// CLI uses, and the one GitHub provides for native apps that can hold no client
// secret and run no server. The writer never types a password into the app: they
// confirm a short code in their browser, and GitHub hands us a token. We hand
// that token to git's own credential store (the macOS keychain), so `git push`,
// `git clone` and the GitHub API all authenticate without any further prompting.
//
// Nothing here takes a project path. The credential belongs to the computer, not
// to one book, so the startup screen can sign in before any project exists.

// githubClientIDConst is this app's GitHub OAuth App client ID. Create one at
// GitHub → Settings → Developer settings → OAuth Apps → New OAuth App, tick
// "Enable Device Flow", and paste its Client ID here (it's not a secret). It can
// also be supplied at runtime via the env var below, which takes precedence.
const githubClientIDConst = "Ov23li6JrD9ypewLGM98"

func githubClientID() string {
	if id := strings.TrimSpace(os.Getenv("AUTHORS_WORKSHOP_GITHUB_CLIENT_ID")); id != "" {
		return id
	}
	return githubClientIDConst
}

// credentialSentinel is the username git stores when GitHub's API didn't tell us
// the real login. It's a working credential, but not a name to show anyone.
const credentialSentinel = "x-access-token"

var httpClient = &http.Client{Timeout: 20 * time.Second}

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
	if githubClientID() == "" {
		return GitHubLogin{}, fmt.Errorf("GitHub sign-in isn’t set up in this build yet (missing OAuth client ID).")
	}
	m, err := postForm("https://github.com/login/device/code", url.Values{
		"client_id": {githubClientID()},
		"scope":     {"repo"},
	})
	if err != nil {
		return GitHubLogin{}, err
	}
	if e := str(m, "error_description"); e != "" {
		return GitHubLogin{}, fmt.Errorf("%s", e)
	}
	lg := GitHubLogin{
		UserCode:        str(m, "user_code"),
		VerificationURI: str(m, "verification_uri"),
		DeviceCode:      str(m, "device_code"),
		Interval:        intval(m, "interval"),
	}
	if lg.DeviceCode == "" || lg.UserCode == "" {
		return GitHubLogin{}, fmt.Errorf("GitHub didn’t return a sign-in code; please try again")
	}
	return lg, nil
}

// GitHubFinishLogin waits for the user to authorize the device code in their
// browser, then stores the resulting token in git's credential store. It blocks
// until GitHub responds, the code expires, or a ~15-minute safety timeout
// elapses. Wails dispatches every frontend call on its own goroutine, so this
// blocking wait doesn't hold up autosave or anything else.
func (a *App) GitHubFinishLogin(deviceCode string, interval int) (GitHubAccount, error) {
	token, err := pollForToken(deviceCode, interval)
	if err != nil {
		return GitHubAccount{}, err
	}
	if err := storeCredentials("", githubAPIUser(token), token); err != nil {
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
	_, token := githubCredentials("")
	if token == "" {
		return nil, fmt.Errorf("sign in to GitHub first")
	}
	// One page of 100 is far more than a writer needs and keeps this to a single
	// request, so there's deliberately no pagination. No "affiliation" filter
	// either: its default already includes organization repositories, and naming
	// it explicitly would silently drop them.
	data, status, err := githubAPI("GET",
		"https://api.github.com/user/repos?per_page=100&sort=updated", token, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		// The stored token was revoked on github.com. Clear it, so the next screen
		// offers a fresh sign-in instead of failing this way forever.
		eraseCredentials("")
		return nil, fmt.Errorf("your GitHub sign-in has expired — please sign in again")
	}
	if status != http.StatusOK {
		return nil, githubStatusError(data, status, "listing your repositories")
	}
	var raw []struct {
		Name      string `json:"name"`
		FullName  string `json:"full_name"`
		Private   bool   `json:"private"`
		CloneURL  string `json:"clone_url"`
		UpdatedAt string `json:"updated_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unexpected response from GitHub")
	}
	repos := make([]GitHubRepo, 0, len(raw))
	for _, r := range raw {
		repos = append(repos, GitHubRepo{
			Name:      r.Name,
			FullName:  r.FullName,
			Private:   r.Private,
			CloneURL:  r.CloneURL,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return repos, nil
}

// GitCreateRepo creates a private GitHub repository via the API, wires it up as
// "origin", and pushes the current branch. Requires a signed-in GitHub account.
func (a *App) GitCreateRepo(projectPath string) (GitState, error) {
	if _, err := os.Stat(filepath.Join(projectPath, ".git")); err != nil {
		return GitState{}, fmt.Errorf("turn on version history before backing up to GitHub")
	}
	_, token := githubCredentials("")
	if token == "" {
		return GitState{}, fmt.Errorf("sign in to GitHub first")
	}
	body, _ := json.Marshal(map[string]any{
		"name":    filepath.Base(projectPath),
		"private": true,
		// Marks the repo in the "open from GitHub" picker on another computer.
		"description": "An Author's Workshop project",
	})
	data, status, err := githubAPI("POST", "https://api.github.com/user/repos", token, body)
	if err != nil {
		return GitState{}, err
	}
	if status != http.StatusCreated {
		return GitState{}, githubStatusError(data, status, "creating the repository")
	}
	var m map[string]any
	json.Unmarshal(data, &m)
	cloneURL := str(m, "clone_url")
	if cloneURL == "" {
		return GitState{}, fmt.Errorf("GitHub didn’t return a repository URL")
	}
	if _, err := a.GitSetRemote(projectPath, cloneURL); err != nil {
		return GitState{}, err
	}
	return a.GitPush(projectPath)
}

// pollForToken waits for the user to confirm a device code in their browser and
// returns the access token GitHub issues.
func pollForToken(deviceCode string, interval int) (string, error) {
	if interval < 1 {
		interval = 5
	}
	deadline := time.Now().Add(15 * time.Minute)
	netFails := 0
	for time.Now().Before(deadline) {
		// Poll before sleeping, so someone who confirms instantly isn't left
		// waiting out a full interval for no reason.
		m, err := postForm("https://github.com/login/oauth/access_token", url.Values{
			"client_id":   {githubClientID()},
			"device_code": {deviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		})
		if err != nil {
			// A blip is normal and worth riding out; being offline for good is
			// not, or the user stares at "Waiting…" for fifteen minutes.
			if netFails++; netFails >= 10 {
				return "", fmt.Errorf("couldn’t reach GitHub — check your internet connection and try again")
			}
			time.Sleep(time.Duration(interval) * time.Second)
			continue
		}
		netFails = 0
		if token := str(m, "access_token"); token != "" {
			return token, nil
		}
		switch str(m, "error") {
		case "authorization_pending":
			// keep waiting
		case "slow_down":
			interval += 5
		case "access_denied":
			return "", fmt.Errorf("sign-in was cancelled on GitHub")
		case "expired_token":
			return "", fmt.Errorf("the sign-in code expired — please try again")
		default:
			if e := str(m, "error_description"); e != "" {
				return "", fmt.Errorf("%s", e)
			}
		}
		time.Sleep(time.Duration(interval) * time.Second)
	}
	return "", fmt.Errorf("sign-in timed out — please try again")
}

// currentAccount describes whatever credential git has stored for github.com.
func currentAccount() GitHubAccount {
	login, token := githubCredentials("")
	if token == "" {
		return GitHubAccount{}
	}
	if login == credentialSentinel {
		login = "" // a working token, but no name worth showing
	}
	return GitHubAccount{SignedIn: true, Login: login}
}

// githubCredentials asks git for a stored github.com credential, returning the
// username and token (password). Empty token means "not signed in". With
// interactive prompts disabled, this never blocks — it just reports what's
// already stored in a credential helper. dir may be "" when no project is open.
func githubCredentials(dir string) (login, token string) {
	out, _ := runGitStdin(dir, "protocol=https\nhost=github.com\n\n", "credential", "fill")
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "username="); ok {
			login = v
		} else if v, ok := strings.CutPrefix(line, "password="); ok {
			token = v
		}
	}
	return login, token
}

// storeCredentials saves a github.com token into git's credential store so
// future pushes and clones authenticate silently. On macOS it makes sure a
// keychain helper is configured first, since a git install may have none.
func storeCredentials(dir, login, token string) error {
	ensureCredentialHelper(dir)
	if login == "" {
		login = credentialSentinel
	}
	in := fmt.Sprintf("protocol=https\nhost=github.com\nusername=%s\npassword=%s\n\n", login, token)
	_, err := runGitStdin(dir, in, "credential", "approve")
	return err
}

// eraseCredentials drops the stored github.com credential, so a token that
// GitHub no longer accepts doesn't leave the user stuck "signed in" to an
// account that fails every request.
func eraseCredentials(dir string) {
	in := "protocol=https\nhost=github.com\n"
	if login, _ := githubCredentials(dir); login != "" {
		in += "username=" + login + "\n"
	}
	runGitStdin(dir, in+"\n", "credential", "reject")
}

// ensureCredentialHelper configures git's macOS keychain credential helper if
// the user hasn't got one, so storeCredentials has somewhere to persist to. The
// check deliberately covers every scope rather than just --global: Xcode's
// system gitconfig already sets osxkeychain on most Macs, and writing our own
// copy over the top of it would be redundant.
func ensureCredentialHelper(dir string) {
	if goruntime.GOOS != "darwin" {
		return
	}
	if out, _ := runGit(dir, "config", "--get", "credential.helper"); strings.TrimSpace(out) == "" {
		runGit(dir, "config", "--global", "credential.helper", "osxkeychain")
	}
}

// githubAPI performs an authenticated GitHub REST call and returns the raw body
// with its status code. Every API request in this file goes through here, so the
// auth headers live in one place.
func githubAPI(method, endpoint, token string, body []byte) ([]byte, int, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, endpoint, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("couldn’t reach GitHub — check your internet connection")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// githubStatusError turns a failed API response into GitHub's own message where
// there is one, since it explains the problem better than a status code.
func githubStatusError(data []byte, status int, doing string) error {
	var m map[string]any
	json.Unmarshal(data, &m)
	if e := str(m, "message"); e != "" {
		return fmt.Errorf("GitHub: %s", e)
	}
	return fmt.Errorf("GitHub returned status %d while %s", status, doing)
}

// githubAPIUser returns the login name for a token, or "" if it can't be read.
func githubAPIUser(token string) string {
	data, status, err := githubAPI("GET", "https://api.github.com/user", token, nil)
	if err != nil || status != http.StatusOK {
		return ""
	}
	var m map[string]any
	json.Unmarshal(data, &m)
	return str(m, "login")
}

// postForm POSTs a form-encoded body and decodes GitHub's JSON response.
func postForm(endpoint string, form url.Values) (map[string]any, error) {
	req, _ := http.NewRequest("POST", endpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var m map[string]any
	data, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("unexpected response from GitHub")
	}
	return m, nil
}

func str(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func intval(m map[string]any, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}
