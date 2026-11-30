package generate

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dan-strohschein/squire/internal/detect"
)

// Shader modules are generated before the main language, into the same
// .aidocs/, so aid-gen-rust can link shader-name literals to them.
func TestGenerateRunsExtrasFirst(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script generators")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	aidDir := filepath.Join(dir, ".aidocs")
	os.MkdirAll(bin, 0o755)
	// Both stand-ins take `[flags] --output <dir> <root>`.
	slang := "#!/bin/sh\nwhile [ \"$1\" != --output ]; do shift; done\nprintf '@module r/shaders\\n@lang slang\\n' > \"$2/r.shaders.aid\"\n"
	rust := "#!/bin/sh\nwhile [ \"$1\" != --output ]; do shift; done\nif [ -f \"$2/r.shaders.aid\" ]; then s=yes; else s=no; fi\nprintf \"@module r\\n@lang rust\\n// saw shaders: $s\\n\" > \"$2/r.aid\"\n"
	os.WriteFile(filepath.Join(bin, "aid-gen-slang"), []byte(slang), 0o755)
	os.WriteFile(filepath.Join(bin, "aid-gen-rust"), []byte(rust), 0o755)
	t.Setenv("PATH", bin)
	t.Setenv("HOME", dir)

	project := &detect.Project{
		Language: "Rust", SourceRoot: dir, AidDir: aidDir, PackageCount: 1,
		Packages: []detect.PackageInfo{{Name: "src", Dir: "src", AidName: "r"}},
		Extras: []detect.Extra{{
			Language: "Slang", Generator: "aid-gen-slang", GeneratorPath: filepath.Join(bin, "aid-gen-slang"),
			Packages: []detect.PackageInfo{{Name: "r/shaders", Dir: "shaders", AidName: "r.shaders"}},
		}},
	}
	res, err := Generate(project)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(aidDir, "r.aid"))
	if !strings.Contains(string(got), "saw shaders: yes") {
		t.Fatalf("rust generator ran before the shader generator:\n%s", got)
	}
	if res.FilesGenerated != 2 || res.PackagesProcessed != 2 {
		t.Fatalf("result = %+v, want 2 packages, 2 files", res)
	}

	// A missing extra generator is a warning, not an error.
	project.Extras[0].GeneratorPath = ""
	project.Extras[0].Install = "cargo install aid-gen-slang"
	res, err = Generate(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "aid-gen-slang not found") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	if res.FilesGenerated != 1 {
		t.Fatalf("files = %d, want 1 (only the rust file rewritten)", res.FilesGenerated)
	}
}
