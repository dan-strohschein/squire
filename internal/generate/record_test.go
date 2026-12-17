package generate

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dan-strohschein/squire/internal/detect"
	"github.com/dan-strohschein/squire/internal/freshness"
)

// Fake generators: each .aid file contains the source it was generated from.
// Like the real ones, they exit 0 after skipping source they cannot parse
// (here: source containing SYNTAXERROR).
const fakeGo = `#!/bin/sh
# aid-gen-go --output <out> <pkgdir>
src=$(cat "$3"/*.go)
case "$src" in *SYNTAXERROR*) exit 0;; esac
{ echo "@module x"; echo "@aid_version 0.1"; echo; echo "$src" | sed 's,^,// ,'; } > "$2/$(basename "$3").aid"
`

const fakePython = `#!/bin/sh
# aid-gen --output <out> <root>
for f in "$3"/*.py; do
  grep -q SYNTAXERROR "$f" && continue
  { echo "@module x"; echo "@aid_version 0.1"; echo; echo "@source_file $f"; sed 's,^,// ,' "$f"; } > "$2/$(basename "$f" .py).aid"
done
exit 0
`

type fixture struct {
	t   *testing.T
	dir string
}

func newFixture(t *testing.T, files map[string]string) *fixture {
	t.Helper()
	bin := t.TempDir()
	for name, script := range map[string]string{"aid-gen-go": fakeGo, "aid-gen": fakePython} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	f := &fixture{t, t.TempDir()}
	for path, content := range files {
		f.write(path, content)
	}
	return f
}

func goFixture(t *testing.T) *fixture {
	return newFixture(t, map[string]string{
		"go.mod": "module example.com/x\n",
		"a/a.go": "package a // One",
		"b/b.go": "package b // Bee",
	})
}

