package langjava

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	DefaultGradleVersion = "8.12.1"
	DefaultMavenVersion  = "3.9.9"
	DefaultJDKVersion    = "21"
	DefaultJdtlsVersion  = "1.43.0-202412191447"
)

// InstallResult reports the outcome of a managed SDK/build-tool download & unpack.
type InstallResult struct {
	Tool       string `json:"tool"` // "gradle" | "maven" | "java"
	Version    string `json:"version"`
	HomeDir    string `json:"homeDir"`
	BinaryPath string `json:"binaryPath"`
	SourceURL  string `json:"sourceUrl,omitempty"`
	AlreadyHad bool   `json:"alreadyInstalled,omitempty"`
}

// ManagedToolsDir returns the directory where Mach stores IDE-managed SDKs and
// build tools (`$MACH_TOOLS_DIR` or `~/.mach/tools`).
func ManagedToolsDir() string {
	if custom := strings.TrimSpace(os.Getenv("MACH_TOOLS_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return filepath.Join(os.TempDir(), "mach-tools")
	}
	return filepath.Join(home, ".mach", "tools")
}

// FindManagedTool scans ManagedToolsDir() for an installed managed Gradle,
// Maven, or JDK binary and returns (homeDir, binaryPath).
func FindManagedTool(tool string) (string, string) {
	return FindManagedToolIn(ManagedToolsDir(), tool)
}

// FindManagedToolIn scans rootDir for a managed tool ("gradle" | "maven" | "java").
func FindManagedToolIn(rootDir, tool string) (string, string) {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return "", ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	// Sort descending so newest version wins if multiple are installed.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))

	for _, name := range names {
		lower := strings.ToLower(name)
		full := filepath.Join(rootDir, name)
		switch tool {
		case "gradle":
			if strings.HasPrefix(lower, "gradle-") {
				if bin := ResolveGradleExecutable(full); bin != "" {
					return full, bin
				}
			}
		case "maven":
			if strings.HasPrefix(lower, "apache-maven-") || strings.HasPrefix(lower, "maven-") {
				if bin := ResolveMavenExecutable(full); bin != "" {
					return full, bin
				}
			}
		case "java":
			if strings.HasPrefix(lower, "jdk-") || strings.Contains(lower, "temurin") || strings.Contains(lower, "openjdk") {
				if home, bin := ResolveJavaHomeAndBinary(full); bin != "" {
					return home, bin
				}
			}
		case "jdtls":
			if strings.HasPrefix(lower, "jdtls-") {
				if bin := ResolveJdtlsExecutable(full); bin != "" {
					return full, bin
				}
			}
		case "gopls", "dlv":
			if lower == "bin" {
				exe := tool
				if runtime.GOOS == "windows" {
					exe = tool + ".exe"
				}
				cand := filepath.Join(full, exe)
				if st, err := os.Stat(cand); err == nil && !st.IsDir() {
					return full, cand
				}
			}
		}
	}
	return "", ""
}

// ResolveGradleExecutable accepts either a Gradle home directory or direct binary path.
func ResolveGradleExecutable(pathOrHome string) string {
	return resolveToolBin(pathOrHome, "gradle", []string{"gradle.bat", "gradle"})
}

// ResolveMavenExecutable accepts either a Maven home directory or direct binary path.
func ResolveMavenExecutable(pathOrHome string) string {
	return resolveToolBin(pathOrHome, "mvn", []string{"mvn.cmd", "mvn.bat", "mvn"})
}

// ResolveJdtlsExecutable accepts either an Eclipse JDT.LS directory or direct binary path.
func ResolveJdtlsExecutable(pathOrHome string) string {
	return resolveToolBin(pathOrHome, "jdtls", []string{"jdtls.bat", "jdtls.py", "jdtls"})
}

// ResolveJavaHomeAndBinary accepts a JAVA_HOME directory (including macOS
// `.jdk/Contents/Home`) or a direct `java` binary path.
func ResolveJavaHomeAndBinary(pathOrHome string) (homeDir, javaBin string) {
	p := strings.TrimSpace(pathOrHome)
	if p == "" {
		return "", ""
	}
	clean := filepath.Clean(p)
	info, err := os.Stat(clean)
	if err != nil {
		return "", ""
	}
	if !info.IsDir() {
		return filepath.Dir(filepath.Dir(clean)), clean
	}
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	for _, candidateHome := range []string{
		clean,
		filepath.Join(clean, "Contents", "Home"),
	} {
		bin := filepath.Join(candidateHome, "bin", exe)
		if bi, bErr := os.Stat(bin); bErr == nil && !bi.IsDir() {
			return candidateHome, bin
		}
	}
	// Check one level deep (e.g. extracted Temurin archive wrapper directory).
	if subs, rErr := os.ReadDir(clean); rErr == nil {
		for _, sub := range subs {
			if !sub.IsDir() {
				continue
			}
			for _, candidateHome := range []string{
				filepath.Join(clean, sub.Name()),
				filepath.Join(clean, sub.Name(), "Contents", "Home"),
			} {
				bin := filepath.Join(candidateHome, "bin", exe)
				if bi, bErr := os.Stat(bin); bErr == nil && !bi.IsDir() {
					return candidateHome, bin
				}
			}
		}
	}
	return "", ""
}

func resolveToolBin(pathOrHome, unixName string, winNames []string) string {
	p := strings.TrimSpace(pathOrHome)
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	info, err := os.Stat(clean)
	if err != nil {
		return ""
	}
	if !info.IsDir() {
		return clean
	}
	names := []string{unixName}
	if runtime.GOOS == "windows" {
		names = winNames
	}
	for _, n := range names {
		cand := filepath.Join(clean, "bin", n)
		if bi, bErr := os.Stat(cand); bErr == nil && !bi.IsDir() {
			return cand
		}
	}
	// Also check one level deep (e.g. directory containing gradle-8.12.1/).
	if subs, rErr := os.ReadDir(clean); rErr == nil {
		for _, sub := range subs {
			if !sub.IsDir() {
				continue
			}
			for _, n := range names {
				cand := filepath.Join(clean, sub.Name(), "bin", n)
				if bi, bErr := os.Stat(cand); bErr == nil && !bi.IsDir() {
					return cand
				}
			}
		}
	}
	return ""
}

// InstallGradle downloads and unpacks an official Gradle distribution zip into
// destRoot (defaults to ManagedToolsDir()). Pass customURL="" to use services.gradle.org.
func InstallGradle(ctx context.Context, version, destRoot, customURL string) (InstallResult, error) {
	ver := sanitizeVersionToken(version, DefaultGradleVersion)
	if destRoot == "" {
		destRoot = ManagedToolsDir()
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return InstallResult{}, err
	}
	targetHome := filepath.Join(destRoot, "gradle-"+ver)
	if existingBin := ResolveGradleExecutable(targetHome); existingBin != "" {
		return InstallResult{
			Tool:       "gradle",
			Version:    ver,
			HomeDir:    targetHome,
			BinaryPath: existingBin,
			AlreadyHad: true,
		}, nil
	}

	dlURL := strings.TrimSpace(customURL)
	if dlURL == "" {
		dlURL = fmt.Sprintf("https://services.gradle.org/distributions/gradle-%s-bin.zip", ver)
	}
	tmpZip, err := downloadToTempFile(ctx, dlURL, "mach-gradle-*.zip")
	if err != nil {
		return InstallResult{}, fmt.Errorf("download Gradle %s: %w", ver, err)
	}
	defer os.Remove(tmpZip)

	if err := extractZipSafe(tmpZip, destRoot); err != nil {
		return InstallResult{}, fmt.Errorf("extract Gradle %s: %w", ver, err)
	}
	bin := ResolveGradleExecutable(targetHome)
	if bin == "" {
		// Fallback if archive extracted under a differently named subfolder.
		targetHome, bin = FindManagedToolIn(destRoot, "gradle")
	}
	if bin == "" {
		return InstallResult{}, fmt.Errorf("Gradle %s extracted to %s, but bin/gradle was not found", ver, destRoot)
	}
	_ = os.Chmod(bin, 0o755)
	return InstallResult{
		Tool:       "gradle",
		Version:    ver,
		HomeDir:    targetHome,
		BinaryPath: bin,
		SourceURL:  dlURL,
	}, nil
}

// InstallMaven downloads and unpacks an official Apache Maven zip into destRoot.
func InstallMaven(ctx context.Context, version, destRoot, customURL string) (InstallResult, error) {
	ver := sanitizeVersionToken(version, DefaultMavenVersion)
	if destRoot == "" {
		destRoot = ManagedToolsDir()
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return InstallResult{}, err
	}
	targetHome := filepath.Join(destRoot, "apache-maven-"+ver)
	if existingBin := ResolveMavenExecutable(targetHome); existingBin != "" {
		return InstallResult{
			Tool:       "maven",
			Version:    ver,
			HomeDir:    targetHome,
			BinaryPath: existingBin,
			AlreadyHad: true,
		}, nil
	}

	dlURL := strings.TrimSpace(customURL)
	if dlURL == "" {
		dlURL = fmt.Sprintf("https://archive.apache.org/dist/maven/maven-3/%s/binaries/apache-maven-%s-bin.zip", ver, ver)
	}
	tmpZip, err := downloadToTempFile(ctx, dlURL, "mach-maven-*.zip")
	if err != nil {
		return InstallResult{}, fmt.Errorf("download Maven %s: %w", ver, err)
	}
	defer os.Remove(tmpZip)

	if err := extractZipSafe(tmpZip, destRoot); err != nil {
		return InstallResult{}, fmt.Errorf("extract Maven %s: %w", ver, err)
	}
	bin := ResolveMavenExecutable(targetHome)
	if bin == "" {
		targetHome, bin = FindManagedToolIn(destRoot, "maven")
	}
	if bin == "" {
		return InstallResult{}, fmt.Errorf("Maven %s extracted to %s, but bin/mvn was not found", ver, destRoot)
	}
	_ = os.Chmod(bin, 0o755)
	return InstallResult{
		Tool:       "maven",
		Version:    ver,
		HomeDir:    targetHome,
		BinaryPath: bin,
		SourceURL:  dlURL,
	}, nil
}

// InstallJDK downloads and unpacks Eclipse Temurin OpenJDK (default LTS 21) into destRoot.
func InstallJDK(ctx context.Context, majorVersion, destRoot, customURL string) (InstallResult, error) {
	ver := sanitizeVersionToken(majorVersion, DefaultJDKVersion)
	if destRoot == "" {
		destRoot = ManagedToolsDir()
	}
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return InstallResult{}, err
	}
	stageDir := filepath.Join(destRoot, "jdk-"+ver)
	if existingHome, existingBin := ResolveJavaHomeAndBinary(stageDir); existingBin != "" {
		return InstallResult{
			Tool:       "java",
			Version:    ver,
			HomeDir:    existingHome,
			BinaryPath: existingBin,
			AlreadyHad: true,
		}, nil
	}

	dlURL := strings.TrimSpace(customURL)
	isZip := runtime.GOOS == "windows"
	if dlURL == "" {
		osName := runtime.GOOS
		if osName == "darwin" {
			osName = "mac"
		}
		archName := "x64"
		if runtime.GOARCH == "arm64" {
			archName = "aarch64"
		}
		dlURL = fmt.Sprintf("https://api.adoptium.net/v3/binary/latest/%s/ga/%s/%s/jdk/hotspot/normal/eclipse", ver, osName, archName)
	} else {
		isZip = strings.HasSuffix(strings.ToLower(dlURL), ".zip")
	}

	pattern := "mach-jdk-*.tar.gz"
	if isZip {
		pattern = "mach-jdk-*.zip"
	}
	tmpArc, err := downloadToTempFile(ctx, dlURL, pattern)
	if err != nil {
		return InstallResult{}, fmt.Errorf("download Temurin JDK %s: %w", ver, err)
	}
	defer os.Remove(tmpArc)

	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return InstallResult{}, err
	}
	if isZip {
		if err := extractZipSafe(tmpArc, stageDir); err != nil {
			return InstallResult{}, fmt.Errorf("extract JDK %s zip: %w", ver, err)
		}
	} else {
		if err := extractTarGzSafe(tmpArc, stageDir); err != nil {
			return InstallResult{}, fmt.Errorf("extract JDK %s tar.gz: %w", ver, err)
		}
	}

	homeDir, bin := ResolveJavaHomeAndBinary(stageDir)
	if bin == "" {
		return InstallResult{}, fmt.Errorf("JDK %s extracted to %s, but bin/java was not found", ver, stageDir)
	}
	_ = os.Chmod(bin, 0o755)
	if javac := filepath.Join(filepath.Dir(bin), "javac"); javac != "" {
		_ = os.Chmod(javac, 0o755)
	}
	return InstallResult{
		Tool:       "java",
		Version:    ver,
		HomeDir:    homeDir,
		BinaryPath: bin,
		SourceURL:  dlURL,
	}, nil
}

