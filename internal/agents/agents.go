package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dan-strohschein/squire/internal/detect"
	"github.com/dan-strohschein/squire/internal/generate"
)

// Generate creates the AGENTS.md file in .aidocs/.
func Generate(project *detect.Project, stats *generate.GraphStats) error {
	if err := os.MkdirAll(project.AidDir, 0755); err != nil {
		return err
	}

	var b strings.Builder

	projectName := filepath.Base(project.Module)

	b.WriteString(fmt.Sprintf("# AI Agent Guide — %s\n\n", projectName))
	b.WriteString("This project uses AID (Agent Interface Documents) for structured code documentation.\n")
	b.WriteString("AID files reduce the code you need to read by documenting function signatures, call\n")
	b.WriteString("graphs, workflows, invariants, and failure modes.\n\n")

	// How to Use
	b.WriteString("## How to Use\n\n")
	b.WriteString("1. **Start with the manifest**: Read `.aidocs/manifest.aid` for the full package map\n")
	b.WriteString("2. **Read AID before source**: For any package, read its `.aid` file first — it has\n")
	b.WriteString("   function signatures (@fn), call graphs (@calls), workflows (@workflow), and known\n")
	b.WriteString("   issues (@antipatterns)\n")
	b.WriteString("3. **Query the graph**: Use `squire query` to trace dependencies without reading source:\n")
	b.WriteString("   - `squire query callstack <function> --up` — who calls this?\n")
	b.WriteString("   - `squire query callstack <function> --down` — what does this call?\n")
	b.WriteString("   - `squire query depends <Type>` — what depends on this type?\n")
	b.WriteString("   - `squire query search <pattern>` — find by name\n")
	b.WriteString("4. **Refactor with precision**: Use `squire refactor` for codebase-wide changes:\n")
	b.WriteString("   - `squire refactor rename <old> <new>` — rename across all files\n")
	b.WriteString("   - `squire refactor move <symbol> <dest>` — move between packages\n")
	b.WriteString("   - `squire refactor propagate <fn> <error>` — add error return through callers\n\n")

	// Project-specific section
	b.WriteString("## This Project\n\n")
	b.WriteString(fmt.Sprintf("- **Language:** %s\n", project.Language))
	for _, ex := range project.Extras {
		if ex.GeneratorPath != "" {
			b.WriteString(fmt.Sprintf("- **Also:** %s (%d modules; `@lang slang` .aid files, entry points carry `@shader_stage`)\n", ex.Language, len(ex.Packages)))
		}
	}
	b.WriteString(fmt.Sprintf("- **Packages:** %d (see manifest.aid for full list)\n", project.PackageCount))

	// Detect entry points
	entryPoints := detectEntryPoints(project)
	if len(entryPoints) > 0 {
		b.WriteString(fmt.Sprintf("- **Entry points:** %s\n", strings.Join(entryPoints, ", ")))
	}

	if stats != nil {
		b.WriteString(fmt.Sprintf("- **Graph:** %d nodes, %d call edges\n", stats.NodeCount, stats.CallEdges))
	}
	b.WriteString("\n")

	// Field reference
	b.WriteString("## AID Field Quick Reference\n\n")
	b.WriteString("| Field | Meaning |\n")
	b.WriteString("|-------|--------|\n")
	b.WriteString("| @fn / @sig | Function signature |\n")
	b.WriteString("| @calls | Functions this calls (for tracing call chains) |\n")
	b.WriteString("| @type / @fields | Struct with its fields |\n")
	b.WriteString("| @trait / @requires | Interface contract |\n")
	b.WriteString("| @workflow / @steps | Multi-step data flow |\n")
	b.WriteString("| @invariants | Constraints that always hold |\n")
	b.WriteString("| @antipatterns | Common mistakes to avoid |\n")
	b.WriteString("| @error_map | Error taxonomy with classification |\n")
	b.WriteString("| @lock | Mutex documentation with ordering |\n")
	b.WriteString("| @pre / @post | Preconditions and postconditions |\n")

	path := filepath.Join(project.AidDir, "AGENTS.md")
	return os.WriteFile(path, []byte(b.String()), 0644)
}

