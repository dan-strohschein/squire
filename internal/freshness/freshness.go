// Package freshness tracks whether .aid files still match the source they were
// generated from. Each run of the generator records a hash of the source files
// behind each package in a state file inside .aidocs/; a package is fresh only
// when that record exists and the current source hashes to the same value.
//
// Hashing content (rather than comparing commits) means uncommitted edits, new
// untracked files, reverts, and projects without git are all seen. Anything
// that cannot be verified is reported stale, never fresh.
package freshness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dan-strohschein/squire/internal/detect"
)

// StateFile is the name of the state file inside .aidocs/.
const StateFile = ".squire-state.json"

const stateVersion = 1

// projectKey identifies the single unit of a project whose packages squire
// does not enumerate. It cannot collide with a relative directory.
const projectKey = "<project>"

// State is the persisted record of the last generation.
type State struct {
	Version int               `json:"version"`
	Units   map[string]Record `json:"units"` // keyed by Unit.Key
}

// Record describes what was last generated for one unit.
type Record struct {
	Hash string   `json:"hash"` // empty when the last generation did not succeed
	Aids []string `json:"aids"` // file names in .aidocs/ that squire generated
}

// Unit is the smallest thing whose freshness is tracked: a package directory,
// or the whole project for languages whose packages are not enumerated.
type Unit struct {
	Key  string // stable identity: slash-separated package dir, or projectKey
	Name string // display name
	Aid  string // .aid file name; empty for a whole-project unit

	root     string
	language string
}

// WholeProject reports whether the unit covers the entire project.
func (u Unit) WholeProject() bool { return u.Aid == "" }

// AidNames returns the .aid base name (no extension) of each of the project's
// packages, in order. Packages sharing a name are named after their directory,
// e.g. internal/audit/handlers → audit_handlers.
func AidNames(project *detect.Project) []string {
	count := map[string]int{}
	for _, pkg := range project.Packages {
		count[pkg.Name]++
	}
	names := make([]string, len(project.Packages))
	for i, pkg := range project.Packages {
		switch {
		case pkg.AidName != "":
			names[i] = pkg.AidName // the generator names files differently
		case count[pkg.Name] > 1:
			clean := strings.ReplaceAll(pkg.Dir, string(filepath.Separator), "_")
			for _, prefix := range []string{"internal_", "src_internal_", "src_", "pkg_"} {
				clean = strings.TrimPrefix(clean, prefix)
			}
			names[i] = clean
		default:
			names[i] = pkg.Name
		}
	}
	return names
}

// Units lists everything in the project whose freshness is tracked.
func Units(project *detect.Project) []Unit {
	if len(project.Packages) == 0 {
		switch project.Language {
		case "TypeScript", "Python", "C#":
			// Detection does not enumerate these packages.
			return []Unit{{Key: projectKey, Name: project.Module, root: project.SourceRoot, language: project.Language}}
		}
		return nil
	}
	names := AidNames(project)
	units := make([]Unit, len(project.Packages))
	for i, pkg := range project.Packages {
		units[i] = Unit{
			Key:      filepath.ToSlash(pkg.Dir),
			Name:     names[i],
			Aid:      names[i] + ".aid",
			root:     filepath.Join(project.SourceRoot, pkg.Dir),
			language: project.Language,
		}
	}
	return units
}

