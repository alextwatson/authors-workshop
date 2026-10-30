package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// In-app GitHub sign-in via the OAuth device flow — the same mechanism the gh
// CLI uses, and the one GitHub provides for native apps that can hold no client
// secret and run no server. The writer never types a password into the app: they
// confirm a short code in their browser, and GitHub hands us a token.
//
// Storing the token is left to each app (the Mac's keychain_darwin.go, the
// iPhone's Keychain.swift); everything here takes it as an argument.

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

// CredentialSentinel is the username stored when GitHub's API didn't tell us the
// real login. It's a working credential, but not a name to show anyone.
const CredentialSentinel = "x-access-token"

// ErrSignInExpired means GitHub rejected the stored token (revoked on
// github.com); callers should forget it so the next screen offers a sign-in.
var ErrSignInExpired = errors.New("your GitHub sign-in has expired — please sign in again")

var httpClient = &http.Client{Timeout: 20 * time.Second}

// Login is the device-flow prompt shown to the user: enter UserCode at
// VerificationURI. DeviceCode + Interval are passed back to FinishLogin.
type Login struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	DeviceCode      string `json:"deviceCode"`
	Interval        int    `json:"interval"`
}

// Repo is one repository in the "open from GitHub" picker.
type Repo struct {
	Name      string `json:"name"`
	FullName  string `json:"fullName"`
	Private   bool   `json:"private"`
	CloneURL  string `json:"cloneUrl"`
	UpdatedAt string `json:"updatedAt"`
}

// StartLogin asks GitHub for a device + user code to begin sign-in.
func StartLogin() (Login, error) {
	if githubClientID() == "" {
		return Login{}, fmt.Errorf("GitHub sign-in isn’t set up in this build yet (missing OAuth client ID).")
	}
	m, err := postForm("https://github.com/login/device/code", url.Values{
		"client_id": {githubClientID()},
		"scope":     {"repo"},
	})
	if err != nil {
		return Login{}, err
	}
	if e := str(m, "error_description"); e != "" {
		return Login{}, fmt.Errorf("%s", e)
	}
	lg := Login{
		UserCode:        str(m, "user_code"),
		VerificationURI: str(m, "verification_uri"),
		DeviceCode:      str(m, "device_code"),
		Interval:        intval(m, "interval"),
	}
	if lg.DeviceCode == "" || lg.UserCode == "" {
		return Login{}, fmt.Errorf("GitHub didn’t return a sign-in code; please try again")
	}
	return lg, nil
}

// FinishLogin waits for the user to confirm a device code in their browser and
// returns the account's login name and the token GitHub issues. It blocks until
// GitHub responds, the code expires, or a ~15-minute safety timeout elapses, so
// call it off the UI thread.
func FinishLogin(deviceCode string, interval int) (login, token string, err error) {
	token, err = pollForToken(deviceCode, interval)
	if err != nil {
		return "", "", err
	}
	return apiUser(token), token, nil
}

// ListRepos returns the signed-in account's repositories, most recently
// updated first, for the "open from GitHub" picker.
func ListRepos(token string) ([]Repo, error) {
	if token == "" {
		return nil, fmt.Errorf("sign in to GitHub first")
	}
	// One page of 100 is far more than a writer needs and keeps this to a single
	// request, so there's deliberately no pagination. No "affiliation" filter
	// either: its default already includes organization repositories, and naming
	// it explicitly would silently drop them.
	data, status, err := api("GET",
		"https://api.github.com/user/repos?per_page=100&sort=updated", token, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, ErrSignInExpired
	}
	if status != http.StatusOK {
		return nil, statusError(data, status, "listing your repositories")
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
	repos := make([]Repo, 0, len(raw))
	for _, r := range raw {
		repos = append(repos, Repo{
			Name:      r.Name,
			FullName:  r.FullName,
			Private:   r.Private,
			CloneURL:  r.CloneURL,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return repos, nil
}

// CreateRepo creates a private GitHub repository named name and returns its
// clone URL.
func CreateRepo(token, name string) (string, error) {
	if token == "" {
		return "", fmt.Errorf("sign in to GitHub first")
	}
	body, _ := json.Marshal(map[string]any{
		"name":    name,
		"private": true,
		// Marks the repo in the "open from GitHub" picker on another computer.
		"description": "An Author's Workshop project",
	})
	data, status, err := api("POST", "https://api.github.com/user/repos", token, body)
	if err != nil {
		return "", err
	}
	if status != http.StatusCreated {
		return "", statusError(data, status, "creating the repository")
	}
	var m map[string]any
	json.Unmarshal(data, &m)
	cloneURL := str(m, "clone_url")
	if cloneURL == "" {
		return "", fmt.Errorf("GitHub didn’t return a repository URL")
	}
	return cloneURL, nil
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

// api performs an authenticated GitHub REST call and returns the raw body
// with its status code. Every API request in this file goes through here, so the
// auth headers live in one place.
func api(method, endpoint, token string, body []byte) ([]byte, int, error) {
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

// statusError turns a failed API response into GitHub's own message where
// there is one, since it explains the problem better than a status code.
func statusError(data []byte, status int, doing string) error {
	var m map[string]any
	json.Unmarshal(data, &m)
	if e := str(m, "message"); e != "" {
		return fmt.Errorf("GitHub: %s", e)
	}
	return fmt.Errorf("GitHub returned status %d while %s", status, doing)
}

// apiUser returns the login name for a token, or "" if it can't be read.
func apiUser(token string) string {
	data, status, err := api("GET", "https://api.github.com/user", token, nil)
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
