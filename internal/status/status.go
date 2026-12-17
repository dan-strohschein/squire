package status

import (
	"os"

	"github.com/dan-strohschein/squire/internal/detect"
	"github.com/dan-strohschein/squire/internal/freshness"
)

// CheckStaleness compares the .aid files against the current source files.
// Returns lists of stale, fresh, and missing package names. A package whose
// state cannot be verified is stale.
func CheckStaleness(project *detect.Project) (stale, fresh, missing []string, err error) {
	if _, err := os.Stat(project.AidDir); err != nil {
		return nil, nil, nil, err
	}
	stale, fresh, missing = freshness.Check(project)
	return stale, fresh, missing, nil
}
