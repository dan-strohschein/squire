package generate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dan-strohschein/aidkit/pkg/parser"
	"github.com/dan-strohschein/cartograph/pkg/graph"
	"github.com/dan-strohschein/cartograph/pkg/loader"
	"github.com/dan-strohschein/squire/internal/detect"
)

// Result holds the outcome of a generation run.
type Result struct {
	PackagesProcessed int
	FilesGenerated    int
	Warnings          []string
}

// GraphStats holds summary stats from the loaded graph.
type GraphStats struct {
	NodeCount int
	EdgeCount int
	CallEdges int
}

// Generate runs L1 AID generation for the given project.
func Generate(project *detect.Project) (*Result, error) {
	if err := os.MkdirAll(project.AidDir, 0755); err != nil {
		return nil, fmt.Errorf("create .aidocs/: %w", err)
	}

	// Secondary languages first: aid-gen-rust links shader-name literals to
	// the shader .aid files it finds in .aidocs/.
	before := snapshotAids(project.AidDir)
	var extraWarnings []string
	extraPkgs := 0
	for _, ex := range project.Extras {
		if ex.GeneratorPath == "" {
			extraWarnings = append(extraWarnings, fmt.Sprintf("%s (%s) skipped: %s not found. Install it with: %s", ex.Language, ex.Evidence, ex.Generator, ex.Install))
			continue
		}
		cmd := exec.Command(ex.GeneratorPath, "--output", project.AidDir, project.SourceRoot)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			extraWarnings = append(extraWarnings, fmt.Sprintf("%s generator failed: %v", ex.Language, err))
			continue
		}
		extraPkgs += len(ex.Packages)
	}

	res, err := generatePrimary(project)
	if err != nil {
		return nil, err
	}
	if len(project.Extras) > 0 {
		res.Warnings = append(extraWarnings, res.Warnings...)
		res.PackagesProcessed += extraPkgs
		res.FilesGenerated = countWritten(project.AidDir, before)
	}
	return res, nil
}

// snapshotAids records the modification time of each .aid file in dir
// (other than the manifest).
func snapshotAids(dir string) map[string]time.Time {
	snap := map[string]time.Time{}
	aids, _ := filepath.Glob(filepath.Join(dir, "*.aid"))
	for _, a := range aids {
		if filepath.Base(a) == "manifest.aid" {
			continue
		}
		if st, err := os.Stat(a); err == nil {
			snap[a] = st.ModTime()
		}
	}
	return snap
}

// countWritten counts .aid files that are new or changed since the snapshot.
func countWritten(dir string, before map[string]time.Time) int {
	n := 0
	for a, t := range snapshotAids(dir) {
		if old, ok := before[a]; !ok || !old.Equal(t) {
			n++
		}
	}
	return n
}

func generatePrimary(project *detect.Project) (*Result, error) {
	switch project.Language {
	case "Go":
		return generateGo(project)
	case "TypeScript":
		return generateExternal(project, "aid-gen-ts")
	case "Python":
		return generateExternal(project, "aid-gen")
	case "C#":
		return generateExternal(project, "aid-gen-cs")
	case "Rust":
		// --internal: private fns carry most of a Rust crate's call graph.
		return generateExternal(project, "aid-gen-rust", "--internal")
	default:
		return nil, fmt.Errorf("unsupported language: %s", project.Language)
	}
}

func generateGo(project *detect.Project) (*Result, error) {
	genPath, err := FindGenerator("go")
	if err != nil {
		return nil, fmt.Errorf("aid-gen-go not found: %w\nInstall it with: go install github.com/dan-strohschein/aid-gen-go@latest", err)
	}

	result := &Result{}

	// Detect duplicate package names and build unique file names.
	// e.g., audit/handlers → audit_handlers.aid, export/handlers → export_handlers.aid
	nameCount := map[string]int{}
	for _, pkg := range project.Packages {
		nameCount[pkg.Name]++
	}
	aidFileName := func(pkg detect.PackageInfo) string {
		if nameCount[pkg.Name] > 1 {
			// Use directory path with underscores: internal/audit/handlers → audit_handlers
			clean := strings.ReplaceAll(pkg.Dir, string(filepath.Separator), "_")
			clean = strings.TrimPrefix(clean, "internal_")
			clean = strings.TrimPrefix(clean, "src_internal_")
			clean = strings.TrimPrefix(clean, "src_")
			clean = strings.TrimPrefix(clean, "pkg_")
			return clean
		}
		return pkg.Name
	}

	// Generate each package into a temp directory, then move to final name.
	// This prevents packages with the same Go name from overwriting each other.
	tmpDir, err := os.MkdirTemp("", "squire-gen-*")
	if err != nil {
		return nil, fmt.Errorf("creating temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	for _, pkg := range project.Packages {
		pkgDir := filepath.Join(project.SourceRoot, pkg.Dir)

		// Generate into temp dir (aid-gen-go writes <pkgname>.aid)
		cmd := exec.Command(genPath, "--output", tmpDir, pkgDir)
		cmd.Stderr = os.Stderr

		if err := cmd.Run(); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("failed to generate %s: %v", pkg.Name, err))
			continue
		}

		// Move from temp to final location with unique name
		generatedPath := filepath.Join(tmpDir, pkg.Name+".aid")
		uniqueName := aidFileName(pkg)
		targetPath := filepath.Join(project.AidDir, uniqueName+".aid")

		if _, err := os.Stat(generatedPath); err == nil {
			data, readErr := os.ReadFile(generatedPath)
			if readErr == nil {
				os.WriteFile(targetPath, data, 0644)
			}
			os.Remove(generatedPath) // clean up temp
		}

		stampCodeVersion(targetPath, pkgDir)

		result.PackagesProcessed++
		result.FilesGenerated++
	}

	// Generate manifest
	if err := generateManifest(project); err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("manifest generation failed: %v", err))
	}

	// Validate all generated files
	aids, _ := filepath.Glob(filepath.Join(project.AidDir, "*.aid"))
	for _, aidPath := range aids {
		_, warnings, err := parser.ParseFile(aidPath)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("parse error in %s: %v", filepath.Base(aidPath), err))
		}
		for _, w := range warnings {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: %s", filepath.Base(aidPath), w.String()))
		}
	}

	return result, nil
}

