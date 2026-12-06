package refactor

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"mach.dev/engine/langjava"
)

// MovedFile represents a single file whose path changed from OldPath to NewPath.
type MovedFile struct {
	OldPath string
	NewPath string
}

// FileUpdate holds the updated content for one workspace file whose package,
// class declaration, or import/type references were rewritten after a move/rename.
type FileUpdate struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	EditCount int    `json:"editCount"`
}

// PlanMoveFileReferences computes all cross-workspace package, import, class,
// and build-config reference updates required after moving or renaming one or
// more files (Java `.java`, Dart `.dart`, and Go package folders).
//
// `files` maps clean post-move file paths to their current file contents.
// For moved files, `files[m.NewPath]` must contain the moved file's content.
func PlanMoveFileReferences(rootDir string, files map[string]string, moves []MovedFile) []FileUpdate {
	if len(moves) == 0 || len(files) == 0 {
		return nil
	}

	// Copy working contents map so multi-move folder operations compose cleanly.
	working := make(map[string]string, len(files))
	orig := make(map[string]string, len(files))
	for p, content := range files {
		cp := filepath.Clean(p)
		working[cp] = content
		orig[cp] = content
	}
	editCounts := make(map[string]int)

	// Partition moves by language.
	var javaMoves []MovedFile
	var dartMoves []MovedFile
	goDirMoves := make(map[string]string) // oldDir -> newDir

	for _, m := range moves {
		oldClean := filepath.Clean(m.OldPath)
		newClean := filepath.Clean(m.NewPath)
		if oldClean == newClean {
			continue
		}
		ext := strings.ToLower(filepath.Ext(newClean))
		switch ext {
		case ".java":
			javaMoves = append(javaMoves, MovedFile{OldPath: oldClean, NewPath: newClean})
		case ".dart":
			dartMoves = append(dartMoves, MovedFile{OldPath: oldClean, NewPath: newClean})
		case ".go":
			oldDir := filepath.Dir(oldClean)
			newDir := filepath.Dir(newClean)
			if oldDir != newDir {
				goDirMoves[oldDir] = newDir
			}
		}
	}

	if len(javaMoves) > 0 {
		applyJavaMoveReferences(rootDir, working, editCounts, javaMoves)
	}
	if len(dartMoves) > 0 {
		applyDartMoveReferences(rootDir, working, editCounts, dartMoves)
	}
	if len(goDirMoves) > 0 {
		applyGoPackageDirMoves(rootDir, working, editCounts, goDirMoves)
	}

	var updates []FileUpdate
	for p, next := range working {
		if next != orig[p] {
			cnt := editCounts[p]
			if cnt <= 0 {
				cnt = 1
			}
			updates = append(updates, FileUpdate{
				Path:      p,
				Content:   next,
				EditCount: cnt,
			})
		}
	}
	sort.Slice(updates, func(i, j int) bool { return updates[i].Path < updates[j].Path })
	return updates
}

type javaMoveInfo struct {
	oldPath  string
	newPath  string
	oldPkg   string
	newPkg   string
	oldClass string
	newClass string
	oldFQN   string
	newFQN   string
}

