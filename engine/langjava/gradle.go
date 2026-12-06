package langjava

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// GradleDependency describes one declared dependency in build.gradle(.kts).
type GradleDependency struct {
	Configuration string `json:"configuration"` // e.g. "implementation", "testImplementation"
	Notation      string `json:"notation"`      // e.g. "org.junit.jupiter:junit-jupiter:5.11.3"
}

// GradleTask describes one runnable Gradle task (lifecycle, application, Spring Boot, or custom).
type GradleTask struct {
	Name        string `json:"name"`
	Group       string `json:"group"` // "build" | "verification" | "application" | "custom"
	Description string `json:"description"`
}

// GradleProject summarizes parsed Gradle workspace metadata & runnable tasks.
type GradleProject struct {
	RootDir      string             `json:"rootDir"`
	BuildFile    string             `json:"buildFile,omitempty"`
	SettingsFile string             `json:"settingsFile,omitempty"`
	RootName     string             `json:"rootName,omitempty"`
	JavaVersion  string             `json:"javaVersion,omitempty"`
	MainClass    string             `json:"mainClass,omitempty"`
	WrapperFound bool               `json:"wrapperFound"`
	Plugins      []string           `json:"plugins,omitempty"`
	Subprojects  []string           `json:"subprojects,omitempty"`
	Dependencies []GradleDependency `json:"dependencies,omitempty"`
	Tasks        []GradleTask       `json:"tasks"`
}

