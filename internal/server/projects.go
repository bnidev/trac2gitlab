package server

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/bnidev/trac2gitlab/internal/state"
	"gopkg.in/yaml.v3"
)

// projectNameRe is the one rule for project names. A name becomes a folder
// under the projects root, so it must be a single plain path element: it
// starts with a letter or digit (no ".", "..", hidden folders, or names that
// look like flags), then letters, digits, dots, dashes and underscores. No
// separators, spaces or non-ASCII, at most 64 characters.
var projectNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ProjectNameRule describes projectNameRe for people. Keep it in sync with the
// help text in web/templates/layout.html.
const ProjectNameRule = "start with a letter or digit, then letters, digits, dots, dashes or underscores, at most 64 characters"

// ValidProjectName reports whether name is an allowed project name. Creating,
// listing and opening projects all use it, so every listed project can be
// opened and no request can name a path outside the projects root.
func ValidProjectName(name string) bool {
	return projectNameRe.MatchString(name)
}

// Project summarizes one migration workspace on disk.
type Project struct {
	Name          string `json:"name"`
	Dir           string `json:"-"`
	HasConfig     bool   `json:"hasConfig"`
	HasState      bool   `json:"hasState"`
	HasExport     bool   `json:"hasExport"`
	HasPreflight  bool   `json:"hasPreflight"`
	HasValidation bool   `json:"hasValidation"`
	// ValidationVerdict is the result in that report: PASS, FAIL, ...
	ValidationVerdict string `json:"validationVerdict"`
	// ExportProblem says why the last export is incomplete, "" when it is not.
	ExportProblem string `json:"exportProblem"`
}

// ListProjects scans root for directories containing migration.yaml or
// config.yaml. Missing root yields an empty list. "." itself is included when
// it holds a config file. Folders whose name breaks the project name rule are
// left out: the wizard could not open them (the CLI still can).
func ListProjects(root string) []Project {
	seen := map[string]bool{}
	var out []Project

	add := func(dir string) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			abs = dir
		}
		if seen[abs] {
			return
		}
		seen[abs] = true
		name := filepath.Base(abs)
		if dir == "." || dir == root {
			if abs != "" {
				name = filepath.Base(abs)
			}
		}
		out = append(out, Project{
			Name:              name,
			Dir:               abs,
			HasConfig:         hasFile(dir, "migration.yaml") || hasFile(dir, "config.yaml"),
			HasState:          hasFile(dir, "state", "migration.yaml"),
			HasExport:         hasExport(dir),
			HasPreflight:      hasFile(dir, "reports", "preflight.md"),
			HasValidation:     hasFile(dir, "reports", "validation.md"),
			ValidationVerdict: validationVerdict(dir),
			ExportProblem:     state.ExportProblem(dir),
		})
	}

	if hasFile(root, "migration.yaml") || hasFile(root, "config.yaml") {
		add(root)
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out
	}
	for _, e := range entries {
		if !e.IsDir() || !ValidProjectName(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if hasFile(dir, "migration.yaml") || hasFile(dir, "config.yaml") {
			add(dir)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ResolveProject maps a ?project= name to a directory under root. Empty name
// selects root itself when it holds a config, otherwise the first project.
func ResolveProject(root, name string) string {
	projects := ListProjects(root)
	if len(projects) == 0 {
		return root
	}
	if name == "" {
		return projects[0].Dir
	}
	for _, p := range projects {
		if p.Name == name {
			return p.Dir
		}
	}
	// Reject anything that is not a plain project name, so ?project=../../x
	// cannot escape root. LoadProject then fails on the returned root, which
	// the handlers already turn into a 400.
	if !ValidProjectName(name) {
		return root
	}
	return filepath.Join(root, name)
}

func validationVerdict(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "reports", "validation.md"))
	if err != nil {
		return ""
	}
	return parseVerdict(string(raw))
}

func hasFile(dir string, parts ...string) bool {
	_, err := os.Stat(filepath.Join(append([]string{dir}, parts...)...))
	return err == nil
}

// hasExport reports whether the project's export directory (export_options.
// export_dir, default data/) exists and holds anything. It reads the config
// file directly: config.LoadProject would load .env into the server process.
func hasExport(dir string) bool {
	var cfg struct {
		ExportOptions struct {
			ExportDir string `yaml:"export_dir"`
		} `yaml:"export_options"`
	}
	for _, name := range []string{"migration.yaml", "config.yaml"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			_ = yaml.Unmarshal(b, &cfg)
			break
		}
	}
	exportDir := cfg.ExportOptions.ExportDir
	if exportDir == "" {
		exportDir = "data"
	}
	if !filepath.IsAbs(exportDir) {
		exportDir = filepath.Join(dir, exportDir)
	}
	entries, err := os.ReadDir(exportDir)
	return err == nil && len(entries) > 0
}
