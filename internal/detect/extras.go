package detect

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Extra is a secondary language found alongside the project's main one, such
// as Slang shaders in a Rust engine. Its generator runs over the whole
// project, before the main generator, and writes into the same .aidocs/
// (aid-gen-rust links "x.slang", "entry" call arguments to the shader entry
// points it finds there).
type Extra struct {
	Language  string // "Slang"
	Generator string // generator binary, e.g. "aid-gen-slang"
	Install   string // how to install the generator
	Evidence  string // e.g. "53 shader files"
	// GeneratorPath is empty when the generator isn't installed. Packages are
	// then known by directory only, and status leaves them out.
	GeneratorPath string
	Packages      []PackageInfo
}

// extraLang describes a secondary language squire knows how to generate.
type extraLang struct {
	language   string
	generator  string
	install    string
	extensions []string
}

var extraLangs = []extraLang{
	{
		language:   "Slang",
		generator:  "aid-gen-slang",
		install:    "cargo install --git https://github.com/dan-strohschein/AID-Docs aid-gen-slang",
		extensions: []string{".slang", ".slangh", ".hlsl", ".hlsli"},
	},
}

// skipDirs matches what aid-gen-slang skips, so detection and generation agree.
var skipDirs = map[string]bool{
	"target": true, "node_modules": true, "third_party": true, "thirdparty": true, "vendor": true,
	"external": true, "tests": true, "benches": true, "examples": true, "build": true, "out": true,
}

// GeneratorDirs are searched for generator binaries after PATH.
func GeneratorDirs() []string {
	home := os.Getenv("HOME")
	return []string{"/usr/local/bin", filepath.Join(home, "go", "bin"), filepath.Join(home, ".cargo", "bin")}
}

// LookGenerator finds a generator binary on PATH or in GeneratorDirs.
func LookGenerator(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range GeneratorDirs() {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// detectExtras scans root for secondary languages.
func detectExtras(root string) []Extra {
	var out []Extra
	for _, l := range extraLangs {
		dirs, files := scanExtensions(root, l.extensions)
		if files == 0 {
			continue
		}
		ex := Extra{
			Language:  l.language,
			Generator: l.generator,
			Install:   l.install,
			Evidence:  fmt.Sprintf("%d %s files", files, strings.ToLower(l.language)),
		}
		ex.GeneratorPath = LookGenerator(l.generator)
		if ex.GeneratorPath != "" {
			if pkgs, err := listModules(ex.GeneratorPath, root); err == nil {
				ex.Packages = pkgs
			}
		}
		if ex.Packages == nil {
			// Without the generator, only the directories are known.
			for _, d := range dirs {
				ex.Packages = append(ex.Packages, PackageInfo{Name: filepath.ToSlash(d), Dir: d})
			}
		}
		out = append(out, ex)
	}
	return out
}

// scanExtensions returns the directories (relative to root) holding files
// with one of the extensions, and the number of such files.
func scanExtensions(root string, exts []string) ([]string, int) {
	seen := map[string]bool{}
	count := 0
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		for _, e := range exts {
			if ext == e {
				count++
				rel, _ := filepath.Rel(root, filepath.Dir(path))
				seen[rel] = true
				break
			}
		}
		return nil
	})
	dirs := make([]string, 0, len(seen))
	for d := range seen {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return dirs, count
}

// listModules asks the generator how it names each module:
// `<generator> --list <root>` prints `<dir>\t<module>\t<file>.aid` lines.
func listModules(gen, root string) ([]PackageInfo, error) {
	cmd := exec.Command(gen, "--list", root)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	var pkgs []PackageInfo
	sc := bufio.NewScanner(&stdout)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "\t")
		if len(parts) != 3 {
			continue
		}
		pkgs = append(pkgs, PackageInfo{
			Name:    parts[1],
			Dir:     filepath.FromSlash(parts[0]),
			AidName: strings.TrimSuffix(parts[2], ".aid"),
		})
	}
	if pkgs == nil {
		pkgs = []PackageInfo{}
	}
	return pkgs, sc.Err()
}