// Hash returns a content hash of the source files the unit is generated from.
func (u Unit) Hash() (string, error) {
	files, err := u.sourceFiles()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, path := range files {
		rel, err := filepath.Rel(u.root, path)
		if err != nil {
			return "", err
		}
		if err := hashFile(h, filepath.ToSlash(rel), path); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashFile(h io.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	content := sha256.New()
	if _, err := io.Copy(content, f); err != nil {
		return err
	}
	fmt.Fprintf(h, "%s\x00%x\n", name, content.Sum(nil))
	return nil
}

func (u Unit) sourceFiles() ([]string, error) {
	var files []string
	if !u.WholeProject() {
		// One directory is one package; subdirectories are their own units.
		entries, err := os.ReadDir(u.root)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() && isSource(u.language, e.Name()) {
				files = append(files, filepath.Join(u.root, e.Name()))
			}
		}
	} else {
		err := filepath.WalkDir(u.root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != u.root && skipDir(u.language, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if isSource(u.language, d.Name()) {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

func isSource(language, name string) bool {
	switch language {
	case "Go":
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	case "Rust":
		return strings.HasSuffix(name, ".rs")
	case "GDScript":
		return strings.HasSuffix(name, ".gd")
	case "Python":
		return strings.HasSuffix(name, ".py")
	case "C#":
		return strings.HasSuffix(name, ".cs")
	case "TypeScript":
		for _, ext := range []string{".ts", ".tsx", ".mts", ".cts"} {
			if strings.HasSuffix(name, ext) {
				return true
			}
		}
	}
	return false
}

// skipDir excludes dependencies and build output. When unsure it keeps the
// directory: hashing too much costs a regeneration, too little hides a change.
func skipDir(language, name string) bool {
	if name == ".git" || name == ".aidocs" || name == "node_modules" {
		return true
	}
	switch language {
	case "Python": // same list as aid-gen
		switch name {
		case "__pycache__", ".venv", "venv", "env", ".tox", ".nox", ".mypy_cache", ".pytest_cache", "dist", "build", "egg-info":
			return true
		}
	case "C#":
		return name == "bin" || name == "obj"
	}
	return false
}

// Load reads the state file. A missing, unreadable, or incompatible file
// yields an empty state, which makes every unit stale.
func Load(aidDir string) *State {
	empty := &State{Version: stateVersion, Units: map[string]Record{}}
	data, err := os.ReadFile(filepath.Join(aidDir, StateFile))
	if err != nil {
		return empty
	}
	var s State
	if json.Unmarshal(data, &s) != nil || s.Version != stateVersion || s.Units == nil {
		return empty
	}
	return &s
}

// Save writes the state file atomically.
func (s *State) Save(aidDir string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(aidDir, StateFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Invalidate clears every recorded hash, keeping track of which files squire
// generated. Called before generating, so an interrupted run leaves everything
// stale instead of leaving half-written files that look fresh.
func (s *State) Invalidate() {
	for key, rec := range s.Units {
		rec.Hash = ""
		s.Units[key] = rec
	}
}

// Orphan is a recorded unit that no longer exists, or whose .aid file has
// since been renamed.
type Orphan struct {
	Key  string
	Aids []string // recorded files no current unit uses
}

// Orphans finds recorded .aid files that belong to no current package.
func (s *State) Orphans(units []Unit) []Orphan {
	current := map[string]Unit{}
	used := map[string]bool{}
	for _, u := range units {
		current[u.Key] = u
		used[u.Aid] = true
	}
	var orphans []Orphan
	for key, rec := range s.Units {
		if u, ok := current[key]; ok && u.WholeProject() {
			continue // which files are obsolete is only known after generating
		}
		var aids []string
		for _, aid := range rec.Aids {
			if !used[aid] {
				aids = append(aids, aid)
			}
		}
		if _, ok := current[key]; !ok || len(aids) > 0 {
			orphans = append(orphans, Orphan{Key: key, Aids: aids})
		}
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].Key < orphans[j].Key })
	return orphans
}

// SafeAidName reports whether name, read from the state file, is a plain .aid
// file name that squire may delete from .aidocs/.
func SafeAidName(name string) bool {
	return name == filepath.Base(name) && !strings.ContainsAny(name, `/\`) &&
		strings.HasSuffix(name, ".aid") && name != "manifest.aid"
}

// Check classifies the project's packages by display name. Deleted packages
// whose .aid files remain are listed as stale, marked "(deleted)".
func Check(project *detect.Project) (stale, fresh, missing []string) {
	state := Load(project.AidDir)
	units := Units(project)
	for _, u := range units {
		rec, recorded := state.Units[u.Key]
		expected := []string{u.Aid}
		if u.WholeProject() {
			expected = rec.Aids
		}
		if !allExist(project.AidDir, expected) {
			missing = append(missing, u.Name)
			continue
		}
		hash, err := u.Hash()
		if recorded && err == nil && rec.Hash != "" && rec.Hash == hash {
			fresh = append(fresh, u.Name)
		} else {
			stale = append(stale, u.Name)
		}
	}
	for _, o := range state.Orphans(units) {
		for _, aid := range o.Aids {
			if SafeAidName(aid) && allExist(project.AidDir, []string{aid}) {
				stale = append(stale, strings.TrimSuffix(aid, ".aid")+" (deleted)")
			}
		}
	}
	return stale, fresh, missing
}

func allExist(dir string, names []string) bool {
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}