// InstallJdtls downloads and unpacks Eclipse JDT Language Server (`jdtls`) into destRoot.
func InstallJdtls(ctx context.Context, version, destRoot, customURL string) (InstallResult, error) {
	ver := sanitizeVersionToken(version, DefaultJdtlsVersion)
	root := strings.TrimSpace(destRoot)
	if root == "" {
		root = ManagedToolsDir()
	}
	stageDir := filepath.Join(root, "jdtls-"+ver)
	if existingBin := ResolveJdtlsExecutable(stageDir); existingBin != "" {
		return InstallResult{
			Tool:       "jdtls",
			Version:    ver,
			HomeDir:    stageDir,
			BinaryPath: existingBin,
			AlreadyHad: true,
		}, nil
	}

	dlURL := strings.TrimSpace(customURL)
	if dlURL == "" {
		milestone := ver
		if idx := strings.IndexByte(ver, '-'); idx > 0 {
			milestone = ver[:idx]
		}
		dlURL = fmt.Sprintf("https://download.eclipse.org/jdtls/milestones/%s/jdt-language-server-%s.tar.gz", milestone, ver)
	}
	isZip := strings.HasSuffix(strings.ToLower(dlURL), ".zip")
	pattern := "mach-jdtls-*.tar.gz"
	if isZip {
		pattern = "mach-jdtls-*.zip"
	}
	tmpArc, err := downloadToTempFile(ctx, dlURL, pattern)
	if err != nil {
		return InstallResult{}, fmt.Errorf("download jdtls %s: %w", ver, err)
	}
	defer os.Remove(tmpArc)

	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return InstallResult{}, err
	}
	if isZip {
		if err := extractZipSafe(tmpArc, stageDir); err != nil {
			return InstallResult{}, fmt.Errorf("extract jdtls %s zip: %w", ver, err)
		}
	} else {
		if err := extractTarGzSafe(tmpArc, stageDir); err != nil {
			return InstallResult{}, fmt.Errorf("extract jdtls %s tar.gz: %w", ver, err)
		}
	}

	bin := ResolveJdtlsExecutable(stageDir)
	if bin == "" {
		return InstallResult{}, fmt.Errorf("jdtls %s extracted to %s, but bin/jdtls was not found", ver, stageDir)
	}
	_ = os.Chmod(bin, 0o755)
	return InstallResult{
		Tool:       "jdtls",
		Version:    ver,
		HomeDir:    stageDir,
		BinaryPath: bin,
		SourceURL:  dlURL,
	}, nil
}

