package status

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dan-strohschein/aidkit/pkg/parser"
	"github.com/dan-strohschein/squire/internal/detect"
)

// CheckStaleness compares .aid files against current git state.
// Returns lists of stale, fresh, and missing package names.
func CheckStaleness(project *detect.Project) (stale, fresh, missing []string, err error) {
	if _, err := os.Stat(project.AidDir); err != nil {
		return nil, nil, nil, err
	}

	// Build a set of existing .aid files (by basename without extension)
	aidFiles := map[string]string{} // name → code_version
	aids, _ := filepath.Glob(filepath.Join(project.AidDir, "*.aid"))
	for _, aidPath := range aids {
		base := strings.TrimSuffix(filepath.Base(aidPath), ".aid")
		if base == "manifest" {
			continue
		}

		codeVersion := ""
		af, _, parseErr := parser.ParseFile(aidPath)
		if parseErr == nil && af.Header.CodeVersion != "" {
			codeVersion = strings.TrimPrefix(af.Header.CodeVersion, "git:")
		}
		aidFiles[base] = codeVersion
	}

	// Build the same unique naming map that generate uses for duplicate package names
	nameCount := map[string]int{}
	for _, pkg := range project.Packages {
		nameCount[pkg.Name]++
	}

	// Packages of secondary languages (shaders) are named by their generator;
	// without it installed they can't be generated, so they aren't counted.
	pkgs := append([]detect.PackageInfo{}, project.Packages...)
	for _, ex := range project.Extras {
		if ex.GeneratorPath != "" {
			pkgs = append(pkgs, ex.Packages...)
		}
	}

	// For each detected package, check if an .aid file exists
	for _, pkg := range pkgs {
		// Compute the expected .aid file name (same logic as generate)
		aidName := pkg.Name
		if pkg.AidName != "" {
			aidName = pkg.AidName // set by detectors whose generator names files differently (Rust, Slang)
		} else if nameCount[pkg.Name] > 1 {
			clean := strings.ReplaceAll(pkg.Dir, string(filepath.Separator), "_")
			clean = strings.TrimPrefix(clean, "internal_")
			clean = strings.TrimPrefix(clean, "src_internal_")
			clean = strings.TrimPrefix(clean, "src_")
			clean = strings.TrimPrefix(clean, "pkg_")
			aidName = clean
		}

		codeVersion, hasAid := aidFiles[aidName]

		if !hasAid {
			missing = append(missing, aidName)
			continue
		}

		if codeVersion == "" {
			fresh = append(fresh, aidName)
			continue
		}

		pkgDir := filepath.Join(project.SourceRoot, pkg.Dir)
		gitHash := getGitHash(pkgDir)

		if gitHash == "" || gitHash == codeVersion {
			fresh = append(fresh, aidName)
		} else {
			stale = append(stale, aidName)
		}
	}

	return stale, fresh, missing, nil
}

// getGitHash returns the short git hash for the latest change in a directory.
func getGitHash(dir string) string {
	cmd := exec.Command("git", "log", "-1", "--format=%h", "--", ".")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
