package server

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/bnidev/trac2gitlab/internal/pipeline"
)

// Job tracks one background run (export, dry-run) for a project directory.
type Job struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Project   string     `json:"project"`
	Status    string     `json:"status"` // running | completed | failed
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
	Log       []string   `json:"log"`
	// Steps holds the live progress of this run's export steps or import
	// phases. It lives in memory only, so counting objects costs no disk I/O.
	Steps []pipeline.Step `json:"steps,omitempty"`
	// Waiting says that the job waits for GitLab's request limit, "" when not.
	Waiting      string `json:"waiting,omitempty"`
	waitingUntil time.Time
	// target is the GitLab project an execute writes to, "" for other jobs.
	target string
}

// setStep records the latest state of one step, keeping first-seen order.
func (j *Job) setStep(s pipeline.Step) {
	for i := range j.Steps {
		if j.Steps[i].Name == s.Name {
			j.Steps[i] = s
			return
		}
	}
	j.Steps = append(j.Steps, s)
}

func (j *Job) append(line string) {
	j.Log = append(j.Log, time.Now().UTC().Format("15:04:05")+" "+line)
	if len(j.Log) > 200 {
		j.Log = j.Log[len(j.Log)-200:]
	}
}

// Jobs is a per-project background job registry. At most one job runs per
// project directory at a time, and at most one execute per GitLab project.
type Jobs struct {
	mu   sync.Mutex
	byID map[string]*Job
	seq  uint64
	// executed holds the last ended execute of each GitLab project.
	executed map[string]lastExecute
}

type lastExecute struct {
	project string
	endedAt time.Time
}

func NewJobs() *Jobs {
	return &Jobs{byID: make(map[string]*Job), executed: make(map[string]lastExecute)}
}

// Start launches fn in the background unless the project already has a
// running job. It returns a copy of the job as it started; use Latest to
// follow it.
func (r *Jobs) Start(project, kind string, fn func(j *Job) error) (*Job, error) {
	return r.start(project, kind, "", time.Time{}, fn)
}

// StartExecute is Start for a run that writes to the GitLab project target. It
// also refuses when another project is executing there, or has done so since
// checkedAt, the time of this project's preflight.
func (r *Jobs) StartExecute(project, target string, checkedAt time.Time, fn func(j *Job) error) (*Job, error) {
	return r.start(project, "execute", target, checkedAt, fn)
}

func (r *Jobs) start(project, kind, target string, checkedAt time.Time, fn func(j *Job) error) (*Job, error) {
	r.mu.Lock()
	for _, j := range r.byID {
		if j.Project == project && j.Status == "running" {
			r.mu.Unlock()
			return nil, fmt.Errorf("a %s job is already running for this project", j.Kind)
		}
	}
	if target != "" {
		for _, j := range r.byID {
			if j.target == target && j.Status == "running" {
				r.mu.Unlock()
				return nil, fmt.Errorf("project %q is already writing to this GitLab project; wait until it finishes, then run preflight again", filepath.Base(j.Project))
			}
		}
		if last, ok := r.executed[target]; ok && last.project != project && !checkedAt.After(last.endedAt) {
			r.mu.Unlock()
			return nil, fmt.Errorf("project %q has executed into this GitLab project since the last preflight; run preflight again", filepath.Base(last.project))
		}
	}
	// Keep only the latest job per project: drop this project's finished
	// jobs so the registry does not grow for the process lifetime.
	for id, j := range r.byID {
		if j.Project == project && j.Status != "running" {
			delete(r.byID, id)
		}
	}
	r.seq++
	job := &Job{ID: fmt.Sprintf("%s-%d", kind, r.seq), Kind: kind, Project: project, Status: "running", StartedAt: time.Now().UTC(), target: target}
	job.append(kind + " started")
	r.byID[job.ID] = job
	started := *job
	r.mu.Unlock()

	go func() {
		err := fn(job)
		r.mu.Lock()
		defer r.mu.Unlock()
		if err != nil {
			job.Status = "failed"
			job.Error = err.Error()
			job.append("failed: " + err.Error())
		} else {
			job.Status = "completed"
			job.append(kind + " completed")
		}
		now := time.Now().UTC()
		job.EndedAt = &now
		if target != "" {
			r.executed[target] = lastExecute{project: project, endedAt: now}
		}
	}()
	return &started, nil
}

// ForgetTarget drops a project's finished execute and validate jobs. Their
// results belong to the GitLab target they ran against and stay in state/.
func (r *Jobs) ForgetTarget(project string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, j := range r.byID {
		if j.Project == project && (j.Kind == "execute" || j.Kind == "validate") && j.Status != "running" {
			delete(r.byID, id)
		}
	}
}

// Append adds a timestamped line to the job log.
func (r *Jobs) Append(id, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.byID[id]; ok {
		j.append(line)
	}
}

// Step records the live state of one step of a job.
func (r *Jobs) Step(id string, s pipeline.Step) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.byID[id]; ok {
		j.setStep(s)
	}
}

// progress routes a pipeline run's log lines and step counters into job id.
func (r *Jobs) progress(id string) *pipeline.Progress {
	return &pipeline.Progress{
		Line: func(line string) { r.Append(id, line) },
		Step: func(s pipeline.Step) { r.Step(id, s) },
	}
}

// limitWait logs that job id waits for GitLab's request limit and shows it in
// the job until the wait is over.
func (r *Jobs) limitWait(id string) func(text string, wait time.Duration) {
	return func(text string, wait time.Duration) {
		slog.Warn(text)
		r.mu.Lock()
		defer r.mu.Unlock()
		if j, ok := r.byID[id]; ok {
			j.append(text)
			j.Waiting, j.waitingUntil = text, time.Now().Add(wait)
		}
	}
}

// Latest returns the most recently started job for a project, or nil.
func (r *Jobs) Latest(project string) *Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	var best *Job
	for _, j := range r.byID {
		if j.Project != project {
			continue
		}
		if best == nil || j.StartedAt.After(best.StartedAt) {
			best = j
		}
	}
	if best == nil {
		return nil
	}
	cp := *best
	if cp.Status != "running" || time.Now().After(cp.waitingUntil) {
		cp.Waiting = ""
	}
	cp.Log = append([]string(nil), best.Log...)
	cp.Steps = append([]pipeline.Step(nil), best.Steps...)
	return &cp
}