func applyJavaMoveReferences(rootDir string, working map[string]string, editCounts map[string]int, moves []MovedFile) {
	movedSet := make(map[string]bool, len(moves))
	infos := make([]javaMoveInfo, 0, len(moves))

	for _, m := range moves {
		movedSet[m.NewPath] = true
		content := working[m.NewPath]
		oldPkg := langjava.ExtractPackage([]byte(content))
		if oldPkg == "" {
			oldPkg = inferJavaPackageFromPath(rootDir, m.OldPath)
		}
		newPkg := inferJavaPackageFromPath(rootDir, m.NewPath)
		if newPkg == "" && oldPkg != "" && filepath.Dir(m.OldPath) == filepath.Dir(m.NewPath) {
			newPkg = oldPkg
		}
		oldClass := strings.TrimSuffix(filepath.Base(m.OldPath), filepath.Ext(m.OldPath))
		newClass := strings.TrimSuffix(filepath.Base(m.NewPath), filepath.Ext(m.NewPath))
		oldFQN := oldClass
		if oldPkg != "" {
			oldFQN = oldPkg + "." + oldClass
		}
		newFQN := newClass
		if newPkg != "" {
			newFQN = newPkg + "." + newClass
		}
		infos = append(infos, javaMoveInfo{
			oldPath:  m.OldPath,
			newPath:  m.NewPath,
			oldPkg:   oldPkg,
			newPkg:   newPkg,
			oldClass: oldClass,
			newClass: newClass,
			oldFQN:   oldFQN,
			newFQN:   newFQN,
		})
	}

	// Collect non-moved Java classes per package so moved files can import siblings left behind.
	remainingByPkg := make(map[string][]string)
	for p, content := range working {
		if movedSet[p] || strings.ToLower(filepath.Ext(p)) != ".java" {
			continue
		}
		pkg := langjava.ExtractPackage([]byte(content))
		cls := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if pkg != "" && cls != "" {
			remainingByPkg[pkg] = append(remainingByPkg[pkg], cls)
		}
	}

	// 1. Update each moved Java file's own package, primary type name, and sibling imports.
	for _, info := range infos {
		src := working[info.newPath]
		next := src

		if info.oldPkg != info.newPkg {
			var changed bool
			next, changed = rewriteJavaPackageDecl(next, info.newPkg)
			if changed {
				editCounts[info.newPath]++
			}
			// Remove now-redundant imports from the file's new package.
			if info.newPkg != "" {
				next = removeSamePackageImports(next, info.newPkg)
			}
			// Add explicit imports for sibling classes left behind in oldPkg that this file references.
			if info.oldPkg != "" {
				for _, sib := range remainingByPkg[info.oldPkg] {
					if sib != info.oldClass && sib != info.newClass && codeContainsIdentifier(next, sib) {
						var added bool
						next, added = langjava.AddImport(next, info.oldPkg+"."+sib)
						if added {
							editCounts[info.newPath]++
						}
					}
				}
			}
		}

		if info.oldClass != info.newClass && info.oldClass != "" && info.newClass != "" {
			updated, n := replaceCodeIdentifierOutsideImports(next, info.oldClass, info.newClass)
			if n > 0 {
				next = updated
				editCounts[info.newPath] += n
			}
		}
		working[info.newPath] = next
	}

	// 2. Update every Java file and build file across the workspace for each move.
	for _, info := range infos {
		if info.oldFQN == info.newFQN {
			continue
		}
		for p, src := range working {
			ext := strings.ToLower(filepath.Ext(p))
			base := filepath.Base(p)
			if ext == ".java" {
				if p == info.newPath {
					continue
				}
				next := src
				filePkg := langjava.ExtractPackage([]byte(src))
				hadExplicitImport := false
				needsImportForNewPkg := false

				// Rewrite explicit imports: `import oldFQN;` and `import static oldFQN.*`
				if info.oldPkg != "" {
					exactOld := "import " + info.oldFQN + ";"
					if strings.Contains(next, exactOld) {
						hadExplicitImport = true
						if filePkg == info.newPkg && info.newPkg != "" {
							// Moved into this file's own package: drop now-redundant import.
							next = removeLineExact(next, exactOld)
						} else if info.newPkg != "" {
							next = strings.ReplaceAll(next, exactOld, "import "+info.newFQN+";")
						} else {
							next = removeLineExact(next, exactOld)
						}
						editCounts[p]++
					}
					staticOldPrefix := "import static " + info.oldFQN + "."
					if strings.Contains(next, staticOldPrefix) {
						hadExplicitImport = true
						if info.newPkg != "" {
							next = strings.ReplaceAll(next, staticOldPrefix, "import static "+info.newFQN+".")
							editCounts[p]++
						}
					}
				}

				// Rewrite fully-qualified references `old.pkg.OldClass` -> `new.pkg.NewClass`
				if info.oldPkg != "" && info.newPkg != "" && strings.Contains(next, info.oldFQN) {
					updated, n := replaceQualifiedNameInCode(next, info.oldFQN, info.newFQN)
					if n > 0 {
						next = updated
						editCounts[p] += n
					}
				}

				// If this file was in oldPkg (same package before move -> no explicit import!)
				// and references oldClass, add `import newFQN;` when moving to a different package.
				inOldPkg := filePkg != "" && filePkg == info.oldPkg
				if inOldPkg && info.oldPkg != info.newPkg && info.newPkg != "" && codeContainsIdentifier(next, info.oldClass) {
					needsImportForNewPkg = true
				}

				// If class was renamed (`OldClass` -> `NewClass`), update unqualified references
				// in files that imported it, lived in oldPkg, or live in newPkg.
				if info.oldClass != info.newClass && (hadExplicitImport || inOldPkg || (filePkg != "" && filePkg == info.newPkg)) {
					updated, n := replaceCodeIdentifierOutsideImports(next, info.oldClass, info.newClass)
					if n > 0 {
						next = updated
						editCounts[p] += n
					}
				}

				if needsImportForNewPkg {
					var added bool
					next, added = langjava.AddImport(next, info.newFQN)
					if added {
						editCounts[p]++
					}
				}
				working[p] = next
			} else if base == "pom.xml" || base == "build.gradle" || base == "build.gradle.kts" {
				if strings.Contains(src, info.oldFQN) {
					next := strings.ReplaceAll(src, info.oldFQN, info.newFQN)
					if next != src {
						working[p] = next
						editCounts[p]++
					}
				}
			}
		}
	}
}

