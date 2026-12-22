package server

import (
	"net/http"
	"regexp"
	"strconv"

	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/internal/pipeline"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
)

// handlePatch emits the Rails-runner author patch as a copy-paste shell
// block. It only reads from GitLab (resolves the project and author IDs);
// the user runs the block on the GitLab host, never the wizard.
func (s *Server) handlePatch(w http.ResponseWriter, r *http.Request) {
	dir := ResolveProject(s.Root, r.URL.Query().Get("project"))
	cfg, err := config.LoadProject(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := pipeline.ResolveProjectID(&cfg); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	client, err := gitlab.NewGitLabClient(&cfg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	q := r.URL.Query()
	apply := q.Get("apply") == "true"
	// omnibus is a GitLab installed on the host (Linux package): the script
	// runs gitlab-rails directly and the container name is not used.
	omnibus := q.Get("omnibus") == "true"
	container := q.Get("container")
	if container == "" && !omnibus {
		container = "gitlab"
	}
	// The name is copied into a shell script the user runs on the GitLab
	// host, so only docker's own container-name alphabet is accepted.
	if !omnibus && !validContainerName(container) {
		http.Error(w, "container must be a Docker container name (letters, digits, _ . -)", http.StatusBadRequest)
		return
	}
	rows, unresolved, err := importer.BuildAuthorPatch(&cfg, client)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	reason := importer.EmptyPatchReason(rows, unresolved)
	shell := ""
	if reason == "" {
		shell = importer.RenderShell(importer.RenderAuthorPatch(rows, cfg.GitLab.ProjectID, apply), container, omnibus)
	}
	writeJSON(w, map[string]any{
		"shell":      shell,
		"reason":     reason,
		"unresolved": unresolved,
		"rows":       len(rows),
		"apply":      apply,
		"dryRun":     strconv.FormatBool(!apply),
	})
}

var containerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func validContainerName(name string) bool { return containerName.MatchString(name) }
