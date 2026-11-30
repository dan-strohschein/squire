package detect

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Project holds detected project metadata.
type Project struct {
	Language     string // "Go", "Rust", "TypeScript", "Python", "C#"
	Evidence     string // what file triggered detection, e.g. "found go.mod"
	Module       string // module/package name
	SourceRoot   string // root directory of source
	AidDir       string // .aidocs/ path
	PackageCount int    // number of detected packages
	Packages     []PackageInfo
	Extras       []Extra // secondary languages (shaders), generated alongside
}

// PackageInfo describes a single package within the project.
type PackageInfo struct {
	Name     string
	Dir      string // relative path from project root
	AidName  string // unique name for the .aid file (set by generate)
}

// Detect analyzes a directory and returns project metadata.
func Detect(dir string) (*Project, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	p, err := detectPrimary(absDir, dir)
	if err != nil {
		return nil, err
	}
	p.Extras = detectExtras(absDir)
	return p, nil
}

func detectPrimary(absDir, dir string) (*Project, error) {

	// Try Go
	if p, err := detectGo(absDir); err == nil {
		return p, nil
	}

	// Try Rust (a Cargo.toml at the root)
	if p, err := detectRust(absDir); err == nil {
		return p, nil
	}

	// Try TypeScript
	if p, err := detectTypeScript(absDir); err == nil {
		return p, nil
	}

	// Try Python
	if p, err := detectPython(absDir); err == nil {
		return p, nil
	}

	// Try C#
	if p, err := detectCSharp(absDir); err == nil {
		return p, nil
	}

	return nil, fmt.Errorf("could not detect project language in %s (no go.mod, Cargo.toml, package.json, pyproject.toml, or .csproj found)", dir)
}

func detectGo(dir string) (*Project, error) {
	gomod := filepath.Join(dir, "go.mod")
	f, err := os.Open(gomod)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Extract module name from first line
	scanner := bufio.NewScanner(f)
	var module string
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			module = strings.TrimPrefix(line, "module ")
			break
		}
	}
	if module == "" {
		module = filepath.Base(dir)
	}

	// Find all Go packages
	packages := findGoPackages(dir)

	return &Project{
		Language:     "Go",
		Evidence:     "found go.mod",
		Module:       module,
		SourceRoot:   dir,
		AidDir:       filepath.Join(dir, ".aidocs"),
		PackageCount: len(packages),
		Packages:     packages,
	}, nil
}

func findGoPackages(root string) []PackageInfo {
	var packages []PackageInfo
	seen := map[string]bool{}

	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}

		// Skip hidden dirs, vendor, testdata
		name := info.Name()
		if info.IsDir() {
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}

		// Look for .go files (not test files)
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}

		dir := filepath.Dir(path)
		if seen[dir] {
			return nil
		}
		seen[dir] = true

		rel, _ := filepath.Rel(root, dir)
		if rel == "" {
			rel = "."
		}

		pkgName := filepath.Base(dir)
		packages = append(packages, PackageInfo{
			Name: pkgName,
			Dir:  rel,
		})

		return nil
	})

	return packages
}

// detectRust recognizes a Cargo crate or workspace. Each source directory of
// each crate is one AID module, matching aid-gen-rust: `src/` → <crate>,
// `src/a/b/` → <crate>/a/b, written as <crate>.a.b.aid.
func detectRust(dir string) (*Project, error) {
	if _, err := os.Stat(filepath.Join(dir, "Cargo.toml")); err != nil {
		return nil, err
	}
	var packages []PackageInfo
	addCrate := func(path string) {
		crate := cargoPackageName(filepath.Join(path, "Cargo.toml"))
		if crate == "" {
			return
		}
		src := filepath.Join(path, "src")
		seen := map[string]bool{}
		filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if fi.IsDir() {
				if strings.HasPrefix(fi.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".rs") {
				return nil
			}
			d := filepath.Dir(p)
			if seen[d] {
				return nil
			}
			seen[d] = true
			relSrc, _ := filepath.Rel(src, d)
			aidName := crate
			if relSrc != "." {
				aidName = crate + "." + strings.ReplaceAll(filepath.ToSlash(relSrc), "/", ".")
			}
			rel, _ := filepath.Rel(dir, d)
			packages = append(packages, PackageInfo{Name: filepath.Base(d), Dir: rel, AidName: aidName})
			return nil
		})
	}
	if members, excludes, ok := cargoWorkspace(filepath.Join(dir, "Cargo.toml")); ok {
		// A workspace: exactly its members (what aid-gen-rust documents).
		excluded := map[string]bool{}
		for _, pat := range excludes {
			matches, _ := filepath.Glob(filepath.Join(dir, pat))
			for _, m := range matches {
				excluded[m] = true
			}
		}
		seenCrate := map[string]bool{}
		for _, pat := range members {
			matches, _ := filepath.Glob(filepath.Join(dir, pat))
			for _, m := range matches {
				if !excluded[m] && !seenCrate[m] {
					seenCrate[m] = true
					addCrate(m)
				}
			}
		}
		if !seenCrate[dir] {
			addCrate(dir) // root package of a workspace, if any
		}
	} else {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || !info.IsDir() {
				return nil
			}
			name := info.Name()
			if path != dir && (strings.HasPrefix(name, ".") || name == "target" || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
			addCrate(path)
			return nil
		})
	}
	if len(packages) == 0 {
		return nil, fmt.Errorf("Cargo project without Rust sources")
	}
	module := cargoPackageName(filepath.Join(dir, "Cargo.toml"))
	if module == "" {
		module = filepath.Base(dir)
	}
	return &Project{
		Language:     "Rust",
		Evidence:     "found Cargo.toml",
		Module:       module,
		SourceRoot:   dir,
		AidDir:       filepath.Join(dir, ".aidocs"),
		PackageCount: len(packages),
		Packages:     packages,
	}, nil
}