func inferJavaPackageFromPath(rootDir, filePath string) string {
	slash := filepath.ToSlash(filepath.Clean(filePath))
	dir := filepath.ToSlash(filepath.Dir(slash))
	for _, marker := range []string{"/src/main/java/", "/src/test/java/", "/src/java/"} {
		if idx := strings.Index(slash, marker); idx >= 0 {
			rel := strings.TrimPrefix(dir[idx+len(marker):], "/")
			if rel == "" || rel == "." {
				return ""
			}
			return strings.ReplaceAll(rel, "/", ".")
		}
	}
	// Handle direct src/main/java/Foo.java (default package right inside source root)
	for _, rootEnd := range []string{"/src/main/java", "/src/test/java", "/src/java"} {
		if strings.HasSuffix(dir, rootEnd) {
			return ""
		}
	}
	if rootDir != "" {
		if rel, err := filepath.Rel(filepath.Clean(rootDir), filepath.Dir(filepath.Clean(filePath))); err == nil {
			rel = filepath.ToSlash(rel)
			rel = strings.TrimPrefix(rel, "src/")
			if rel != "." && rel != "" && !strings.HasPrefix(rel, "..") {
				return strings.ReplaceAll(rel, "/", ".")
			}
		}
	}
	return ""
}

func rewriteJavaPackageDecl(src, newPkg string) (string, bool) {
	normalized := strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	pkgLineIdx := -1
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "package ") && strings.HasSuffix(t, ";") {
			pkgLineIdx = i
			break
		}
		if strings.HasPrefix(t, "import ") || strings.Contains(t, "class ") || strings.Contains(t, "interface ") {
			break
		}
	}

	if newPkg == "" {
		if pkgLineIdx < 0 {
			return src, false
		}
		next := append([]string{}, lines[:pkgLineIdx]...)
		next = append(next, lines[pkgLineIdx+1:]...)
		res := strings.Join(next, "\n")
		return res, res != src
	}

	decl := "package " + newPkg + ";"
	if pkgLineIdx >= 0 {
		if strings.TrimSpace(lines[pkgLineIdx]) == decl {
			return src, false
		}
		lines[pkgLineIdx] = decl
		return strings.Join(lines, "\n"), true
	}

	// Insert package declaration at top (after leading license comment if present).
	insertAt := 0
	inBlock := false
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if inBlock {
			if strings.Contains(t, "*/") {
				inBlock = false
				insertAt = i + 1
			}
			continue
		}
		if t == "" || strings.HasPrefix(t, "//") {
			insertAt = i + 1
			continue
		}
		if strings.HasPrefix(t, "/*") {
			insertAt = i + 1
			if !strings.Contains(t, "*/") {
				inBlock = true
			}
			continue
		}
		break
	}
	next := make([]string, 0, len(lines)+2)
	next = append(next, lines[:insertAt]...)
	next = append(next, decl, "")
	next = append(next, lines[insertAt:]...)
	return strings.Join(next, "\n"), true
}

func removeSamePackageImports(src, pkg string) string {
	prefix := "import " + pkg + "."
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, prefix) && strings.HasSuffix(t, ";") {
			rest := strings.TrimSuffix(strings.TrimPrefix(t, prefix), ";")
			// Only remove direct same-package imports (not subpackage imports like pkg.sub.Foo).
			if !strings.Contains(rest, ".") {
				continue
			}
		}
		out = append(out, raw)
	}
	return strings.Join(out, "\n")
}

func removeLineExact(src, exactTrimmed string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, raw := range lines {
		if strings.TrimSpace(raw) == exactTrimmed {
			continue
		}
		out = append(out, raw)
	}
	return strings.Join(out, "\n")
}

func codeContainsIdentifier(src, ident string) bool {
	if ident == "" || !strings.Contains(src, ident) {
		return false
	}
	// Strip package/import lines before checking identifier usage in body.
	var body []string
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "package ") || strings.HasPrefix(t, "import ") {
			continue
		}
		body = append(body, line)
	}
	return len(findCodeIdentOccurrences(strings.Join(body, "\n"), ident, ident)) > 0
}

