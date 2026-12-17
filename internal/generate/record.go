package generate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/dan-strohschein/squire/internal/detect"
	"github.com/dan-strohschein/squire/internal/freshness"
)

// Generate runs L1 AID generation for the given project, records which source
// each .aid file was generated from, and removes the files of deleted packages.
func Generate(project *detect.Project) (*Result, error) {
	if err := os.MkdirAll(project.AidDir, 0755); err != nil {
		return nil, fmt.Errorf("create .aidocs/: %w", err)
	}

	// Hash before generating: an edit made while the generator runs must leave
	// the package stale, not be recorded as already covered.
	units := freshness.Units(project)
	hashes := map[string]string{}
	for _, u := range units {
		if h, err := u.Hash(); err == nil {
			hashes[u.Key] = h
		}
	}

	state := freshness.Load(project.AidDir)
	state.Invalidate()
	if err := state.Save(project.AidDir); err != nil {
		return nil, fmt.Errorf("write %s: %w", freshness.StateFile, err)
	}

	result, err := runGenerator(project)
	if err != nil {
		return nil, err
	}

	for _, u := range units {
		previous := state.Units[u.Key].Aids
		if u.WholeProject() {
			state.Units[u.Key] = recordProject(project, result, previous, hashes[u.Key])
			continue
		}
		rec := freshness.Record{Aids: previous}
		if result.written[u.Aid] {
			rec.Hash = hashes[u.Key]
			rec.Aids = appendMissing(previous, u.Aid)
		} else {
			result.NotGenerated = append(result.NotGenerated, u.Name)
		}
		state.Units[u.Key] = rec
	}
	removeOrphans(project, result, state, units)

	if err := state.Save(project.AidDir); err != nil {
		return nil, fmt.Errorf("write %s: %w", freshness.StateFile, err)
	}
	if len(result.Removed) > 0 {
		if err := generateManifest(project); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("manifest generation failed: %v", err))
		}
	}
	for _, name := range result.NotGenerated {
		result.Warnings = append(result.Warnings, fmt.Sprintf("%s: the generator wrote no output; still stale", name))
	}
	return result, nil
}

// recordProject builds the record of a whole-project unit. Files an earlier run
// generated but this one did not are either obsolete (their source is gone) or
// were skipped by the generator, e.g. for a syntax error.
func recordProject(project *detect.Project, result *Result, previous []string, hash string) freshness.Record {
	rec := freshness.Record{Hash: hash}
	for aid := range result.written {
		rec.Aids = append(rec.Aids, aid)
	}
	if len(rec.Aids) == 0 {
		rec.Hash = ""
		result.NotGenerated = append(result.NotGenerated, project.Module)
	}
	for _, aid := range previous {
		if result.written[aid] || !freshness.SafeAidName(aid) {
			continue
		}
		path := filepath.Join(project.AidDir, aid)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if sourceGone(project, path) {
			if err := os.Remove(path); err == nil {
				result.Removed = append(result.Removed, aid)
				continue
			}
		}
		rec.Aids = append(rec.Aids, aid)
		rec.Hash = ""
		result.NotGenerated = append(result.NotGenerated, strings.TrimSuffix(aid, ".aid"))
	}
	sort.Strings(rec.Aids)
	return rec
}

// sourceGone reports whether every source file an .aid file names is gone.
// It is false when the file names none, since then nothing is known.
func sourceGone(project *detect.Project, aidPath string) bool {
	data, err := os.ReadFile(aidPath)
	if err != nil {
		return false
	}
	named := false
	for _, line := range strings.Split(string(data), "\n") {
		src, ok := strings.CutPrefix(strings.TrimSpace(line), "@source_file ")
		if !ok {
			continue
		}
		named = true
		src = strings.TrimSpace(src)
		if !filepath.IsAbs(src) {
			src = filepath.Join(project.SourceRoot, src)
		}
		if _, err := os.Stat(src); !os.IsNotExist(err) {
			return false
		}
	}
	return named
}

// removeOrphans deletes the .aid files of packages that no longer exist. Only
// files the state says squire generated are touched, never handwritten ones.
func removeOrphans(project *detect.Project, result *Result, state *freshness.State, units []freshness.Unit) {
	current := map[string]bool{}
	for _, u := range units {
		current[u.Key] = true
	}
	for _, o := range state.Orphans(units) {
		var kept []string
		for _, aid := range o.Aids {
			if !freshness.SafeAidName(aid) {
				continue
			}
			err := os.Remove(filepath.Join(project.AidDir, aid))
			if err == nil {
				result.Removed = append(result.Removed, aid)
			} else if !os.IsNotExist(err) {
				kept = append(kept, aid) // try again next time
				result.Warnings = append(result.Warnings, fmt.Sprintf("could not remove %s: %v", aid, err))
			}
		}
		rec := state.Units[o.Key]
		gone := map[string]bool{}
		for _, aid := range o.Aids {
			gone[aid] = true
		}
		var aids []string
		for _, aid := range rec.Aids {
			if !gone[aid] {
				aids = append(aids, aid)
			}
		}
		rec.Aids = append(aids, kept...)
		if !current[o.Key] && len(kept) == 0 {
			delete(state.Units, o.Key)
		} else {
			state.Units[o.Key] = rec
		}
	}
}

func appendMissing(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(append([]string{}, list...), s)
}

// aidSnapshot records the .aid files in a directory, to tell afterwards which
// ones an external generator wrote.
type aidSnapshot map[string]aidStamp

type aidStamp struct {
	modTime time.Time
	size    int64
}

func snapshotAids(aidDir string) aidSnapshot {
	snap := aidSnapshot{}
	aids, _ := filepath.Glob(filepath.Join(aidDir, "*.aid"))
	for _, path := range aids {
		if info, err := os.Stat(path); err == nil && filepath.Base(path) != "manifest.aid" {
			snap[filepath.Base(path)] = aidStamp{info.ModTime(), info.Size()}
		}
	}
	return snap
}

// writtenSince returns the names of files that are new or rewritten.
func (before aidSnapshot) writtenSince(aidDir string) map[string]bool {
	written := map[string]bool{}
	for name, now := range snapshotAids(aidDir) {
		if old, ok := before[name]; !ok || old.size != now.size || !old.modTime.Equal(now.modTime) {
			written[name] = true
		}
	}
	return written
}