// InstallSkills detects which AI tools are configured and installs the appropriate skill files.
func InstallSkills(project *detect.Project) []string {
	var installed []string

	// Claude Code — install skill if .claude/ exists
	claudeDir := filepath.Join(project.SourceRoot, ".claude", "skills")
	if _, err := os.Stat(filepath.Dir(claudeDir)); err == nil {
		if err := os.MkdirAll(claudeDir, 0755); err == nil {
			skillPath := filepath.Join(claudeDir, "squire.md")
			if err := os.WriteFile(skillPath, []byte(claudeSkill), 0644); err == nil {
				installed = append(installed, ".claude/skills/squire.md")
			}
		}
	}

	// Cursor — install .cursorrules if Cursor config exists or user has .cursorrules already
	cursorRules := filepath.Join(project.SourceRoot, ".cursorrules")
	cursorDir := filepath.Join(project.SourceRoot, ".cursor")
	if _, err := os.Stat(cursorRules); err == nil {
		// .cursorrules exists — append squire section if not already present
		existing, _ := os.ReadFile(cursorRules)
		if !strings.Contains(string(existing), "squire query") {
			f, err := os.OpenFile(cursorRules, os.O_APPEND|os.O_WRONLY, 0644)
			if err == nil {
				f.WriteString("\n\n" + cursorSection)
				f.Close()
				installed = append(installed, ".cursorrules (appended)")
			}
		}
	} else if _, err := os.Stat(cursorDir); err == nil {
		// .cursor/ exists but no .cursorrules — create one
		if err := os.WriteFile(cursorRules, []byte(cursorSection), 0644); err == nil {
			installed = append(installed, ".cursorrules (created)")
		}
	}

	// GitHub Copilot — install if .github/ exists
	ghDir := filepath.Join(project.SourceRoot, ".github")
	if _, err := os.Stat(ghDir); err == nil {
		copilotPath := filepath.Join(ghDir, "copilot-instructions.md")
		if _, err := os.Stat(copilotPath); err != nil {
			// Doesn't exist yet — create it
			if err := os.WriteFile(copilotPath, []byte(copilotInstructions), 0644); err == nil {
				installed = append(installed, ".github/copilot-instructions.md")
			}
		}
	}

	return installed
}

const claudeSkill = `---
name: squire
description: Use squire to read source code efficiently, query the semantic graph, run tests, analyze impact, perform refactoring, and estimate effort. Squire embeds AID, Cartograph, and Chisel in a single tool.
trigger: when you need to read a function's source code, understand code relationships, trace call chains, run tests, analyze blast radius of changes, find what depends on a symbol, rename/move/propagate, estimate effort for a plan, or when .aidocs/ directory exists
---

# Squire — AI Code Assistant Toolkit

Squire provides structured codebase documentation, a semantic graph engine, source code extraction, structured test output, impact analysis, refactoring, and effort estimation in a single binary.

## When to Use Squire

- **Reading source code**: Use squire show instead of reading entire files — it extracts just the function you need.
- **Before reading source code**: Check if .aidocs/ exists. Read the .aid file for the relevant package FIRST.
- **Tracing dependencies**: Use squire query instead of grepping.
- **Running tests**: Use squire test to get only structured failures, not raw stdout.
- **Before pushing changes**: Use squire impact to find dependencies you might have missed.
- **Refactoring**: Use squire refactor instead of manual find-and-replace.
- **Estimating effort**: Use squire estimate to analyze a plan and get a story point size.

## Show Source Code (PREFER THIS OVER READING FILES)

Instead of reading an entire 500-line file to find one function, use squire show:

` + "`" + `` + "`" + `` + "`" + `bash
squire show HandleRequest              # show just this function's source code
squire show Resolver.Resolve           # show a method
squire show EditSet                    # show a type definition
squire show HandleRequest NewHandler   # show multiple symbols
` + "`" + `` + "`" + `` + "`" + `

This returns only the function body (10-50 lines) instead of the entire file. Use this FIRST before falling back to reading full files. It saves 80-90% of read tokens.

## Read AID Documentation

` + "`" + `` + "`" + `` + "`" + `bash
cat .aidocs/manifest.aid          # package index
cat .aidocs/<package>.aid         # package documentation
` + "`" + `` + "`" + `` + "`" + `

AID files contain: @fn/@sig (signatures), @calls (call graph), @type/@fields (structs), @trait (interfaces), @workflow (data flows), @invariants, @antipatterns, @error_map, @lock.

## Query the Semantic Graph

` + "`" + `` + "`" + `` + "`" + `bash
squire query callstack <function> --up     # who calls this?
squire query callstack <function> --down   # what does this call?
squire query depends <Type>                # what depends on this type?
squire query search "<pattern>"            # find by name (glob/regex)
squire query list <module>                 # list everything in a module
squire query field <Type.Field>            # what touches this field?
squire query errors <ErrorType>            # what produces this error?
squire query stats                         # graph statistics
` + "`" + `` + "`" + `` + "`" + `

## Run Tests (structured output)

Use squire test instead of running test commands directly. It returns only failures with assertion messages and source references — not hundreds of lines of raw output.

` + "`" + `` + "`" + `` + "`" + `bash
squire test                    # run all tests, show structured failures
squire test ./specific/pkg     # run tests for one package
` + "`" + `` + "`" + `` + "`" + `

## Impact Analysis (before pushing)

Check what depends on your changes that you might have missed:

` + "`" + `` + "`" + `` + "`" + `bash
squire impact                  # analyze uncommitted git changes
squire impact --staged         # analyze staged changes only
squire impact SnapshotInfo     # what breaks if I change this type?
` + "`" + `` + "`" + `` + "`" + `

## Refactor (dry-run by default)

` + "`" + `` + "`" + `` + "`" + `bash
squire refactor rename <old> <new>                    # preview rename
squire refactor rename <old> <new> --apply            # apply rename
squire refactor move <symbol> <package>               # move symbol
squire refactor propagate <function> <error-type>     # add error returns
` + "`" + `` + "`" + `` + "`" + `

## Estimate Effort

When the user asks you to estimate effort, story points, or complexity for a plan or feature, follow this two-step process:

### Step 1: Validate the plan for specificity BEFORE running squire

Review the plan text and check: does it name specific types, functions, or interfaces that will change? If not, the plan is too vague to estimate. Ask clarifying questions first.

**Signs of a vague plan (DO NOT submit to squire yet):**
- Uses only general verbs: "refactor", "clean up", "improve", "fix"
- Refers to systems by domain name only: "the notification system", "the auth module"
- No specific type names, function names, or interface names mentioned
- Could mean many different things depending on interpretation

**When the plan is vague, ask questions like:**
- "You said 'refactor the notification system' — what specifically should change? Are you restructuring the package layout, changing the NotificationService interface, adding new methods, or cleaning up implementations?"
- "Which types or services are affected? For example, NotificationServiceImpl, DLQRetryJob, PreferencesService?"
- "Are you adding new fields, changing function signatures, or moving code between packages?"
- "What's the end state? What should be different after this work is done?"

Use ` + "`" + `squire query search "<keyword>"` + "`" + ` to help the user find relevant symbols:
` + "`" + `` + "`" + `` + "`" + `bash
squire query search "Notification*"    # find notification-related symbols
squire query list service              # list everything in the service module
` + "`" + `` + "`" + `` + "`" + `

Share the results with the user to help them name the specific things that will change.

### Step 2: Run squire estimate once the plan names specific symbols

Once the plan references concrete code symbols, run the estimate:

` + "`" + `` + "`" + `` + "`" + `bash
# Option A: Write the plan to a temp file
squire estimate --plan /tmp/plan.md

# Option B: Pass symbols directly
squire estimate NotificationServiceImpl DLQRetryJob Handler

# Machine-readable output:
squire estimate --plan /tmp/plan.md --format json
` + "`" + `` + "`" + `` + "`" + `

Report the result to the user including:
- The T-shirt size (TINY/SMALL/MEDIUM/LARGE/XLARGE)
- Number of affected files, functions, and packages
- Any cross-cutting concerns (locks, error maps, antipatterns)
- Specific complexity factors if present

If squire returns UNCLEAR, relay that to the user and go back to Step 1.

## Strategy

1. Read .aidocs/manifest.aid to identify relevant packages
2. Read the .aid file for those packages before source code
3. Use squire query to trace dependencies and call chains
4. Use squire show to read specific functions — NOT entire files
5. Only read full files when you need broad context (rare)
6. Use squire test to run tests — parse the structured output, not raw stdout
7. Use squire impact before pushing to check for missed dependencies
8. After changes, run squire generate to update .aidocs/
`