// cargoWorkspace reads the `members` and `exclude` arrays of a Cargo.toml
// [workspace] table. ok is false when the file has no [workspace].
func cargoWorkspace(path string) (members, excludes []string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false
	}
	inWorkspace := false
	var current *[]string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "#"); i >= 0 && !strings.Contains(line[:i], `"`) {
			line = strings.TrimSpace(line[:i])
		}
		if current != nil {
			*current = append(*current, quotedStrings(line)...)
			if strings.Contains(line, "]") {
				current = nil
			}
			continue
		}
		if strings.HasPrefix(line, "[") {
			inWorkspace = line == "[workspace]"
			if inWorkspace {
				ok = true
			}
			continue
		}
		if !inWorkspace {
			continue
		}
		k, v, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		var target *[]string
		switch strings.TrimSpace(k) {
		case "members":
			target = &members
		case "exclude":
			target = &excludes
		default:
			continue
		}
		*target = append(*target, quotedStrings(v)...)
		if !strings.Contains(v, "]") {
			current = target
		}
	}
	return members, excludes, ok
}

func quotedStrings(s string) []string {
	var out []string
	for {
		i := strings.IndexAny(s, `"'`)
		if i < 0 {
			return out
		}
		q := s[i]
		j := strings.IndexByte(s[i+1:], q)
		if j < 0 {
			return out
		}
		out = append(out, s[i+1:i+1+j])
		s = s[i+2+j:]
	}
}

// cargoPackageName returns `name` from a Cargo.toml's [package] table, or "".
func cargoPackageName(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	inPackage := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inPackage = line == "[package]"
			continue
		}
		if inPackage && strings.HasPrefix(line, "name") {
			if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "name" {
				return strings.Trim(strings.TrimSpace(v), `"'`)
			}
		}
	}
	return ""
}

func detectTypeScript(dir string) (*Project, error) {
	pkg := filepath.Join(dir, "package.json")
	tsconfig := filepath.Join(dir, "tsconfig.json")

	if _, err := os.Stat(pkg); err != nil {
		return nil, err
	}
	if _, err := os.Stat(tsconfig); err != nil {
		return nil, err
	}

	return &Project{
		Language:   "TypeScript",
		Evidence:   "found package.json + tsconfig.json",
		Module:     filepath.Base(dir),
		SourceRoot: dir,
		AidDir:     filepath.Join(dir, ".aidocs"),
	}, nil
}

func detectPython(dir string) (*Project, error) {
	for _, marker := range []string{"pyproject.toml", "setup.py", "setup.cfg"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return &Project{
				Language:   "Python",
				Evidence:   "found " + marker,
				Module:     filepath.Base(dir),
				SourceRoot: dir,
				AidDir:     filepath.Join(dir, ".aidocs"),
			}, nil
		}
	}
	return nil, fmt.Errorf("no Python project markers found")
}

func detectCSharp(dir string) (*Project, error) {
	// Look for .csproj or .sln
	var found string
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if strings.HasSuffix(info.Name(), ".csproj") || strings.HasSuffix(info.Name(), ".sln") {
			found = info.Name()
			return filepath.SkipAll
		}
		return nil
	})
	if found == "" {
		return nil, fmt.Errorf("no C# project markers found")
	}

	return &Project{
		Language:   "C#",
		Evidence:   "found " + found,
		Module:     filepath.Base(dir),
		SourceRoot: dir,
		AidDir:     filepath.Join(dir, ".aidocs"),
	}, nil
}

// FindAidocs walks up from dir looking for .aidocs/.
func FindAidocs(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for d := abs; ; d = filepath.Dir(d) {
		candidate := filepath.Join(d, ".aidocs")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
	}
	return ""
}
