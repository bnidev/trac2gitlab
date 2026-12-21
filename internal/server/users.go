package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// UserRow is one users.yaml entry for the dashboard table.
type UserRow struct {
	Key      string   `json:"key"`
	GitLab   string   `json:"gitlab"`
	Action   string   `json:"action"`
	Resolved bool     `json:"resolved"`
	Aliases  []string `json:"aliases"`
	// Confidence says how the entry was made: "manual", or "email" for a
	// match found by `discover --match-gitlab`.
	Confidence string `json:"confidence"`
	// Check is the GitLab lookup of Name, present only when GitLab was asked.
	Check *UserCheck `json:"check,omitempty"`
}

// UserCheck is the outcome of resolving one GitLab username.
type UserCheck struct {
	Status string `json:"status"` // "found" or "missing"
	ID     int64  `json:"id,omitempty"`
	Error  string `json:"error,omitempty"`
}

// handleUsers returns the parsed users.yaml mapping. Missing file yields
// exists:false so the UI can offer to run discover.
func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	path := cfg.ImportOptions.UsersFile
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		writeJSON(w, map[string]any{"exists": false, "path": "mappings/users.yaml"})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	mapping, err := identity.Parse(raw)
	if err != nil {
		writeJSON(w, map[string]any{"exists": true, "path": "mappings/users.yaml", "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"exists": true, "path": "mappings/users.yaml", "users": toRows(mapping), "newAuthors": newAuthors(&cfg, mapping)})
}

// newAuthors counts exported authors that users.yaml does not list, which
// happens when a later export brings new ones.
func newAuthors(cfg *config.Config, mapping *identity.Mapping) int {
	result, err := discover.Run(cfg)
	if err != nil {
		return 0 // nothing exported yet, or the Export step already says why
	}
	return len(discover.Unlisted(result, mapping))
}

// handleUsersValidate mirrors `users validate`, including --check-gitlab when
// the project has a GitLab token and target: the file must parse, every entry
// must be filled in or explicitly unresolved, and each filled-in username must
// exist in GitLab. It never mutates anything.
func (s *Server) handleUsersValidate(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	raw, err := os.ReadFile(cfg.ImportOptions.UsersFile)
	if os.IsNotExist(err) {
		writeJSON(w, map[string]any{"ok": false, "error": "mappings/users.yaml not found; run: trac2gitlab discover --project-dir " + dir + " --write-users mappings/users.yaml"})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	mapping, err := identity.Parse(raw)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	unresolved := mapping.Unresolved()
	keys := make([]string, 0, len(unresolved))
	for _, u := range unresolved {
		keys = append(keys, u.Key)
	}
	rows := toRows(mapping)
	lookup := checkUsersInGitLab(cfg, mapping.Users(), rows)
	// A lookup that was attempted but could not finish leaves the mapping
	// unverified, so it must not read as ok. Skipping the lookup because
	// GitLab is not configured keeps the old local-only meaning.
	ok := len(unresolved) == 0 && len(lookup.missing) == 0 && (lookup.checked || !lookup.attempted)
	writeJSON(w, map[string]any{
		"ok":            ok,
		"total":         len(mapping.Users()),
		"unresolved":    keys,
		"missing":       lookup.missing,
		"users":         rows,
		"gitlabChecked": lookup.checked,
		"gitlabNote":    lookup.note,
	})
}

type gitlabLookup struct {
	attempted bool // a token and target were configured, so a lookup was tried
	checked   bool // the lookup ran to the end
	note      string
	missing   []string
}

// checkUsersInGitLab resolves every filled-in username like
// `users validate --check-gitlab` and records the outcome on each row. A
// lookup that fails is reported in the note, never as missing users.
func checkUsersInGitLab(cfg config.Config, users []identity.User, rows []UserRow) gitlabLookup {
	out := gitlabLookup{missing: []string{}}
	if cfg.GitLab.Token == "" {
		out.note = "No GitLab token is configured, so usernames were not looked up in GitLab."
		return out
	}
	if cfg.GitLab.Project == "" && cfg.GitLab.ProjectID <= 0 {
		out.note = "No GitLab project is configured, so usernames were not looked up in GitLab."
		return out
	}
	out.attempted = true
	client, err := gitlab.NewGitLabClient(&cfg)
	if err != nil {
		out.note = err.Error()
		return out
	}
	ref := any(cfg.GitLab.ProjectID)
	if cfg.GitLab.ProjectID <= 0 {
		ref = cfg.GitLab.Project
	}
	project, err := client.GetProject(ref)
	if err != nil {
		out.note = "Could not reach the GitLab target: " + err.Error()
		return out
	}
	found, missing, err := identity.NewResolver(client, int(project.ID)).Check(users)
	if err != nil {
		out.note = "Could not look up the usernames in GitLab: " + err.Error()
		return out
	}
	unknown := map[string]bool{}
	for _, user := range missing {
		unknown[user.Key] = true
		out.missing = append(out.missing, user.Key)
	}
	for i := range rows {
		switch {
		case unknown[rows[i].Key]:
			rows[i].Check = &UserCheck{Status: "missing", Error: fmt.Sprintf("GitLab has no user %q", rows[i].GitLab)}
		case rows[i].Resolved:
			rows[i].Check = &UserCheck{Status: "found", ID: found[rows[i].Key]}
		}
	}
	out.checked = true
	return out
}

// usernamePattern is GitLab's username shape: it starts with a letter or
// digit and continues with letters, digits, dots, dashes or underscores.
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type usersPutForm struct {
	// Users maps an entry key to its GitLab username. "" marks the entry
	// unresolved, so it gets the explicit "Originally by" footer.
	Users map[string]string `json:"users"`
}

// handlePutUsers saves GitLab usernames into mappings/users.yaml. Only the
// gitlab and action keys of the named entries change; everything else in the
// file, including comments, stays. A save is all or nothing.
func (s *Server) handlePutUsers(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	path := cfg.ImportOptions.UsersFile
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		http.Error(w, "mappings/users.yaml not found; run Discover authors first", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	mapping, err := identity.Parse(raw)
	if err != nil {
		http.Error(w, "mappings/users.yaml does not parse: "+err.Error(), http.StatusBadRequest)
		return
	}
	var form usersPutForm
	if err := json.NewDecoder(r.Body).Decode(&form); err != nil {
		http.Error(w, "invalid JSON users form", http.StatusBadRequest)
		return
	}
	current := map[string]identity.User{}
	for _, u := range mapping.Users() {
		current[u.Key] = u
	}
	names := map[string]string{}
	for key, name := range form.Users {
		if _, ok := current[key]; !ok {
			http.Error(w, "unknown entry "+key, http.StatusBadRequest)
			return
		}
		name = strings.TrimPrefix(strings.TrimSpace(name), "@")
		if name != "" && !usernamePattern.MatchString(name) {
			http.Error(w, fmt.Sprintf("%q is not a valid GitLab username", name), http.StatusBadRequest)
			return
		}
		names[key] = name
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		http.Error(w, "mappings/users.yaml is not a YAML mapping", http.StatusBadRequest)
		return
	}
	root := doc.Content[0]
	for key, name := range names {
		entry := []string{"users", key}
		// An email match that a person then changes is a manual mapping now.
		// Saving the same value again keeps its provenance.
		if !strings.EqualFold(current[key].GitLab, name) && current[key].Confidence == "email" {
			if err := setYAMLString(root, append(entry, "confidence"), "manual"); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		if name == "" {
			deleteYAMLKey(root, append(entry, "gitlab"))
			if err := setYAMLString(root, append(entry, "action"), "unresolved"); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			continue
		}
		if err := setYAMLString(root, append(entry, "gitlab"), name); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Discover marks every entry "unresolved"; leaving that in place
		// would keep a filled-in entry unresolved.
		if current[key].Action == "unresolved" {
			deleteYAMLKey(root, append(entry, "action"))
		}
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(4)
	if err := enc.Encode(&doc); err != nil {
		http.Error(w, "encode users.yaml: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := enc.Close(); err != nil {
		http.Error(w, "encode users.yaml: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := identity.Parse(buf.Bytes()); err != nil {
		http.Error(w, "refusing to write an invalid mapping: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := writeFileAtomic(path, buf.Bytes()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.log(r, "users saved", "projectDir", dir, "entries", len(names))
	writeJSON(w, map[string]any{"ok": true})
}

func setYAMLString(root *yaml.Node, keys []string, value string) error {
	var node yaml.Node
	if err := node.Encode(value); err != nil {
		return err
	}
	return setYAMLKey(root, keys, &node)
}

// deleteYAMLKey removes the key at path, if present.
func deleteYAMLKey(mapping *yaml.Node, keys []string) {
	if mapping.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i < len(mapping.Content)-1; i += 2 {
		if mapping.Content[i].Value != keys[0] {
			continue
		}
		if len(keys) == 1 {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
		deleteYAMLKey(mapping.Content[i+1], keys[1:])
		return
	}
}

// writeFileAtomic writes next to path and renames, so a crash never leaves a
// half-written mapping, the file the whole migration reads identities from.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".users-*.yaml")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func toRows(m *identity.Mapping) []UserRow {
	users := m.Users()
	rows := make([]UserRow, 0, len(users))
	for _, u := range users {
		rows = append(rows, UserRow{
			Key:      u.Key,
			GitLab:   u.GitLab,
			Action:   u.Action,
			Resolved: u.Resolved(),
			Aliases:  u.Aliases(),

			Confidence: u.Confidence,
		})
	}
	return rows
}

// handleDiscoverRun mirrors `discover --write-users mappings/users.yaml`:
// it reads only the local export (and asks GitLab only with matchGitlab=true) and
// writes a users.yaml skeleton, or adds the missing authors to an existing one.
// The answer lists only the authors it added.
func (s *Server) handleDiscoverRun(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.log(r, "discover", "projectDir", dir)
	result, err := discover.Run(&cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Same all-or-nothing rule as `discover --match-gitlab`: if matching cannot
	// run, say why and write no users.yaml, so the user can retry without it.
	if r.URL.Query().Get("matchGitlab") == "true" {
		if err := discover.MatchGitLab(&cfg, result); err != nil {
			http.Error(w, "Could not match by email: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	added, err := discover.WriteUsers(cfg.ImportOptions.UsersFile, result)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	result.Authors, result.EmailMatched = added, 0
	for _, author := range added {
		if author.GitLab != "" {
			result.EmailMatched++
		}
	}
	writeJSON(w, result)
}
