package detect

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectRustWorkspace(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Cargo.toml":                      "[workspace]\nmembers = [\n  \"crates/*\", # all crates\n]\nexclude = [\"crates/old\"]\n",
		"crates/core/Cargo.toml":          "[package]\nname = \"demo-core\"\nversion = \"0.1.0\"\n",
		"crates/core/src/lib.rs":          "pub fn f() {}\n",
		"crates/core/src/geom/mod.rs":     "pub mod vec;\n",
		"crates/core/src/geom/vec.rs":     "pub struct V;\n",
		"target/debug/build/x/Cargo.toml": "[package]\nname = \"ignored\"\n",
		"tools/gen/Cargo.toml":            "[package]\nname = \"not-a-member\"\n",
		"tools/gen/src/main.rs":           "fn main() {}\n",
		"crates/old/Cargo.toml":           "[package]\nname = \"excluded\"\n",
		"crates/old/src/lib.rs":           "\n",
	}
	for p, c := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Language != "Rust" {
		t.Fatalf("language = %s, want Rust", p.Language)
	}
	got := map[string]string{}
	for _, pkg := range p.Packages {
		got[pkg.AidName] = filepath.ToSlash(pkg.Dir)
	}
	want := map[string]string{"demo-core": "crates/core/src", "demo-core.geom": "crates/core/src/geom"}
	if len(got) != len(want) {
		t.Fatalf("packages = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("package %s dir = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
}