var (
	gradlePluginRe       = regexp.MustCompile(`id\s*\(?\s*["']([A-Za-z0-9._\-]+)["']\s*\)?`)
	gradleMainClassRe    = regexp.MustCompile(`mainClass(?:\.set)?\s*(?:=|\()\s*["']([A-Za-z0-9_.$]+)["']`)
	gradleDepRe          = regexp.MustCompile(`^\s*(implementation|api|compileOnly|runtimeOnly|testImplementation|testRuntimeOnly|annotationProcessor)\s*\(?\s*["']([^"']+)["']`)
	gradleRegisterTaskRe = regexp.MustCompile(`tasks\.register(?:<[^>]+>)?\s*\(\s*["']([A-Za-z0-9_\-:]+)["']`)
	gradleGroovyTaskRe   = regexp.MustCompile(`^\s*task\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
	gradleRootNameRe     = regexp.MustCompile(`rootProject\.name\s*=\s*["']([^"']+)["']`)
	gradleIncludeArgRe   = regexp.MustCompile(`["']([^"']+)["']`)
)

// InspectGradleProject parses settings.gradle(.kts) and build.gradle(.kts) in
// rootDir (pure Go, zero JVM startup delay) to list plugins, subprojects,
// dependencies, mainClass, and runnable Gradle tasks.
func InspectGradleProject(rootDir string, readFile func(string) ([]byte, error)) GradleProject {
	cleanRoot := filepath.Clean(rootDir)
	proj := GradleProject{
		RootDir:  cleanRoot,
		RootName: filepath.Base(cleanRoot),
	}

	if readFile == nil {
		readFile = os.ReadFile
	}

	wrapperName := "gradlew"
	if runtime.GOOS == "windows" {
		wrapperName = "gradlew.bat"
	}
	if _, err := os.Stat(filepath.Join(cleanRoot, wrapperName)); err == nil {
		proj.WrapperFound = true
	}

	for _, name := range []string{"settings.gradle.kts", "settings.gradle"} {
		p := filepath.Join(cleanRoot, name)
		if data, err := readFile(p); err == nil {
			proj.SettingsFile = p
			parseGradleSettings(string(data), &proj)
			break
		}
	}

	var customTasks []GradleTask
	for _, name := range []string{"build.gradle.kts", "build.gradle"} {
		p := filepath.Join(cleanRoot, name)
		if data, err := readFile(p); err == nil {
			proj.BuildFile = p
			customTasks = parseGradleBuildFile(string(data), &proj)
			break
		}
	}

	proj.Tasks = synthesizeGradleTasks(proj, customTasks)
	return proj
}

func parseGradleSettings(src string, proj *GradleProject) {
	seenSub := make(map[string]bool)
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "//") {
			continue
		}
		if m := gradleRootNameRe.FindStringSubmatch(line); len(m) == 2 {
			proj.RootName = m[1]
		}
		if strings.HasPrefix(line, "include(") || strings.HasPrefix(line, "include ") {
			for _, m := range gradleIncludeArgRe.FindAllStringSubmatch(line, -1) {
				if len(m) == 2 {
					sub := strings.TrimSpace(m[1])
					if sub != "" && !strings.HasPrefix(sub, ":") {
						sub = ":" + sub
					}
					if sub != "" && !seenSub[sub] {
						seenSub[sub] = true
						proj.Subprojects = append(proj.Subprojects, sub)
					}
				}
			}
		}
	}
	sort.Strings(proj.Subprojects)
}

func parseGradleBuildFile(src string, proj *GradleProject) []GradleTask {
	seenPlugin := make(map[string]bool)
	addPlugin := func(id string) {
		if id != "" && !seenPlugin[id] {
			seenPlugin[id] = true
			proj.Plugins = append(proj.Plugins, id)
		}
	}

	var customTasks []GradleTask
	seenTask := make(map[string]bool)

	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		for _, m := range gradlePluginRe.FindAllStringSubmatch(line, -1) {
			addPlugin(m[1])
		}
		switch line {
		case "java", "java-library", "application":
			addPlugin(line)
		}
		if idx := strings.Index(line, "JavaLanguageVersion.of("); idx >= 0 {
			rest := line[idx+len("JavaLanguageVersion.of("):]
			if end := strings.IndexByte(rest, ')'); end > 0 {
				proj.JavaVersion = strings.Trim(strings.TrimSpace(rest[:end]), `"'`)
			}
		} else if strings.HasPrefix(line, "sourceCompatibility") {
			if eq := strings.IndexByte(line, '='); eq >= 0 {
				v := strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`)
				v = strings.TrimPrefix(v, "JavaVersion.VERSION_")
				v = strings.ReplaceAll(v, "_", ".")
				if v != "" {
					proj.JavaVersion = v
				}
			}
		}
		if m := gradleMainClassRe.FindStringSubmatch(line); len(m) == 2 {
			proj.MainClass = m[1]
		}
		if m := gradleDepRe.FindStringSubmatch(line); len(m) == 3 {
			proj.Dependencies = append(proj.Dependencies, GradleDependency{
				Configuration: m[1],
				Notation:      m[2],
			})
		}
		if m := gradleRegisterTaskRe.FindStringSubmatch(line); len(m) == 2 {
			if !seenTask[m[1]] {
				seenTask[m[1]] = true
				customTasks = append(customTasks, GradleTask{
					Name:        m[1],
					Group:       "custom",
					Description: "Custom Gradle task registered in build script",
				})
			}
		} else if m := gradleGroovyTaskRe.FindStringSubmatch(line); len(m) == 2 {
			if !seenTask[m[1]] {
				seenTask[m[1]] = true
				customTasks = append(customTasks, GradleTask{
					Name:        m[1],
					Group:       "custom",
					Description: "Custom Gradle task declared in build script",
				})
			}
		}
	}
	return customTasks
}

func synthesizeGradleTasks(proj GradleProject, custom []GradleTask) []GradleTask {
	hasPlugin := func(id string) bool {
		for _, p := range proj.Plugins {
			if p == id {
				return true
			}
		}
		return false
	}

	tasks := []GradleTask{
		{Name: "build", Group: "build", Description: "Assemble and test the Gradle project"},
		{Name: "test", Group: "verification", Description: "Run unit tests with JUnit"},
		{Name: "check", Group: "verification", Description: "Run all verification checks"},
		{Name: "clean", Group: "build", Description: "Delete the build directory"},
		{Name: "jar", Group: "build", Description: "Assemble a JAR archive containing main classes"},
	}
	if hasPlugin("application") || proj.MainClass != "" {
		tasks = append([]GradleTask{
			{Name: "run", Group: "application", Description: "Run this project as a JVM application"},
		}, tasks...)
	}
	if hasPlugin("org.springframework.boot") {
		tasks = append([]GradleTask{
			{Name: "bootRun", Group: "application", Description: "Run Spring Boot application"},
			{Name: "bootJar", Group: "build", Description: "Build executable Spring Boot fat JAR"},
		}, tasks...)
	}
	for _, sub := range proj.Subprojects {
		tasks = append(tasks,
			GradleTask{Name: sub + ":build", Group: "build", Description: "Build subproject " + sub},
			GradleTask{Name: sub + ":test", Group: "verification", Description: "Run tests in subproject " + sub},
		)
	}
	tasks = append(tasks, custom...)
	return tasks
}

// ResolveGradleBinary prefers `./gradlew` (or `gradlew.bat` on Windows) inside
// workDir before falling back to system `gradle`.
func ResolveGradleBinary(workDir string, tc ToolchainInfo) (bin string, isWrapper bool) {
	wrapperName := "gradlew"
	if runtime.GOOS == "windows" {
		wrapperName = "gradlew.bat"
	}
	candidate := filepath.Join(workDir, wrapperName)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate, true
	}
	if tc.GradlePath != "" {
		if resolved := ResolveGradleExecutable(tc.GradlePath); resolved != "" {
			return resolved, false
		}
		return tc.GradlePath, false
	}
	if p, err := exec.LookPath("gradle"); err == nil {
		return p, false
	}
	if _, managed := FindManagedTool("gradle"); managed != "" {
		return managed, false
	}
	return "gradle", false
}

// RunGradleTask runs a named Gradle task (e.g. "build", "test", "run", ":app:test")
// preferring the project Gradle Wrapper (`./gradlew`) when present.
func RunGradleTask(ctx context.Context, workDir, task string, extraArgs []string, tc ToolchainInfo) RunResult {
	cleanTask := strings.TrimSpace(task)
	if cleanTask == "" {
		cleanTask = "build"
	}
	if strings.ContainsRune(cleanTask, '\x00') || strings.HasPrefix(cleanTask, "-") {
		return RunResult{
			WorkingDir: workDir,
			Passed:     false,
			ExitCode:   -1,
			Error:      fmt.Sprintf("invalid gradle task name %q", cleanTask),
		}
	}

	bin, isWrapper := ResolveGradleBinary(workDir, tc)
	args := append([]string{cleanTask}, extraArgs...)
	cmdLine := append([]string{bin}, args...)

	if !isWrapper {
		if _, err := exec.LookPath(bin); err != nil {
			if _, statErr := os.Stat(bin); statErr != nil {
				return RunResult{
					Command:    cmdLine,
					WorkingDir: workDir,
					Passed:     false,
					ExitCode:   -1,
					Error:      fmt.Sprintf("Gradle not found (%q missing and no ./gradlew wrapper). Open Settings (Ctrl+Alt+S) → SDKs & Build Tools to point to Gradle or click Download Gradle.", bin),
				}
			}
		}
	}

	start := time.Now()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = workDir
	cmd.Env = buildJavaProcessEnv(tc)
	out, runErr := cmd.CombinedOutput()
	dur := time.Since(start).Milliseconds()

	exitCode := 0
	errMsg := ""
	if runErr != nil {
		errMsg = runErr.Error()
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	outputStr := string(out)
	return RunResult{
		Command:     cmdLine,
		WorkingDir:  workDir,
		Passed:      runErr == nil,
		ExitCode:    exitCode,
		DurationMs:  dur,
		Output:      outputStr,
		Diagnostics: ParseJavacDiagnostics(outputStr),
		Error:       errMsg,
	}
}
