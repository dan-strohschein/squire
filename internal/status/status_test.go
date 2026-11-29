package status

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dan-strohschein/squire/internal/detect"
)

// Packages that carry an AidName (Rust: <crate>.a.b) must be matched by that
// name, not by their directory name.
func TestCheckStalenessUsesAidName(t *testing.T) {
	dir := t.TempDir()
	aidDir := filepath.Join(dir, ".aidocs")
	if err := os.MkdirAll(aidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo-core", "demo-core.geom"} {
		body := "@module " + name + "\n@lang rust\n@version 0.1.0\n@aid_version 0.2\n"
		if err := os.WriteFile(filepath.Join(aidDir, name+".aid"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	project := &detect.Project{
		Language:   "Rust",
		SourceRoot: dir,
		AidDir:     aidDir,
		Packages: []detect.PackageInfo{
			{Name: "src", Dir: "crates/core/src", AidName: "demo-core"},
			{Name: "geom", Dir: "crates/core/src/geom", AidName: "demo-core.geom"},
			{Name: "tools", Dir: "crates/core/src/tools", AidName: "demo-core.tools"},
		},
	}
	stale, fresh, missing, err := CheckStaleness(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 0 || len(fresh) != 2 || len(missing) != 1 || missing[0] != "demo-core.tools" {
		t.Fatalf("stale=%v fresh=%v missing=%v; want fresh=[demo-core demo-core.geom] missing=[demo-core.tools]", stale, fresh, missing)
	}
}