const cursorSection = `# Squire — AI Code Assistant Toolkit

This project uses .aidocs/ for AI-readable code documentation. Read .aidocs/manifest.aid for the package index. Read a package's .aid file before its source code.

Use squire show to read specific functions (not entire files):
- squire show HandleRequest (extracts just that function's source)
- squire show Type.Method (show a method)

Use squire query for dependency tracing:
- squire query callstack <function> --up (callers)
- squire query callstack <function> --down (callees)
- squire query depends <Type> (dependents)
- squire query search "<pattern>" (find by name)

Use squire test for structured test output (failures only):
- squire test (run all tests, show only failures with assertion + source ref)

Use squire impact to check blast radius before pushing:
- squire impact (analyze uncommitted changes)
- squire impact SymbolName (what breaks if I change this?)

Use squire refactor for precise changes (dry-run by default, --apply to modify):
- squire refactor rename <old> <new>
- squire refactor move <symbol> <package>
- squire refactor propagate <fn> <error>

Use squire estimate to size implementation plans:
- squire estimate --plan plan.md (from a plan file)
- squire estimate Symbol1 Symbol2 (from explicit symbols)

Run squire generate after code changes to update .aidocs/.
`

const copilotInstructions = `# Squire — AI Code Assistant Toolkit

This project uses Squire for AI-readable code documentation in .aidocs/.

## How to Use

1. Read .aidocs/manifest.aid for the package index
2. Read a package's .aid file before reading its source code
3. Use squire show <function> to read just one function instead of an entire file

## Commands (if terminal available)

- squire show <symbol> — read just that function's source (not the whole file)
- squire query callstack <function> --up — find callers
- squire query depends <Type> — find dependents
- squire query search "<pattern>" — find by name
- squire test — run tests, show only structured failures
- squire impact — check what depends on your changes
- squire refactor rename <old> <new> — preview rename
- squire estimate --plan plan.md — estimate effort for a plan
- squire generate — update .aidocs/ after changes
`

func detectEntryPoints(project *detect.Project) []string {
	var entries []string
	for _, pkg := range project.Packages {
		// Look for main packages (common Go pattern: cmd/*)
		if pkg.Name == "main" || strings.HasPrefix(pkg.Dir, "cmd/") || strings.HasPrefix(pkg.Dir, "cmd"+string(os.PathSeparator)) {
			entries = append(entries, pkg.Dir)
		}
	}
	return entries
}