func generateExternal(project *detect.Project, generatorName string, extraArgs ...string) (*Result, error) {
	genPath, err := FindGenerator(generatorName)
	if err != nil {
		return nil, fmt.Errorf("%s not found: %w\nInstall it with: squire install %s", generatorName, err, generatorName)
	}

	args := append(append([]string{}, extraArgs...), "--output", project.AidDir, project.SourceRoot)
	cmd := exec.Command(genPath, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	before := snapshotAids(project.AidDir)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("generator failed: %w", err)
	}

	// Count what this generator wrote, not shader modules or old files.
	n := countWritten(project.AidDir, before)
	return &Result{
		PackagesProcessed: n,
		FilesGenerated:    n,
	}, nil
}

// FindGenerator looks for a generator binary on PATH or in common locations.
func FindGenerator(language string) (string, error) {
	var names []string
	switch language {
	case "go":
		names = []string{"aid-gen-go"}
	case "typescript", "ts":
		names = []string{"aid-gen-ts"}
	case "python", "py":
		names = []string{"aid-gen"}
	case "csharp", "cs":
		names = []string{"aid-gen-cs"}
	case "rust", "rs":
		names = []string{"aid-gen-rust"}
	case "slang", "hlsl":
		names = []string{"aid-gen-slang"}
	default:
		names = []string{language}
	}

	for _, name := range names {
		if p := detect.LookGenerator(name); p != "" {
			return p, nil
		}
	}

	return "", fmt.Errorf("generator %q not found on PATH", names[0])
}

func generateManifest(project *detect.Project) error {
	manifestPath := filepath.Join(project.AidDir, "manifest.aid")

	var b strings.Builder
	b.WriteString("@manifest\n")
	b.WriteString(fmt.Sprintf("@project %s\n", filepath.Base(project.Module)))
	b.WriteString("@aid_version 0.1\n")
	b.WriteString(fmt.Sprintf("@lang %s\n", strings.ToLower(project.Language)))
	b.WriteString("\n")

	aids, _ := filepath.Glob(filepath.Join(project.AidDir, "*.aid"))
	for _, aidPath := range aids {
		base := filepath.Base(aidPath)
		if base == "manifest.aid" {
			continue
		}
		name := strings.TrimSuffix(base, ".aid")
		b.WriteString("---\n\n")
		b.WriteString(fmt.Sprintf("@package %s\n", name))
		b.WriteString(fmt.Sprintf("@aid_file %s\n", base))
		b.WriteString("@layer skeleton\n")
		b.WriteString("\n")
	}

	return os.WriteFile(manifestPath, []byte(b.String()), 0644)
}

// stampCodeVersion injects @code_version git:<hash> into an .aid file header.
func stampCodeVersion(aidPath, sourceDir string) {
	hash := getGitHash(sourceDir)
	if hash == "" {
		return
	}

	content, err := os.ReadFile(aidPath)
	if err != nil {
		return
	}

	lines := strings.Split(string(content), "\n")
	var result []string
	stamped := false

	for _, line := range lines {
		// Replace existing @code_version or inject after @aid_version
		if strings.HasPrefix(line, "@code_version ") {
			result = append(result, "@code_version git:"+hash)
			stamped = true
		} else {
			result = append(result, line)
			if !stamped && strings.HasPrefix(line, "@aid_version ") {
				result = append(result, "@code_version git:"+hash)
				stamped = true
			}
		}
	}

	// If no @aid_version found, prepend after first blank line or separator
	if !stamped {
		for i, line := range result {
			if line == "" || line == "---" {
				result = append(result[:i+1], append([]string{"@code_version git:" + hash}, result[i+1:]...)...)
				break
			}
		}
	}

	os.WriteFile(aidPath, []byte(strings.Join(result, "\n")), 0644)
}

func getGitHash(dir string) string {
	cmd := exec.Command("git", "log", "-1", "--format=%h", "--", ".")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// LoadGraphStats loads .aidocs/ into the embedded cartograph graph engine.
func LoadGraphStats(aidDir string) (*GraphStats, error) {
	g, err := loader.LoadFromDirectory(aidDir)
	if err != nil {
		return nil, err
	}

	stats := g.Stats()
	callEdges := 0
	if v, ok := stats.EdgesByKind[string(graph.EdgeCalls)]; ok {
		callEdges = v
	}

	return &GraphStats{
		NodeCount: stats.NodeCount,
		EdgeCount: stats.EdgeCount,
		CallEdges: callEdges,
	}, nil
}
