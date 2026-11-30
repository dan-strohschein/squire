package detect

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if filepath.Dir(p) == "bin" {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(c), mode); err != nil {
			t.Fatal(err)
		}
	}
}

var shaderProject = map[string]string{
	"Cargo.toml":                      "[workspace]\nmembers = [\"crates/*\"]\n",
	"crates/r/Cargo.toml":             "[package]\nname = \"demo-r\"\nversion = \"0.1.0\"\n",
	"crates/r/src/lib.rs":             "pub fn f() {}\n",
	"crates/r/shaders/a.slang":        "void a() {}\n",
	"crates/r/shaders/b.slangh":       "\n",
	"crates/r/shaders/post/c.hlsl":    "\n",
	"crates/r/tests/shaders/t.slang":  "\n", // skipped, as aid-gen-slang does
	"third_party/x/v.hlsl":            "\n", // skipped
	"target/debug/gen/s.slang":        "\n", // skipped
	"crates/r/.hidden/h.slang":        "\n", // skipped
	"crates/r/shaders/readme.md":      "\n",
	"crates/r/shaders/post/notes.txt": "\n",
}

func TestDetectExtrasWithoutGenerator(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, shaderProject)
	t.Setenv("PATH", filepath.Join(dir, "nothing"))
	t.Setenv("HOME", dir)
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Language != "Rust" || len(p.Extras) != 1 {
		t.Fatalf("language=%s extras=%v", p.Language, p.Extras)
	}
	ex := p.Extras[0]
	if ex.Language != "Slang" || ex.GeneratorPath != "" || ex.Evidence != "3 slang files" {
		t.Fatalf("extra = %+v", ex)
	}
	var dirs []string
	for _, pkg := range ex.Packages {
		dirs = append(dirs, filepath.ToSlash(pkg.Dir))
	}
	if len(dirs) != 2 || dirs[0] != "crates/r/shaders" || dirs[1] != "crates/r/shaders/post" {
		t.Fatalf("dirs = %v", dirs)
	}
}

func TestDetectExtrasAsksGeneratorForNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script generator")
	}
	dir := t.TempDir()
	files := map[string]string{}
	for k, v := range shaderProject {
		files[k] = v
	}
	// A stand-in generator: `--list <root>` prints dir, module and file.
	files["bin/aid-gen-slang"] = "#!/bin/sh\n[ \"$1\" = --list ] || exit 3\nprintf 'crates/r/shaders\\tdemo-r/shaders\\tdemo-r.shaders.aid\\ncrates/r/shaders/post\\tdemo-r/shaders/post\\tdemo-r.shaders.post.aid\\n'\n"
	writeFiles(t, dir, files)
	t.Setenv("PATH", filepath.Join(dir, "bin"))
	t.Setenv("HOME", dir)
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	ex := p.Extras[0]
	if ex.GeneratorPath != filepath.Join(dir, "bin", "aid-gen-slang") {
		t.Fatalf("generator = %q", ex.GeneratorPath)
	}
	want := []PackageInfo{
		{Name: "demo-r/shaders", Dir: filepath.FromSlash("crates/r/shaders"), AidName: "demo-r.shaders"},
		{Name: "demo-r/shaders/post", Dir: filepath.FromSlash("crates/r/shaders/post"), AidName: "demo-r.shaders.post"},
	}
	if len(ex.Packages) != len(want) {
		t.Fatalf("packages = %+v", ex.Packages)
	}
	for i := range want {
		if ex.Packages[i] != want[i] {
			t.Errorf("package %d = %+v, want %+v", i, ex.Packages[i], want[i])
		}
	}
}

func TestNoExtrasWithoutShaders(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"go.mod": "module example.com/x\n\ngo 1.22\n", "main.go": "package main\n"})
	p, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Extras) != 0 {
		t.Fatalf("extras = %+v", p.Extras)
	}
}
