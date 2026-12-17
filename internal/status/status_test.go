package status

import (
	"testing"

	"github.com/dan-strohschein/squire/internal/detect"
	"github.com/dan-strohschein/squire/internal/testutil"
)

func TestCheckStaleness_NoAidDir(t *testing.T) {
	project := &detect.Project{
		AidDir:     "/nonexistent/.aidocs",
		SourceRoot: "/nonexistent",
	}

	_, _, _, err := CheckStaleness(project)
	if err == nil {
		t.Fatal("expected error when .aidocs/ does not exist")
	}
}

func TestCheckStaleness_WithFixture(t *testing.T) {
	aidDir := testutil.AidDir(t)
	projectDir := testutil.ProjectDir(t)

	project := &detect.Project{
		Language:   "Go",
		Module:     "testproject",
		SourceRoot: projectDir,
		AidDir:     aidDir,
		Packages: []detect.PackageInfo{
			{Name: "testpkg", Dir: "testpkg"},
		},
	}

	stale, fresh, missing, err := CheckStaleness(project)
	if err != nil {
		t.Fatalf("CheckStaleness error: %v", err)
	}

	// The fixture's .aid file exists but nothing records what it was generated
	// from, so it must not be reported as fresh.
	if len(stale) != 1 || len(fresh) != 0 || len(missing) != 0 {
		t.Errorf("stale=%v fresh=%v missing=%v, want testpkg stale", stale, fresh, missing)
	}
}
