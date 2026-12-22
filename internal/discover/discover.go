// Package discover summarises an exported Trac project and its authors.
package discover

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/identity"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/utils"
	"gopkg.in/yaml.v3"
)

type Author struct {
	Name        string `json:"name"`
	Tickets     int    `json:"tickets"`
	Owned       int    `json:"owned"`
	Comments    int    `json:"comments"`
	Wiki        int    `json:"wiki"`
	Attachments int    `json:"attachments"`
	// GitLab is a proposed username and Matched says how it was found
	// ("email"). Both are empty unless MatchEmails found the author.
	GitLab  string `json:"gitlab,omitempty"`
	Matched string `json:"matched,omitempty"`
}

type Result struct {
	Tickets int `json:"tickets"`
	// Comments counts what the import writes. ChangesetsImported is the part of
	// it that Trac's commit updater wrote; ChangesetsLeftOut are its comments
	// without a Git commit in the mapping.
	Comments           int `json:"comments"`
	ChangesetsImported int `json:"changeset_comments_imported"`
	ChangesetsLeftOut  int `json:"changeset_comments_left_out"`
	WikiPages          int `json:"wiki_pages"`
	// WikiExcluded counts exported pages skipped by wiki_exclude and
	// wiki_exclude_authors. They are not migrated, so their authors are not
	// discovered.
	WikiExcluded int `json:"wiki_excluded"`
	// EmailMatched counts authors MatchEmails resolved to a GitLab user.
	EmailMatched int      `json:"email_matched"`
	Attachments  int      `json:"attachments"`
	Authors      []Author `json:"authors"`
}

func Run(cfg *config.Config) (*Result, error) {
	result := &Result{}
	authors := make(map[string]*Author)
	add := func(name string, apply func(*Author)) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		a, ok := authors[name]
		if !ok {
			a = &Author{Name: name}
			authors[name] = a
		}
		apply(a)
	}

	refs, err := importer.LoadReferences(cfg)
	if err != nil {
		return nil, err
	}
	files, err := utils.ReadFilesFromDir(filepath.Join(cfg.ExportOptions.ExportDir, "tickets"), ".json", os.Stderr)
	if err != nil {
		return nil, fmt.Errorf("read tickets: %w", err)
	}
	for _, data := range files {
		var ticket importer.IssueRaw
		if err := json.Unmarshal(data, &ticket); err != nil {
			return nil, fmt.Errorf("parse ticket: %w", err)
		}
		result.Tickets++
		add(ticket.Attributes.Reporter, func(a *Author) { a.Tickets++ })
		add(ticket.Owner(), func(a *Author) { a.Owned++ })
		result.Attachments += len(ticket.Attachments)
		for _, attachment := range ticket.Attachments {
			add(attachment.Author, func(a *Author) { a.Attachments++ })
		}
		for _, comment := range ticket.Comments {
			if comment.Time.IsZero() {
				continue
			}
			body, ok, leftOut := importer.CommentBody(refs, comment)
			if leftOut {
				result.ChangesetsLeftOut++
			}
			if !ok {
				continue
			}
			if importer.IsChangesetComment(body) {
				result.ChangesetsImported++
			}
			result.Comments++
			add(comment.Author, func(a *Author) { a.Comments++ })
		}
	}

	pages, err := importer.CollectWikiPages(filepath.Join(cfg.ExportOptions.ExportDir, "wiki"))
	if err != nil {
		return nil, fmt.Errorf("read wiki export: %w", err)
	}
	for name, page := range pages {
		// Same predicate as import and validate: an author whose only pages
		// are excluded has nothing to attribute and need not be mapped.
		if cfg.ExportOptions.WikiExcluded(name, page.Meta.Author) {
			result.WikiExcluded++
			continue
		}
		result.WikiPages++
		add(page.Meta.Author, func(a *Author) { a.Wiki++ })
		result.Attachments += len(page.Meta.Attachments)
		for _, attachment := range page.Meta.Attachments {
			add(attachment.Author, func(a *Author) { a.Attachments++ })
		}
	}

	for _, author := range authors {
		result.Authors = append(result.Authors, *author)
	}
	sort.Slice(result.Authors, func(i, j int) bool {
		return strings.ToLower(result.Authors[i].Name) < strings.ToLower(result.Authors[j].Name)
	})
	return result, nil
}

type userEntry struct {
	TracUsername string `yaml:"trac_username,omitempty"`
	TracEmail    string `yaml:"trac_email,omitempty"`
	GitLab       string `yaml:"gitlab,omitempty"`
	Action       string `yaml:"action,omitempty"`
	Confidence   string `yaml:"confidence"`
}

type usersFile struct {
	Users map[string]userEntry `yaml:"users"`
}

// WriteUsers writes users.yaml, or adds the authors it does not list yet to an
// existing one; entries already there are never changed. It returns the authors
// it added. Each is unresolved unless MatchEmails resolved it.
func WriteUsers(path string, result *Result) ([]Author, error) {
	var doc yaml.Node
	keys := map[string]bool{}
	authors := result.Authors
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		mapping, err := identity.Parse(raw)
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, u := range mapping.Users() {
			keys[u.Key] = true
		}
		authors = Unlisted(result, mapping)
		if len(authors) == 0 {
			return nil, nil
		}
	case os.IsNotExist(err):
		if err := doc.Encode(usersFile{Users: map[string]userEntry{}}); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	users := usersNode(&doc)
	if users == nil {
		return nil, fmt.Errorf("%s has no users mapping", path)
	}

	var added []Author
	seen := map[string]bool{}
	for _, author := range authors {
		// users.yaml ignores upper and lower case, so one entry covers both.
		if name := strings.ToLower(author.Name); seen[name] {
			continue
		} else {
			seen[name] = true
		}
		base := slug(author.Name)
		key := base
		for i := 2; keys[key]; i++ {
			key = fmt.Sprintf("%s-%d", base, i)
		}
		keys[key] = true
		entry := userEntry{Action: "unresolved", Confidence: "manual"}
		if author.GitLab != "" {
			entry = userEntry{GitLab: author.GitLab, Confidence: author.Matched}
		}
		if strings.Contains(author.Name, "@") {
			entry.TracEmail = author.Name
		} else {
			entry.TracUsername = author.Name
		}
		var name, value yaml.Node
		if err := errors.Join(name.Encode(key), value.Encode(entry)); err != nil {
			return nil, err
		}
		users.Content = append(users.Content, &name, &value)
		added = append(added, author)
	}
	users.Style = 0 // an empty or one-line mapping would stay on one line

	data, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, err
	}
	if len(added) > 0 {
		if _, err := identity.Parse(data); err != nil {
			return nil, fmt.Errorf("refusing to write an invalid mapping: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return nil, err
	}
	return added, os.Rename(tmp, path)
}

// Unlisted returns the authors that no entry of the mapping covers.
func Unlisted(result *Result, mapping *identity.Mapping) []Author {
	var out []Author
	for _, author := range result.Authors {
		if _, ok := mapping.Resolve(author.Name); !ok {
			out = append(out, author)
		}
	}
	return out
}

// usersNode finds the mapping under the top-level "users" key.
func usersNode(doc *yaml.Node) *yaml.Node {
	root := doc
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = root.Content[0]
	}
	for i := 0; i < len(root.Content)-1; i += 2 {
		if root.Content[i].Value == "users" && root.Content[i+1].Kind == yaml.MappingNode {
			return root.Content[i+1]
		}
	}
	return nil
}

func slug(name string) string {
	value := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '@' {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if r == '-' || r == ' ' || r == '_' || r == '/' {
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "unknown"
	}
	return out
}
