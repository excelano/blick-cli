// Author: David M. Anderson
// Built with AI assistance (Claude, Anthropic)

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/excelano/atrest"
	"golang.org/x/oauth2"
)

func getScopes(cfg Config) []string {
	// Presence.ReadWrite backs the `presence` command (set + read status).
	s := []string{
		"User.Read",
		"Mail.ReadWrite",
		"Mail.Send",
		"People.Read",
		"Presence.ReadWrite",
		"offline_access",
	}
	if cfg.EnableTeams {
		s = append(s, "Chat.ReadWrite")
		s = append(s, "Chat.Create")
	}
	if cfg.EnableRSVP {
		s = append(s, rsvpPermission)
	} else {
		s = append(s, "Calendars.Read")
	}
	if cfg.EnableOOO {
		s = append(s, oooPermission)
	}
	return s
}

func oauthConfig(cfg Config) *oauth2.Config {
	return &oauth2.Config{
		ClientID: cfg.ClientID,
		Endpoint: oauth2.Endpoint{
			AuthURL:  fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/authorize", cfg.TenantID),
			TokenURL: fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", cfg.TenantID),
		},
		Scopes: getScopes(cfg),
	}
}

func tokenPath() string {
	return filepath.Join(configDir(), "token.json")
}

// refreshCachedToken returns the cached token, refreshed and saved again if it
// had expired. It never signs in: with no cache, or a refresh token Microsoft
// no longer accepts, it returns the error.
func refreshCachedToken(cfg Config) (*oauth2.Token, error) {
	tok, err := loadCachedToken()
	if err != nil {
		return nil, err
	}
	refreshed, err := oauthConfig(cfg).TokenSource(context.Background(), tok).Token()
	if err != nil {
		return nil, err
	}
	if refreshed.AccessToken != tok.AccessToken {
		_ = saveCachedToken(refreshed)
	}
	return refreshed, nil
}

func authenticate(cfg Config) (*oauth2.Token, error) {
	if tok, err := refreshCachedToken(cfg); err == nil {
		return tok, nil
	}

	tok, err := deviceCodeFlow(cfg)
	if err != nil {
		return nil, err
	}

	if err := saveCachedToken(tok); err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not cache token: %v\n", err)
	}

	return tok, nil
}

type deviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

func deviceCodeFlow(cfg Config) (*oauth2.Token, error) {
	deviceURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/devicecode", cfg.TenantID)
	tokenURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", cfg.TenantID)

	activeScopes := getScopes(cfg)
	scopeStr := ""
	for i, s := range activeScopes {
		if i > 0 {
			scopeStr += " "
		}
		scopeStr += s
	}

	resp, err := http.PostForm(deviceURL, url.Values{
		"client_id": {cfg.ClientID},
		"scope":     {scopeStr},
	})
	if err != nil {
		return nil, fmt.Errorf("device code request: %w", err)
	}
	defer resp.Body.Close()

	var dcResp deviceCodeResponse
	if err := json.NewDecoder(resp.Body).Decode(&dcResp); err != nil {
		return nil, fmt.Errorf("parsing device code response: %w", err)
	}

	if dcResp.DeviceCode == "" {
		return nil, fmt.Errorf("no device code returned (check client_id and tenant_id)")
	}

	fmt.Printf("\nTo sign in, open a browser and go to:\n  %s\n\nEnter code: %s\n\nWaiting for authentication...\n", dcResp.VerificationURI, dcResp.UserCode)

	interval := time.Duration(dcResp.Interval) * time.Second
	if interval == 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(dcResp.ExpiresIn) * time.Second)

	for time.Now().Before(deadline) {
		time.Sleep(interval)

		tok, err := pollToken(tokenURL, cfg.ClientID, dcResp.DeviceCode)
		if err == errPending {
			continue
		}
		if err == errSlowDown {
			interval += 5 * time.Second
			continue
		}
		if err != nil {
			return nil, err
		}

		fmt.Println("Authenticated successfully!")
		return tok, nil
	}

	return nil, fmt.Errorf("device code expired, please try again")
}

var (
	errPending  = fmt.Errorf("authorization pending")
	errSlowDown = fmt.Errorf("slow down")
)

func pollToken(tokenURL, clientID, deviceCode string) (*oauth2.Token, error) {
	resp, err := http.PostForm(tokenURL, url.Values{
		"client_id":   {clientID},
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {deviceCode},
	})
	if err != nil {
		return nil, fmt.Errorf("token poll: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		TokenType    string `json:"token_type"`
		Error        string `json:"error"`
		ErrorDesc    string `json:"error_description"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("parsing token response: %w", err)
	}

	switch result.Error {
	case "authorization_pending":
		return nil, errPending
	case "slow_down":
		return nil, errSlowDown
	case "":
		// Success
	default:
		return nil, fmt.Errorf("auth error: %s: %s", result.Error, result.ErrorDesc)
	}

	return &oauth2.Token{
		AccessToken:  result.AccessToken,
		RefreshToken: result.RefreshToken,
		TokenType:    result.TokenType,
		Expiry:       time.Now().Add(time.Duration(result.ExpiresIn) * time.Second),
	}, nil
}

// tokenSealName binds the cached OAuth token to atrest's protection. It must
// never change: doing so makes every existing token unreadable, costing every
// user a fresh sign-in.
const tokenSealName = "excelano/blick-token"

// loadCachedToken reads the token cache and opens it through openFromDisk. A
// cache this machine cannot open — sealed on another machine or by another
// user, or under a keyring that stayed locked — is reported the same as a
// missing file, so the caller's existing "no cached token, sign in" path
// handles it without a separate case: whatever obtained the token no longer
// has a use for it here anyway. The locked case says so first, since the
// user has just seen a prompt and is about to be asked to sign in instead. A
// plaintext cache, whether from a build before sealing or one that fell back
// because nothing was reachable, is opened as-is and resealed here so the next
// run finds it sealed without a fresh sign-in.
func loadCachedToken() (*oauth2.Token, error) {
	stored, err := os.ReadFile(tokenPath())
	if err != nil {
		return nil, err
	}
	plain, sealed, err := openFromDisk(tokenSealName, "cached sign-in", stored)
	if errors.Is(err, atrest.ErrLocked) {
		fmt.Fprintf(os.Stderr, "The keyring stayed locked, so blick will sign in again: %v\n", err)
		return nil, os.ErrNotExist
	}
	if errors.Is(err, atrest.ErrCannotOpen) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, fmt.Errorf("opening cached token: %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(plain, &tok); err != nil {
		return nil, err
	}
	if !sealed && atrest.Persistent() {
		// Best-effort: a failure to reseal here costs nothing, since the
		// token itself was read successfully, and the next save retries it.
		_ = saveCachedToken(&tok)
	}
	return &tok, nil
}

// saveCachedToken seals the token with sealForDisk before writing it, through a
// temp file and rename so a crash mid-write leaves the previous cache intact
// rather than a truncated one.
func saveCachedToken(tok *oauth2.Token) error {
	dir := configDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	plain, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return err
	}
	stored, err := sealForDisk(tokenSealName, plain)
	if err != nil {
		return fmt.Errorf("sealing token cache: %w", err)
	}
	path := tokenPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, stored, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