func sanitizeVersionToken(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' || r == '_') {
			return fallback
		}
	}
	return s
}

func downloadToTempFile(ctx context.Context, rawURL, pattern string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mach-IDE/1.0")
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	tmp, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}

func extractZipSafe(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	cleanDest := filepath.Clean(destDir)
	prefix := cleanDest + string(filepath.Separator)

	for _, f := range zr.File {
		target := filepath.Clean(filepath.Join(cleanDest, filepath.FromSlash(f.Name)))
		if target != cleanDest && !strings.HasPrefix(target, prefix) {
			return fmt.Errorf("unsafe zip entry path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := f.Mode()
		if mode == 0 {
			mode = 0o644
		}
		if strings.Contains(filepath.ToSlash(f.Name), "/bin/") {
			mode |= 0o755
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func extractTarGzSafe(arcPath, destDir string) error {
	f, err := os.Open(arcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	cleanDest := filepath.Clean(destDir)
	prefix := cleanDest + string(filepath.Separator)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		target := filepath.Clean(filepath.Join(cleanDest, filepath.FromSlash(hdr.Name)))
		if target != cleanDest && !strings.HasPrefix(target, prefix) {
			return fmt.Errorf("unsafe tar entry path %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			_ = os.Symlink(hdr.Linkname, target)
		}
	}
	return nil
}