func (f *fixture) write(path, content string) {
	f.t.Helper()
	full := filepath.Join(f.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) remove(path string) {
	f.t.Helper()
	if err := os.RemoveAll(filepath.Join(f.dir, path)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) git(args ...string) {
	f.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = f.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (f *fixture) project() *detect.Project {
	f.t.Helper()
	p, err := detect.Detect(f.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) generate() *Result {
	f.t.Helper()
	r, err := Generate(f.project())
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) want(stale, missing []string) {
	f.t.Helper()
	gotStale, _, gotMissing := freshness.Check(f.project())
	if !reflect.DeepEqual(gotStale, stale) || !reflect.DeepEqual(gotMissing, missing) {
		f.t.Fatalf("stale=%v missing=%v, want stale=%v missing=%v", gotStale, gotMissing, stale, missing)
	}
}

func (f *fixture) aidContains(aid, text string, want bool) {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, ".aidocs", aid))
	if err != nil {
		f.t.Fatal(err)
	}
	if strings.Contains(string(data), text) != want {
		f.t.Fatalf("%s contains %q = %v, want %v:\n%s", aid, text, !want, want, data)
	}
}

func (f *fixture) aidExists(aid string) bool {
	_, err := os.Stat(filepath.Join(f.dir, ".aidocs", aid))
	return err == nil
}

func TestUncommittedEditIsStale(t *testing.T) {
	f := goFixture(t)
	f.git("init", "-q")
	f.git("add", "go.mod", "a", "b")
	f.git("commit", "-qm", "init")
	f.generate()
	f.want(nil, nil)

	f.write("a/a.go", "package a // One Two")
	f.want([]string{"a"}, nil)
	f.generate()
	f.want(nil, nil)
	f.aidContains("a.aid", "Two", true)
}

func TestNewFileIsStale(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write("a/new.go", "package a // Three")
	f.want([]string{"a"}, nil)
}

func TestTestFileIsNotSource(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write("a/a_test.go", "package a")
	f.want(nil, nil)
}

func TestRevertAfterGeneratingDirtyIsStale(t *testing.T) {
	f := goFixture(t)
	f.write("a/a.go", "package a // Ghost")
	f.generate()
	f.write("a/a.go", "package a // One")
	f.want([]string{"a"}, nil)
	f.generate()
	f.aidContains("a.aid", "Ghost", false)
}

func TestMissingOrCorruptStateIsStale(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write(".aidocs/"+freshness.StateFile, "not json")
	f.want([]string{"a", "b"}, nil)
	f.remove(".aidocs/" + freshness.StateFile)
	f.want([]string{"a", "b"}, nil)
	f.generate()
	f.want(nil, nil)
}

func TestMissingAidFile(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.remove(".aidocs/a.aid")
	f.want(nil, []string{"a"})
}

func TestDeletedPackageIsCleanedUp(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write(".aidocs/handwritten.aid", "@module handwritten\n@aid_version 0.1\n")
	f.remove("b")
	f.want([]string{"b (deleted)"}, nil)

	if r := f.generate(); !reflect.DeepEqual(r.Removed, []string{"b.aid"}) {
		t.Errorf("Removed = %v, want [b.aid]", r.Removed)
	}
	if f.aidExists("b.aid") || !f.aidExists("handwritten.aid") {
		t.Error("want b.aid removed and handwritten.aid kept")
	}
	f.aidContains("manifest.aid", "b.aid", false)
	f.want(nil, nil)
}

func TestAidRenamedWhenPackageNameBecomesDuplicate(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write("internal/x/a/a.go", "package a")
	f.generate()
	f.generate()
	f.want(nil, nil)
	if !f.aidExists("x_a.aid") {
		t.Error("x_a.aid missing")
	}
}

func TestOrphanRemovalStaysInsideAidDir(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write("outside.aid", "keep")
	f.write(".aidocs/"+freshness.StateFile,
		`{"version":1,"units":{"gone":{"hash":"","aids":["../outside.aid","manifest.aid"]}}}`)
	f.generate()
	if _, err := os.Stat(filepath.Join(f.dir, "outside.aid")); err != nil {
		t.Error("deleted a file outside .aidocs/")
	}
	f.want(nil, nil)
}

func TestSkippedPackageStaysStale(t *testing.T) {
	f := goFixture(t)
	f.generate()
	f.write("a/a.go", "package a // SYNTAXERROR")
	if r := f.generate(); !reflect.DeepEqual(r.NotGenerated, []string{"a"}) {
		t.Errorf("NotGenerated = %v, want [a]", r.NotGenerated)
	}
	f.aidContains("a.aid", "One", true) // the last good version is kept
	f.want([]string{"a"}, nil)

	f.write("a/a.go", "package a // Fixed")
	f.generate()
	f.want(nil, nil)
}

func TestFailedRunLeavesEverythingStale(t *testing.T) {
	f := newFixture(t, map[string]string{"setup.py": "", "m.py": "x = 1"})
	f.generate()
	f.want(nil, nil)

	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "aid-gen"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := Generate(f.project()); err == nil {
		t.Fatal("expected the generator's failure to be reported")
	}
	f.want([]string{filepath.Base(f.dir)}, nil)
}

// Python, TypeScript and C# packages are not enumerated by detect; they used to
// have nothing to compare and so were always "up to date".
func TestWholeProjectLanguage(t *testing.T) {
	f := newFixture(t, map[string]string{"setup.py": "", "m.py": "x = 1", "n.py": "y = 1"})
	name := []string{filepath.Base(f.dir)}
	f.generate()
	f.want(nil, nil)

	f.write("m.py", "x = 2")
	f.want(name, nil)
	f.generate()
	f.want(nil, nil)
	f.aidContains("m.aid", "x = 2", true)

	// Skipped for a syntax error: keep the old file, stay stale.
	f.write("m.py", "SYNTAXERROR")
	f.generate()
	f.want(name, nil)
	f.aidContains("m.aid", "x = 2", true)

	// Source deleted: remove its .aid file, and settle.
	f.remove("m.py")
	if r := f.generate(); !reflect.DeepEqual(r.Removed, []string{"m.aid"}) {
		t.Errorf("Removed = %v, want [m.aid]", r.Removed)
	}
	f.want(nil, nil)
}