func replaceCodeIdentifierOutsideImports(src, oldIdent, newIdent string) (string, int) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	total := 0
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "package ") || strings.HasPrefix(t, "import ") {
			continue
		}
		if !strings.Contains(line, oldIdent) {
			continue
		}
		edits := findCodeIdentOccurrences(line, oldIdent, newIdent)
		if len(edits) == 0 {
			continue
		}
		updated := line
		for j := len(edits) - 1; j >= 0; j-- {
			e := edits[j]
			updated = updated[:e.StartOffset] + e.NewText + updated[e.EndOffset:]
			total++
		}
		lines[i] = updated
	}
	return strings.Join(lines, "\n"), total
}

func replaceQualifiedNameInCode(src, oldFQN, newFQN string) (string, int) {
	if oldFQN == "" || oldFQN == newFQN || !strings.Contains(src, oldFQN) {
		return src, 0
	}
	var out strings.Builder
	count := 0
	n := len(src)
	i := 0
	for i < n {
		c := src[i]
		if c == '/' && i+1 < n && src[i+1] == '/' {
			start := i
			for i < n && src[i] != '\n' {
				i++
			}
			out.WriteString(src[start:i])
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			out.WriteString(src[start:i])
			continue
		}
		if c == '"' || c == '\'' {
			start := i
			q := c
			i++
			for i < n && src[i] != q {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				i++
			}
			if i < n {
				i++
			}
			out.WriteString(src[start:i])
			continue
		}
		if strings.HasPrefix(src[i:], oldFQN) {
			beforeOK := i == 0 || (!isJavaIdentPart(src[i-1]) && src[i-1] != '.')
			afterIdx := i + len(oldFQN)
			afterOK := afterIdx == n || !isJavaIdentPart(src[afterIdx])
			if beforeOK && afterOK {
				out.WriteString(newFQN)
				i = afterIdx
				count++
				continue
			}
		}
		out.WriteByte(c)
		i++
	}
	return out.String(), count
}

// ── Dart / Flutter File Move Reference Updates ────────────────────────────────

var dartDirectiveRe = regexp.MustCompile(`(?m)^(\s*(?:import|export|part(?:\s+of)?)\s+)(['"])([^'"]+)(['"])`)

func applyDartMoveReferences(rootDir string, working map[string]string, editCounts map[string]int, moves []MovedFile) {
	// Detect Dart package name from pubspec.yaml if present.
	pkgName := ""
	pubspecPath := filepath.Join(filepath.Clean(rootDir), "pubspec.yaml")
	if raw, ok := working[pubspecPath]; ok {
		for _, line := range strings.Split(raw, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "name:") {
				pkgName = strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "name:")), `"'`)
				break
			}
		}
	}
	libRoot := filepath.Join(filepath.Clean(rootDir), "lib")

	for _, m := range moves {
		oldPkgURI := ""
		newPkgURI := ""
		if pkgName != "" {
			if rOld, err := filepath.Rel(libRoot, m.OldPath); err == nil && !strings.HasPrefix(rOld, "..") {
				oldPkgURI = "package:" + pkgName + "/" + filepath.ToSlash(rOld)
			}
			if rNew, err := filepath.Rel(libRoot, m.NewPath); err == nil && !strings.HasPrefix(rNew, "..") {
				newPkgURI = "package:" + pkgName + "/" + filepath.ToSlash(rNew)
			}
		}

		for p, src := range working {
			if strings.ToLower(filepath.Ext(p)) != ".dart" {
				continue
			}
			if p == m.NewPath {
				// Update relative imports inside the moved file itself if its directory changed.
				if filepath.Dir(m.OldPath) != filepath.Dir(m.NewPath) {
					next := dartDirectiveRe.ReplaceAllStringFunc(src, func(match string) string {
						sub := dartDirectiveRe.FindStringSubmatch(match)
						if len(sub) != 5 {
							return match
						}
						uri := sub[3]
						if strings.HasPrefix(uri, "dart:") || strings.HasPrefix(uri, "package:") {
							return match
						}
						targetAbs := filepath.Clean(filepath.Join(filepath.Dir(m.OldPath), filepath.FromSlash(uri)))
						if rel, err := filepath.Rel(filepath.Dir(m.NewPath), targetAbs); err == nil {
							newURI := filepath.ToSlash(rel)
							if newURI != uri {
								editCounts[p]++
								return sub[1] + sub[2] + newURI + sub[4]
							}
						}
						return match
					})
					working[p] = next
				}
				continue
			}

			next := dartDirectiveRe.ReplaceAllStringFunc(src, func(match string) string {
				sub := dartDirectiveRe.FindStringSubmatch(match)
				if len(sub) != 5 {
					return match
				}
				uri := sub[3]
				if oldPkgURI != "" && newPkgURI != "" && uri == oldPkgURI {
					editCounts[p]++
					return sub[1] + sub[2] + newPkgURI + sub[4]
				}
				if !strings.HasPrefix(uri, "dart:") && !strings.HasPrefix(uri, "package:") {
					targetAbs := filepath.Clean(filepath.Join(filepath.Dir(p), filepath.FromSlash(uri)))
					if targetAbs == m.OldPath {
						if rel, err := filepath.Rel(filepath.Dir(p), m.NewPath); err == nil {
							newURI := filepath.ToSlash(rel)
							if newURI != uri {
								editCounts[p]++
								return sub[1] + sub[2] + newURI + sub[4]
							}
						}
					}
				}
				return match
			})
			working[p] = next
		}
	}
}

