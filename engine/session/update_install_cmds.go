package session

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxUpdateAssetBytes = 256 << 20 // 256 MiB safety cap

// UpdateInstallStatus describes the live state of an in-app Mach IDE update.
type UpdateInstallStatus struct {
	UpdateID         string  `json:"updateId"`
	Stage            string  `json:"stage"` // "idle" | "downloading" | "verifying" | "installing" | "ready_to_restart" | "completed" | "error"
	Running          bool    `json:"running"`
	Version          string  `json:"version,omitempty"`
	AssetName        string  `json:"assetName,omitempty"`
	Strategy         string  `json:"strategy,omitempty"`
	DownloadedBytes  int64   `json:"downloadedBytes"`
	TotalBytes       int64   `json:"totalBytes"`
	ProgressPct      float64 `json:"progressPct"`
	SHA256           string  `json:"sha256,omitempty"`
	ChecksumVerified bool    `json:"checksumVerified"`
	DownloadedPath   string  `json:"downloadedPath,omitempty"`
	InstallCommand   string  `json:"installCommand,omitempty"`
	Message          string  `json:"message,omitempty"`
	NeedsRestart     bool    `json:"needsRestart"`
	Error            string  `json:"error,omitempty"`
}

type updateInstaller struct {
	mu     sync.RWMutex
	status UpdateInstallStatus
	cancel context.CancelFunc
	seq    atomic.Uint64
}

func newUpdateInstaller() *updateInstaller {
	return &updateInstaller{
		status: UpdateInstallStatus{Stage: "idle"},
	}
}

func (u *updateInstaller) Snapshot() UpdateInstallStatus {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.status
}

