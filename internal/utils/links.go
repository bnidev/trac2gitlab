package utils

import (
	"regexp"
	"slices"
	"strings"
)

// NoLinkForm is why a Trac link such as source:trunk or milestone:1.0 stays text.
const NoLinkForm = "this kind of Trac link is not converted"

var (
	// [[scheme:target]] or [[scheme:target|label]]. A leading ! is Trac's escape.
	reSchemeLink = regexp.MustCompile(`!?\[\[\s*([A-Za-z][\w.+-]*:[^\]|]+)(?:\|([^\]]*))?\]\]`)
	// The schemes Trac links by default. It shows others as text.
	reURL = regexp.MustCompile(`(?i)^(?:(?:https?|ftp|sftp|file|git|irc|news|smb|ssh|cvs|svn|svn\+ssh)://|mailto:)`)
	// What the import resolves, or reports when it cannot.
	reImportedLink = regexp.MustCompile(`(?i)^(?:(?:raw-)?attachment:\S|changeset:"?[0-9a-f]|wiki:|(?:comment:\w+:)?ticket:#?\d)`)
	urlEscaper     = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E")
)

// tracRealms are the link types of a plain Trac. A page name cannot start with
// one, because Trac takes the link for that type.
var tracRealms = []string{
	"attachment", "browser", "bug", "changeset", "comment", "diff", "export", "htdocs", "issue", "log",
	"milestone", "query", "raw-attachment", "report", "repos", "search", "source", "ticket", "timeline",
}

// IsURL reports whether a Trac link target is a URL or a mail address.
func IsURL(target string) bool { return reURL.MatchString(target) }

// ImportResolves reports whether the import handles this link target itself:
// it links it, or keeps it and says so.
func ImportResolves(target string) bool { return reImportedLink.MatchString(target) }

// IsTracRealm reports whether a link target names a Trac object that is not a
// wiki page, such as source:trunk.
func IsTracRealm(target string) bool {
	realm, _, found := strings.Cut(target, ":")
	return found && slices.Contains(tracRealms, realm)
}

// TracLink returns a Trac link in single brackets, [target label]. Unlike the
// form in double brackets, GitLab does not take it for a link.
func TracLink(target, label string) string {
	link := target
	if realm, rest, _ := strings.Cut(target, ":"); strings.ContainsAny(rest, " \t\n") && !strings.Contains(rest, `"`) {
		link = realm + `:"` + strings.TrimSpace(rest) + `"`
	}
	if label == "" || label == target {
		return "[" + link + "]"
	}
	return "[" + link + " " + label + "]"
}

// convertSchemeLinks rewrites [[scheme:target|label]]. A URL becomes a Markdown
// link. A Trac object gets the form in single brackets, which the import
// resolves where it can; the rest is reported. Any other scheme can be part of a
// page name (Area:Page), so it is left to convertTracLinks and the import, which
// knows the pages. [[wiki:Page]] has rules of its own.
func convertSchemeLinks(input string, restore func(string) string, warn func(string, ...any)) string {
	return reSchemeLink.ReplaceAllStringFunc(input, func(m string) string {
		parts := reSchemeLink.FindStringSubmatch(m)
		target, label := strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		switch {
		case m[0] == '!':
			return m
		case IsURL(target):
			if label == "" {
				label = target
			}
			return "[" + label + "](" + urlEscaper.Replace(target) + ")"
		case !IsTracRealm(target):
			return m
		case !ImportResolves(target):
			warn("%s kept: %s", restore(target), NoLinkForm)
		}
		return TracLink(target, label)
	})
}
