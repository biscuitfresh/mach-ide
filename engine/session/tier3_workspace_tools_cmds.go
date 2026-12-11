package session

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mach.dev/engine/doc"
)

const (
	defaultCurrentVersion    = "1.4.0"
	defaultGithubReleaseAPI  = "https://api.github.com/repos/biscuitfresh/mach-ide/releases/latest"
	defaultGithubReleasesURL = "https://github.com/biscuitfresh/mach-ide/releases"
)

// parseSemver parses a `vX.Y.Z` or `X.Y.Z` tag into (major, minor, patch).
func parseSemver(raw string) (int, int, int, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if dash := strings.IndexAny(s, "-+"); dash >= 0 {
		s = s[:dash]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	minV, err2 := strconv.Atoi(parts[1])
	pat := 0
	var err3 error
	if len(parts) == 3 {
		pat, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || minV < 0 || pat < 0 {
		return 0, 0, 0, false
	}
	return maj, minV, pat, true
}

// isNewerSemver returns true iff candidate is strictly newer than current.
func isNewerSemver(current, candidate string) bool {
	cMaj, cMin, cPat, ok1 := parseSemver(current)
	nMaj, nMin, nPat, ok2 := parseSemver(candidate)
	if !ok1 || !ok2 {
		return false
	}
	if nMaj != cMaj {
		return nMaj > cMaj
	}
	if nMin != cMin {
		return nMin > cMin
	}
	return nPat > cPat
}

func isAllowedUpdateEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "https" && host == "api.github.com" {
		return true
	}
	if u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		return true
	}
	return false
}

func registerTier3WorkspaceToolsCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "doc.getText",
		Summary:     "Read live UTF-8 text of an open buffer (bounded) for live Markdown preview and tool inspectors",
		ParamSchema: `{"docId": "string", "maxBytes": "optional int"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				DocID    string `json:"docId"`
				MaxBytes int    `json:"maxBytes"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			maxBytes := p.MaxBytes
			if maxBytes <= 0 || maxBytes > 512<<10 {
				maxBytes = 512 << 10
			}
			s.mu.RLock()
			snap, ok := s.docs[doc.DocID(p.DocID)]
			s.mu.RUnlock()
			if !ok {
				return nil, ErrUnknownDoc
			}
			total := snap.Rope.ByteLen()
			truncated := total > maxBytes
			var content string
			if truncated {
				slice, err := snap.Rope.Slice(0, maxBytes)
				if err != nil {
					return nil, err
				}
				content = slice
			} else {
				content = snap.Rope.String()
			}
			return map[string]any{
				"docId":     snap.ID,
				"path":      snap.Path,
				"revision":  snap.Revision,
				"dirty":     snap.Dirty,
				"text":      content,
				"truncated": truncated,
			}, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "session.checkUpdate",
		Summary:     "Check GitHub Releases for a newer Mach IDE version (honors preferences.checkForUpdates)",
		ParamSchema: `{"currentVersion": "optional string", "offline": "optional bool", "endpointUrl": "optional string"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p struct {
				CurrentVersion string `json:"currentVersion"`
				Offline        bool   `json:"offline"`
				EndpointURL    string `json:"endpointUrl"`
			}
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			cur := strings.TrimSpace(p.CurrentVersion)
			if cur == "" {
				cur = defaultCurrentVersion
			}
			if strings.ContainsRune(cur, '\x00') || len(cur) > 64 {
				return nil, fmt.Errorf("%w: invalid currentVersion", ErrInvalidParams)
			}

			s.mu.RLock()
			enabled := s.prefs.CheckForUpdates
			s.mu.RUnlock()
			if !enabled {
				return map[string]any{
					"enabled":         false,
					"checked":         false,
					"currentVersion":  cur,
					"latestVersion":   cur,
					"updateAvailable": false,
					"releaseUrl":      defaultGithubReleasesURL,
				}, nil
			}
			if p.Offline {
				return map[string]any{
					"enabled":         true,
					"checked":         false,
					"currentVersion":  cur,
					"latestVersion":   cur,
					"updateAvailable": false,
					"releaseUrl":      defaultGithubReleasesURL,
				}, nil
			}

			endpoint := strings.TrimSpace(p.EndpointURL)
			if endpoint == "" {
				endpoint = defaultGithubReleaseAPI
			}
			if !isAllowedUpdateEndpoint(endpoint) {
				return nil, fmt.Errorf("%w: endpointUrl must target api.github.com or loopback", ErrInvalidParams)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("Accept", "application/vnd.github+json")
			req.Header.Set("User-Agent", "Mach-IDE/"+cur)

			resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
			if err != nil {
				return map[string]any{
					"enabled":         true,
					"checked":         false,
					"currentVersion":  cur,
					"latestVersion":   cur,
					"updateAvailable": false,
					"releaseUrl":      defaultGithubReleasesURL,
					"error":           err.Error(),
				}, nil
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return map[string]any{
					"enabled":         true,
					"checked":         false,
					"currentVersion":  cur,
					"latestVersion":   cur,
					"updateAvailable": false,
					"releaseUrl":      defaultGithubReleasesURL,
					"error":           fmt.Sprintf("HTTP %d", resp.StatusCode),
				}, nil
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
			if err != nil {
				return map[string]any{
					"enabled":         true,
					"checked":         false,
					"currentVersion":  cur,
					"latestVersion":   cur,
					"updateAvailable": false,
					"releaseUrl":      defaultGithubReleasesURL,
					"error":           err.Error(),
				}, nil
			}
			var release struct {
				TagName string `json:"tag_name"`
				HTMLURL string `json:"html_url"`
				Name    string `json:"name"`
			}
			if err := json.Unmarshal(body, &release); err != nil {
				return map[string]any{
					"enabled":         true,
					"checked":         false,
					"currentVersion":  cur,
					"latestVersion":   cur,
					"updateAvailable": false,
					"releaseUrl":      defaultGithubReleasesURL,
					"error":           "invalid release JSON",
				}, nil
			}
			latest := strings.TrimSpace(release.TagName)
			relURL := strings.TrimSpace(release.HTMLURL)
			if relURL == "" {
				relURL = defaultGithubReleasesURL
			}
			return map[string]any{
				"enabled":         true,
				"checked":         true,
				"currentVersion":  cur,
				"latestVersion":   strings.TrimPrefix(latest, "v"),
				"tagName":         latest,
				"releaseName":     strings.TrimSpace(release.Name),
				"updateAvailable": isNewerSemver(cur, latest),
				"releaseUrl":      relURL,
			}, nil
		},
	})
}