func (u *updateInstaller) Close() {
	u.mu.Lock()
	cancel := u.cancel
	u.cancel = nil
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (u *updateInstaller) update(fn func(*UpdateInstallStatus)) {
	u.mu.Lock()
	fn(&u.status)
	u.mu.Unlock()
}

func isValidUpdateAssetName(name string) bool {
	s := strings.TrimSpace(name)
	if s == "" || len(s) > 160 {
		return false
	}
	if strings.ContainsAny(s, `/\`) || strings.Contains(s, "..") || strings.ContainsRune(s, '\x00') {
		return false
	}
	return filepath.Base(s) == s
}

func parseSHA256Sums(content string, targetAsset string) (string, bool) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		file := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		if len(hash) != 64 {
			continue
		}
		if _, err := hex.DecodeString(hash); err != nil {
			continue
		}
		if strings.EqualFold(filepath.Base(file), targetAsset) {
			return hash, true
		}
	}
	return "", false
}

func defaultUpdateStagingDir(version string) (string, error) {
	cleanVer := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, strings.TrimSpace(version))
	if cleanVer == "" {
		cleanVer = "latest"
	}
	if dir := strings.TrimSpace(os.Getenv("MACH_CONFIG_DIR")); dir != "" {
		return filepath.Join(filepath.Clean(dir), "updates", cleanVer), nil
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".mach", "updates", cleanVer), nil
	}
	return filepath.Join(os.TempDir(), "mach-updates", cleanVer), nil
}

func newSafeUpdateHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			if !isAllowedUpdateDownloadURL(req.URL.String()) {
				return fmt.Errorf("redirect to untrusted host %q blocked", req.URL.Hostname())
			}
			return nil
		},
	}
}

func manualInstallCommandForAsset(strategy, downloadedPath string) string {
	switch strategy {
	case "deb-pkexec":
		return fmt.Sprintf("sudo apt install %q", downloadedPath)
	case "macos-app-zip":
		return fmt.Sprintf("ditto -xk %q /tmp/mach-update && cp -R /tmp/mach-update/Mach.app /Applications/", downloadedPath)
	case "macos-dmg":
		return fmt.Sprintf("open %q", downloadedPath)
	case "windows-inno-setup":
		return fmt.Sprintf(`"%s" /SP- /SILENT /CLOSEAPPLICATIONS /RESTARTAPPLICATIONS`, downloadedPath)
	default:
		return downloadedPath
	}
}

type updateInstallParams struct {
	Approved     bool   `json:"approved"`
	Version      string `json:"version"`
	AssetName    string `json:"assetName"`
	AssetURL     string `json:"assetUrl"`
	AssetSize    int64  `json:"assetSize"`
	ChecksumsURL string `json:"checksumsUrl"`
	Strategy     string `json:"strategy"`
	DownloadOnly bool   `json:"downloadOnly"`
	Wait         bool   `json:"wait"`
}

func (u *updateInstaller) runInstall(ctx context.Context, updateID string, p updateInstallParams) {
	fail := func(errMsg string) {
		u.update(func(st *UpdateInstallStatus) {
			if st.UpdateID != updateID {
				return
			}
			st.Stage = "error"
			st.Running = false
			st.Error = errMsg
			st.Message = errMsg
		})
	}

	stageDir, err := defaultUpdateStagingDir(p.Version)
	if err != nil {
		fail(fmt.Sprintf("Could not prepare staging directory: %v", err))
		return
	}
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		fail(fmt.Sprintf("Could not create update directory: %v", err))
		return
	}

	destPath := filepath.Join(stageDir, p.AssetName)
	tmpPath := destPath + ".part"
	manualCmd := manualInstallCommandForAsset(p.Strategy, destPath)

	u.update(func(st *UpdateInstallStatus) {
		if st.UpdateID != updateID {
			return
		}
		st.InstallCommand = manualCmd
		st.Message = fmt.Sprintf("Downloading %s…", p.AssetName)
	})

	// 1. Stream download to temporary file while computing SHA-256.
	client := newSafeUpdateHTTPClient(5 * time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.AssetURL, nil)
	if err != nil {
		fail(fmt.Sprintf("Invalid download URL: %v", err))
		return
	}
	req.Header.Set("User-Agent", "Mach-IDE/"+defaultCurrentVersion)

	resp, err := client.Do(req)
	if err != nil {
		fail(fmt.Sprintf("Download failed: %v", err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail(fmt.Sprintf("Download failed with HTTP %d", resp.StatusCode))
		return
	}

	totalBytes := p.AssetSize
	if resp.ContentLength > 0 {
		totalBytes = resp.ContentLength
	}
	if totalBytes > maxUpdateAssetBytes {
		fail("Update asset exceeds 256 MiB safety limit")
		return
	}

	outFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		fail(fmt.Sprintf("Could not write staging file: %v", err))
		return
	}

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxUpdateAssetBytes+1)
	buf := make([]byte, 32*1024)
	var written int64
	lastReport := time.Now()

	for {
		n, readErr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxUpdateAssetBytes {
				_ = outFile.Close()
				_ = os.Remove(tmpPath)
				fail("Update download exceeded 256 MiB safety limit")
				return
			}
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				_ = outFile.Close()
				_ = os.Remove(tmpPath)
				fail(fmt.Sprintf("Write failed: %v", wErr))
				return
			}
			_, _ = hasher.Write(buf[:n])
			if time.Since(lastReport) >= 80*time.Millisecond || readErr != nil {
				pct := 0.0
				if totalBytes > 0 {
					pct = float64(written) * 100.0 / float64(totalBytes)
					if pct > 100 {
						pct = 100
					}
				}
				wCopy := written
				tCopy := totalBytes
				u.update(func(st *UpdateInstallStatus) {
					if st.UpdateID != updateID {
						return
					}
					st.DownloadedBytes = wCopy
					st.TotalBytes = tCopy
					st.ProgressPct = pct
				})
				lastReport = time.Now()
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			_ = outFile.Close()
			_ = os.Remove(tmpPath)
			if ctx.Err() != nil {
				fail("Update download cancelled")
			} else {
				fail(fmt.Sprintf("Download interrupted: %v", readErr))
			}
			return
		}
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		fail(fmt.Sprintf("Could not finalize download: %v", err))
		return
	}
	actualHash := hex.EncodeToString(hasher.Sum(nil))

	// 2. Verify SHA-256 against SHA256SUMS.txt when available.
	u.update(func(st *UpdateInstallStatus) {
		if st.UpdateID != updateID {
			return
		}
		st.Stage = "verifying"
		st.DownloadedBytes = written
		if st.TotalBytes == 0 {
			st.TotalBytes = written
		}
		st.ProgressPct = 100
		st.SHA256 = actualHash
		st.Message = "Verifying SHA-256 checksum…"
	})

	checksumVerified := false
	if strings.TrimSpace(p.ChecksumsURL) != "" {
		csReq, csErr := http.NewRequestWithContext(ctx, http.MethodGet, p.ChecksumsURL, nil)
		if csErr != nil {
			_ = os.Remove(tmpPath)
			fail(fmt.Sprintf("Invalid checksums URL: %v", csErr))
			return
		}
		csReq.Header.Set("User-Agent", "Mach-IDE/"+defaultCurrentVersion)
		csResp, csErr := newSafeUpdateHTTPClient(20 * time.Second).Do(csReq)
		if csErr != nil {
			_ = os.Remove(tmpPath)
			fail(fmt.Sprintf("Could not download SHA256SUMS.txt: %v", csErr))
			return
		}
		csBody, readErr := io.ReadAll(io.LimitReader(csResp.Body, 512<<10))
		_ = csResp.Body.Close()
		if csResp.StatusCode != http.StatusOK || readErr != nil {
			_ = os.Remove(tmpPath)
			fail(fmt.Sprintf("Could not read SHA256SUMS.txt (HTTP %d)", csResp.StatusCode))
			return
		}
		expectedHash, found := parseSHA256Sums(string(csBody), p.AssetName)
		if !found {
			_ = os.Remove(tmpPath)
			fail(fmt.Sprintf("SHA256SUMS.txt does not contain an entry for %s", p.AssetName))
			return
		}
		if !strings.EqualFold(expectedHash, actualHash) {
			_ = os.Remove(tmpPath)
			fail(fmt.Sprintf("SHA-256 checksum mismatch for %s (expected %s, got %s) — aborted", p.AssetName, expectedHash[:12], actualHash[:12]))
			return
		}
		checksumVerified = true
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		fail(fmt.Sprintf("Could not move verified installer into place: %v", err))
		return
	}

	u.update(func(st *UpdateInstallStatus) {
		if st.UpdateID != updateID {
			return
		}
		st.ChecksumVerified = checksumVerified
		st.DownloadedPath = destPath
	})

	if p.DownloadOnly {
		u.update(func(st *UpdateInstallStatus) {
			if st.UpdateID != updateID {
				return
			}
			st.Stage = "completed"
			st.Running = false
			st.Message = fmt.Sprintf("Downloaded and verified %s (%s).", p.AssetName, destPath)
		})
		return
	}

	// 3. Hand off to OS-native installer.
	u.update(func(st *UpdateInstallStatus) {
		if st.UpdateID != updateID {
			return
		}
		st.Stage = "installing"
		st.Message = fmt.Sprintf("Launching %s installer…", p.AssetName)
	})

	stage, needsRestart, msg, installErr := launchNativeInstaller(ctx, p.Strategy, p.Version, destPath, stageDir)
	if installErr != nil {
		fail(installErr.Error())
		return
	}
	u.update(func(st *UpdateInstallStatus) {
		if st.UpdateID != updateID {
			return
		}
		st.Stage = stage
		st.Running = false
		st.NeedsRestart = needsRestart
		st.Message = msg
	})
}

func launchNativeInstaller(
	ctx context.Context,
	strategy string,
	version string,
	downloadedPath string,
	stageDir string,
) (stage string, needsRestart bool, message string, err error) {
	switch strategy {
	case "deb-pkexec":
		if runtime.GOOS != "linux" {
			return "", false, "", fmt.Errorf("deb-pkexec strategy is only supported on Linux (running on %s)", runtime.GOOS)
		}
		if pkexecBin, lookErr := exec.LookPath("pkexec"); lookErr == nil {
			var cmd *exec.Cmd
			if aptGet, aptErr := exec.LookPath("apt-get"); aptErr == nil {
				cmd = exec.CommandContext(ctx, pkexecBin, aptGet, "install", "-y", "--reinstall", downloadedPath)
			} else if dpkgBin, dpkgErr := exec.LookPath("dpkg"); dpkgErr == nil {
				cmd = exec.CommandContext(ctx, pkexecBin, dpkgBin, "-i", downloadedPath)
			}
			if cmd != nil {
				out, runErr := cmd.CombinedOutput()
				if runErr != nil {
					trimmed := strings.TrimSpace(string(out))
					if len(trimmed) > 300 {
						trimmed = trimmed[:300] + "…"
					}
					if trimmed == "" {
						trimmed = runErr.Error()
					}
					return "", false, "", fmt.Errorf("Installer did not complete (%s). You can run manually: sudo apt install %q", trimmed, downloadedPath)
				}
				return "ready_to_restart", true, fmt.Sprintf("Mach IDE v%s installed! Restart Mach IDE to launch the new version.", version), nil
			}
		}
		if xdgOpen, lookErr := exec.LookPath("xdg-open"); lookErr == nil {
			if startErr := exec.Command(xdgOpen, downloadedPath).Start(); startErr == nil {
				return "completed", false, fmt.Sprintf("Opened %s in your system installer. Restart Mach IDE once installation completes.", filepath.Base(downloadedPath)), nil
			}
		}
		return "completed", false, fmt.Sprintf("Verified package downloaded to %s. Run `sudo apt install %q` to complete installation.", downloadedPath, downloadedPath), nil

	case "macos-app-zip":
		if runtime.GOOS != "darwin" {
			return "", false, "", fmt.Errorf("macos-app-zip strategy is only supported on macOS (running on %s)", runtime.GOOS)
		}
		extractDir := filepath.Join(stageDir, "extracted")
		_ = os.RemoveAll(extractDir)
		if err := os.MkdirAll(extractDir, 0o755); err != nil {
			return "", false, "", fmt.Errorf("create extract dir: %w", err)
		}
		if out, err := exec.CommandContext(ctx, "ditto", "-xk", downloadedPath, extractDir).CombinedOutput(); err != nil {
			return "", false, "", fmt.Errorf("extract macOS bundle failed: %s", strings.TrimSpace(string(out)))
		}
		stagedApp := filepath.Join(extractDir, "Mach.app")
		if info, statErr := os.Stat(stagedApp); statErr != nil || !info.IsDir() {
			return "", false, "", errors.New("extracted macOS archive does not contain Mach.app")
		}
		targetApp := detectMacOSAppBundlePath()
		if targetApp == "" {
			_ = exec.Command("open", extractDir).Start()
			return "completed", false, fmt.Sprintf("Extracted Mach.app v%s in %s — drag it into /Applications to finish.", version, extractDir), nil
		}
		scriptPath := filepath.Join(stageDir, "apply-macos-update.sh")
		script := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
TARGET=%q
STAGED=%q
PID=%d
for _ in $(seq 1 60); do
  kill -0 "$PID" 2>/dev/null || break
  sleep 0.25
done
if [[ -w "$(dirname "$TARGET")" ]]; then
  rm -rf "$TARGET.old"
  [[ -d "$TARGET" ]] && mv "$TARGET" "$TARGET.old"
  mv "$STAGED" "$TARGET"
  rm -rf "$TARGET.old"
else
  osascript -e "do shell script \"rm -rf '$TARGET.old' && mv '$TARGET' '$TARGET.old' && mv '$STAGED' '$TARGET' && rm -rf '$TARGET.old'\" with administrator privileges"
fi
open -a "$TARGET"
`, targetApp, stagedApp, os.Getpid())
		if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
			return "", false, "", fmt.Errorf("write update helper: %w", err)
		}
		if err := exec.Command("/bin/bash", scriptPath).Start(); err != nil {
			return "", false, "", fmt.Errorf("launch update helper: %w", err)
		}
		return "ready_to_restart", true, fmt.Sprintf("Mach IDE v%s is staged! Quit Mach IDE now to swap Mach.app and relaunch automatically.", version), nil

	case "macos-dmg":
		if runtime.GOOS != "darwin" {
			return "", false, "", fmt.Errorf("macos-dmg strategy is only supported on macOS (running on %s)", runtime.GOOS)
		}
		if err := exec.Command("open", downloadedPath).Start(); err != nil {
			return "", false, "", fmt.Errorf("could not open disk image: %w", err)
		}
		return "completed", false, fmt.Sprintf("Opened Mach IDE v%s disk image — drag Mach.app to Applications to finish.", version), nil

	case "windows-inno-setup":
		if runtime.GOOS != "windows" {
			return "", false, "", fmt.Errorf("windows-inno-setup strategy is only supported on Windows (running on %s)", runtime.GOOS)
		}
		if err := exec.Command(downloadedPath, "/SP-", "/SILENT", "/CLOSEAPPLICATIONS", "/RESTARTAPPLICATIONS").Start(); err != nil {
			return "", false, "", fmt.Errorf("could not launch Windows installer: %w", err)
		}
		return "ready_to_restart", true, fmt.Sprintf("Launched Mach IDE v%s installer. Mach will close and restart automatically.", version), nil

	default:
		return "completed", false, fmt.Sprintf("Verified release asset saved to %s.", downloadedPath), nil
	}
}

func detectMacOSAppBundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	idx := strings.Index(exe, ".app/Contents/MacOS/")
	if idx < 0 {
		return ""
	}
	return exe[:idx+4]
}

func registerUpdateInstallCommands(reg *CommandRegistry) {
	reg.Register(CommandSpec{
		ID:          "session.installUpdate",
		Summary:     "Download, SHA-256 verify, and install a user-approved Mach IDE GitHub Release package",
		ParamSchema: `{"approved": "bool (must be true)", "version": "string", "assetName": "string", "assetUrl": "string", "assetSize": "optional int", "checksumsUrl": "optional string", "strategy": "optional string", "downloadOnly": "optional bool", "wait": "optional bool"}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var p updateInstallParams
			if err := decodeStrict(raw, &p); err != nil {
				return nil, err
			}
			if !p.Approved {
				return nil, fmt.Errorf("%w: explicit user approval (approved: true) is required before installing an update", ErrInvalidParams)
			}
			p.Version = strings.TrimSpace(strings.TrimPrefix(p.Version, "v"))
			if p.Version == "" || len(p.Version) > 64 || strings.ContainsRune(p.Version, '\x00') {
				return nil, fmt.Errorf("%w: valid version is required", ErrInvalidParams)
			}
			p.AssetName = strings.TrimSpace(p.AssetName)
			if !isValidUpdateAssetName(p.AssetName) {
				return nil, fmt.Errorf("%w: invalid assetName", ErrInvalidParams)
			}
			p.AssetURL = strings.TrimSpace(p.AssetURL)
			if !isAllowedUpdateDownloadURL(p.AssetURL) {
				return nil, fmt.Errorf("%w: assetUrl must target GitHub Releases or loopback", ErrInvalidParams)
			}
			p.ChecksumsURL = strings.TrimSpace(p.ChecksumsURL)
			if p.ChecksumsURL != "" && !isAllowedUpdateDownloadURL(p.ChecksumsURL) {
				return nil, fmt.Errorf("%w: checksumsUrl must target GitHub Releases or loopback", ErrInvalidParams)
			}
			if p.AssetSize < 0 || p.AssetSize > maxUpdateAssetBytes {
				return nil, fmt.Errorf("%w: assetSize out of range", ErrInvalidParams)
			}
			p.Strategy = strings.TrimSpace(p.Strategy)
			if p.Strategy == "" {
				p.Strategy = "manual"
			}
			switch p.Strategy {
			case "deb-pkexec", "macos-app-zip", "macos-dmg", "windows-inno-setup", "manual":
			default:
				return nil, fmt.Errorf("%w: unsupported install strategy %q", ErrInvalidParams, p.Strategy)
			}

			u := s.updateMgr
			u.mu.Lock()
			if u.status.Running {
				snap := u.status
				u.mu.Unlock()
				return snap, nil
			}
			ctx, cancel := context.WithCancel(context.Background())
			updateID := fmt.Sprintf("upd-%d-%d", time.Now().UnixMilli(), u.seq.Add(1))
			u.cancel = cancel
			u.status = UpdateInstallStatus{
				UpdateID:   updateID,
				Stage:      "downloading",
				Running:    true,
				Version:    p.Version,
				AssetName:  p.AssetName,
				Strategy:   p.Strategy,
				TotalBytes: p.AssetSize,
				Message:    fmt.Sprintf("Starting download of %s…", p.AssetName),
			}
			initial := u.status
			u.mu.Unlock()

			if p.Wait {
				u.runInstall(ctx, updateID, p)
				cancel()
				return u.Snapshot(), nil
			}

			go func() {
				defer cancel()
				u.runInstall(ctx, updateID, p)
			}()
			return initial, nil
		},
	})

	reg.Register(CommandSpec{
		ID:          "session.updateStatus",
		Summary:     "Poll live download, SHA-256 verification, and installation status for an in-app Mach IDE update",
		ParamSchema: `{}`,
		Run: func(s *Session, raw json.RawMessage) (any, error) {
			var empty struct{}
			if err := decodeStrict(raw, &empty); err != nil {
				return nil, err
			}
			return s.updateMgr.Snapshot(), nil
		},
	})
}