// ── Go Package Folder Move Reference Updates ──────────────────────────────────

func applyGoPackageDirMoves(rootDir string, working map[string]string, editCounts map[string]int, dirMoves map[string]string) {
	goModPath := filepath.Join(filepath.Clean(rootDir), "go.mod")
	modPath := ""
	if raw, ok := working[goModPath]; ok {
		for _, line := range strings.Split(raw, "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "module ") {
				modPath = strings.TrimSpace(strings.TrimPrefix(t, "module "))
				break
			}
		}
	}
	if modPath == "" {
		return
	}

	for oldDir, newDir := range dirMoves {
		relOld, err1 := filepath.Rel(filepath.Clean(rootDir), oldDir)
		relNew, err2 := filepath.Rel(filepath.Clean(rootDir), newDir)
		if err1 != nil || err2 != nil || strings.HasPrefix(relOld, "..") || strings.HasPrefix(relNew, "..") {
			continue
		}
		oldImport := modPath + "/" + filepath.ToSlash(relOld)
		newImport := modPath + "/" + filepath.ToSlash(relNew)
		if oldImport == newImport {
			continue
		}
		oldQuoted := `"` + oldImport + `"`
		newQuoted := `"` + newImport + `"`
		oldPrefix := `"` + oldImport + `/`
		newPrefix := `"` + newImport + `/`

		for p, src := range working {
			if strings.ToLower(filepath.Ext(p)) != ".go" {
				continue
			}
			next := src
			if strings.Contains(next, oldQuoted) {
				next = strings.ReplaceAll(next, oldQuoted, newQuoted)
				editCounts[p]++
			}
			if strings.Contains(next, oldPrefix) {
				next = strings.ReplaceAll(next, oldPrefix, newPrefix)
				editCounts[p]++
			}
			working[p] = next
		}
	}
}

// AdaptCopiedJavaFile updates a copied `.java` file's own `package` declaration,
// primary class/interface/record/enum name (and constructors), and sibling
// imports to match dstPath without modifying any other files in the workspace.
func AdaptCopiedJavaFile(rootDir, srcPath, dstPath, content string, siblingClassesInOldPkg []string) (string, int) {
	if strings.ToLower(filepath.Ext(dstPath)) != ".java" {
		return content, 0
	}
	oldPkg := langjava.ExtractPackage([]byte(content))
	if oldPkg == "" {
		oldPkg = inferJavaPackageFromPath(rootDir, srcPath)
	}
	newPkg := inferJavaPackageFromPath(rootDir, dstPath)
	if newPkg == "" && oldPkg != "" && filepath.Dir(filepath.Clean(srcPath)) == filepath.Dir(filepath.Clean(dstPath)) {
		newPkg = oldPkg
	}
	oldClass := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))
	newClass := strings.TrimSuffix(filepath.Base(dstPath), filepath.Ext(dstPath))

	next := content
	edits := 0
	if oldPkg != newPkg {
		if updated, changed := rewriteJavaPackageDecl(next, newPkg); changed {
			next = updated
			edits++
		}
		if newPkg != "" {
			cleaned := removeSamePackageImports(next, newPkg)
			if cleaned != next {
				next = cleaned
				edits++
			}
		}
		if oldPkg != "" {
			for _, sib := range siblingClassesInOldPkg {
				if sib != "" && sib != oldClass && sib != newClass && codeContainsIdentifier(next, sib) {
					if withImp, added := langjava.AddImport(next, oldPkg+"."+sib); added {
						next = withImp
						edits++
					}
				}
			}
		}
	}

	if oldClass != newClass && oldClass != "" && newClass != "" {
		if updated, n := replaceCodeIdentifierOutsideImports(next, oldClass, newClass); n > 0 {
			next = updated
			edits += n
		}
	}
	return next, edits
}
