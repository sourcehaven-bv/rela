package httpapi

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// Command jobs run a configured command in the background and keep its
// output, so a page can show the run and follow it live. The stream route
// /api/command/{id} ties a run to one HTTP response; a job outlives the
// request that started it.
//
//	POST /api/v1/_jobs?command={id}[&entity_id=|&list_id=|&view_id=]  start (201)
//	GET  /api/v1/_jobs/{job}[?after=N]                                the run so far
//	POST /api/v1/_jobs/{job}/_cancel                                  interrupt (204)
//
// A job is its starter's alone: every other caller gets the same 404 as for
// an unknown job. The id is 128 random bits and is never listed, so for the
// anonymous caller of open mode, who is one identity for everyone, the id
// is the capability. The start runs the same authorizer and builds the
// same stdin as the stream route.
//
// A job runs under the App's lifetime and at most jobMaxDuration; stopping
// the App interrupts every job. Jobs live in the process that started
// them: on another rela-server process the id answers the uniform 404.
// Kept jobs are bounded per identity and in all, oldest finished first.
//
// A job's progress wakes the live hub on the job's topic (live_wakes.go);
// a job subscription learns the topic from its own 200 replay, so only the
// owner's subscriptions are replayed.

const (
	jobsSegment = "_jobs"
	jobsPath    = "/api/v1/" + jobsSegment
	// jobMaxLines is the tail window a job keeps; older lines only count
	// in dropped. It matches log@1's window.
	jobMaxLines = 1000
	// jobMaxLineBytes cuts a longer output line.
	jobMaxLineBytes = 4 << 10
	// jobMaxFiles caps the files one run may list.
	jobMaxFiles = 50
	// jobMaxRunningPerOwner and jobMaxRunning bound the commands running
	// as jobs, per identity and in all.
	jobMaxRunningPerOwner = 4
	jobMaxRunning         = 32
	// jobKeep is how long a finished job stays readable.
	jobKeep = 15 * time.Minute
	// jobMaxDuration is the longest a job may run before it is interrupted.
	jobMaxDuration = 30 * time.Minute
	// jobMaxKeptPerOwner and jobMaxKept bound the jobs kept, running or
	// finished, per identity and in all.
	jobMaxKeptPerOwner = 8
	jobMaxKept         = 64
	// jobIDBytes is the random part of a job id.
	jobIDBytes = 16
)

// jobWaker returns the function that wakes the live subscriptions of a job
// of a. A free function, not a method, so App's method set does not grow.
func jobWaker(a *App) func(id string) {
	return func(id string) {
		if a.live != nil {
			a.live.wake(jobTopic(id))
		}
	}
}

// jobExecPrefix names a job's entry in runningCommands; the stream route
// does not take a client exec_id with it, so a stream cannot replace a job's
// entry.
const jobExecPrefix = "job-"

// jobTopic is the wake topic of command job id.
func jobTopic(id string) string { return "j:" + id }

// validJobID reports whether s has the shape of a job id: base64url of
// jobIDBytes bytes.
func validJobID(s string) bool {
	if len(s) != base64.RawURLEncoding.EncodedLen(jobIDBytes) {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil
}

// JobView is the wire form of a job.
type JobView struct {
	ID      string   `json:"id"`
	Command string   `json:"command"`
	Label   string   `json:"label"`
	Lines   []string `json:"lines"`
	// Dropped counts the lines before Lines: past the kept window, or before
	// the `after` a read asked for. Next is the `after` that reads only the
	// lines that come next.
	Dropped int       `json:"dropped"`
	Next    int       `json:"next"`
	Done    bool      `json:"done"`
	Success bool      `json:"success"`
	Error   string    `json:"error,omitempty"`
	Files   []JobFile `json:"files,omitempty"`
}

// JobFile is a file a run listed. Token is empty when the server would not
// serve it; it is fetched from /api/command-file/{token}.
type JobFile struct {
	Label string `json:"label"`
	Token string `json:"token,omitempty"`
}

// commandJob is one job. Its fields after mu change while it runs.
type commandJob struct {
	id      string
	command string
	label   string
	owner   principal.Principal
	cancel  context.CancelFunc

	mu      sync.Mutex
	lines   []string
	dropped int
	files   []JobFile
	done    bool
	success bool
	errText string
	ended   time.Time
}

// view is the job's wire form with the lines after line number after (0
// for every kept line).
func (j *commandJob) view(after int) JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	next := j.dropped + len(j.lines)
	from := min(max(after-j.dropped, 0), len(j.lines))
	return JobView{
		ID: j.id, Command: j.command, Label: j.label, Lines: append([]string{}, j.lines[from:]...),
		Dropped: j.dropped + from, Next: next, Done: j.done, Success: j.success, Error: j.errText,
		Files: append([]JobFile(nil), j.files...),
	}
}

// add records one message of the run.
func (j *commandJob) add(msg CommandMessage) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch msg.Type {
	case "file":
		if len(j.files) < jobMaxFiles {
			j.files = append(j.files, JobFile{Label: msg.Label, Token: msg.Token})
		}
		return
	case "error":
		j.errText = keepEnd(msg.Text, commandErrorMaxBytes)
		j.addLineLocked("Error: " + msg.Text)
	default:
		j.addLineLocked(msg.Text)
	}
}

// addLineLocked keeps the lines of line. It clones each one, so a kept line
// does not hold on to the longer text it was cut from.
func (j *commandJob) addLineLocked(line string) {
	for l := range strings.SplitSeq(line, "\n") {
		j.lines = append(j.lines, strings.Clone(keepStart(l, jobMaxLineBytes)))
	}
	if over := len(j.lines) - jobMaxLines; over > 0 {
		j.dropped += over
		j.lines = append(j.lines[:0:0], j.lines[over:]...)
	}
}

func (j *commandJob) finish(ok bool, at time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.done, j.success, j.ended = true, ok, at
}

// commandJobs holds the jobs of one App. stop closes stopped, which ends
// every job's context.
type commandJobs struct {
	// wake tells the live hub a job moved. Nil: no live views.
	wake     func(id string)
	now      func() time.Time
	stopped  chan struct{}
	stopOnce sync.Once

	mu   sync.Mutex
	jobs map[string]*commandJob
}

func newCommandJobs(wake func(id string)) *commandJobs {
	return &commandJobs{wake: wake, now: time.Now, stopped: make(chan struct{}), jobs: map[string]*commandJob{}}
}

// stop interrupts every running job; no job starts after it.
func (js *commandJobs) stop() { js.stopOnce.Do(func() { close(js.stopped) }) }

// isStopped reports whether stop ran.
func (js *commandJobs) isStopped() bool {
	select {
	case <-js.stopped:
		return true
	default:
		return false
	}
}

// runContext is the context a new job runs under: detached from the
// request that starts it, ended by stop or after jobMaxDuration.
func (js *commandJobs) runContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), jobMaxDuration)
	go func() {
		select {
		case <-js.stopped:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

var errJobsBusy = errors.New("too many running jobs")

// add registers a new job, or refuses it when the running caps are reached
// or the App stopped. It drops finished jobs past jobKeep, then the oldest
// finished jobs while the kept caps are reached.
func (js *commandJobs) add(j *commandJob) error {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.isStopped() {
		return errJobsBusy
	}
	js.pruneLocked()
	running, mine := 0, 0
	for _, other := range js.jobs {
		if other.isDone() {
			continue
		}
		running++
		if other.owner.SameIdentity(j.owner) {
			mine++
		}
	}
	if running >= jobMaxRunning || mine >= jobMaxRunningPerOwner {
		return errJobsBusy
	}
	js.evictLocked(func(o *commandJob) bool { return o.owner.SameIdentity(j.owner) }, jobMaxKeptPerOwner)
	js.evictLocked(func(*commandJob) bool { return true }, jobMaxKept)
	js.jobs[j.id] = j
	return nil
}

// pruneLocked drops finished jobs past jobKeep. Called with js.mu held.
func (js *commandJobs) pruneLocked() {
	now := js.now()
	for id, j := range js.jobs {
		if done, ended := j.ended0(); done && now.Sub(ended) > jobKeep {
			delete(js.jobs, id)
		}
	}
}

// evictLocked drops the oldest finished jobs that match until fewer than
// limit match. Called with js.mu held.
func (js *commandJobs) evictLocked(match func(*commandJob) bool, limit int) {
	for {
		n, oldest := 0, ""
		var at time.Time
		for id, j := range js.jobs {
			if !match(j) {
				continue
			}
			n++
			if done, ended := j.ended0(); done && (oldest == "" || ended.Before(at)) {
				oldest, at = id, ended
			}
		}
		if n < limit || oldest == "" {
			return
		}
		delete(js.jobs, oldest)
	}
}

func (j *commandJob) isDone() bool {
	done, _ := j.ended0()
	return done
}

func (j *commandJob) ended0() (done bool, ended time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done, j.ended
}

// get returns the job id when caller owns it.
func (js *commandJobs) get(id string, caller principal.Principal) *commandJob {
	js.mu.Lock()
	defer js.mu.Unlock()
	js.pruneLocked()
	j := js.jobs[id]
	if j == nil || !j.owner.SameIdentity(caller) {
		return nil
	}
	return j
}

func (js *commandJobs) changed(id string) {
	if js.wake != nil {
		js.wake(id)
	}
}

func newJobID() string {
	raw := make([]byte, jobIDBytes)
	if _, err := rand.Read(raw); err != nil {
		// coverage-ignore: crypto/rand does not fail on supported platforms.
		panic("jobs: job id: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// handleV1Jobs serves the job routes.
//
//archplan:auth=authz
func (h *commandHandler) handleV1Jobs(w http.ResponseWriter, r *http.Request) {
	if h.jobs == nil {
		writeV1Error(w, r, http.StatusNotFound, "not_found", "Not found", "")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, jobsPath), "/")
	parts := strings.Split(rest, "/")
	switch {
	case rest == "":
		if allowMethod(w, r, http.MethodPost) {
			h.startJob(w, r)
		}
	case len(parts) == 1 && validJobID(parts[0]):
		if allowMethod(w, r, http.MethodGet) {
			h.readJob(w, r, parts[0])
		}
	case len(parts) == 2 && validJobID(parts[0]) && parts[1] == "_cancel":
		if allowMethod(w, r, http.MethodPost) {
			h.cancelJob(w, r, parts[0])
		}
	default:
		writeV1Error(w, r, http.StatusNotFound, "not_found", "Not found", "")
	}
}

// startJob starts a command as a job. The job runs detached from r, under
// the jobs' own lifetime (runContext), because it outlives the request.
//
//nolint:contextcheck // a job outlives the request that starts it; runContext bounds it instead
func (h *commandHandler) startJob(w http.ResponseWriter, r *http.Request) {
	commandID := r.URL.Query().Get("command")
	s := h.schema()
	cmd, ok := s.Cfg.Commands[commandID]
	if !ok {
		writeV1Error(w, r, http.StatusNotFound, "command_not_found", "Unknown command", commandID)
		return
	}
	if authz := h.authorizer(); !authz.Authorize(r.Context(), cmd) {
		if off, isOff := authz.(commandRefusal); isOff {
			errType, detail := off.refusal()
			writeV1Error(w, r, http.StatusForbidden, errType, "Commands are turned off", detail)
			return
		}
		writeV1Error(w, r, http.StatusForbidden, "forbidden", commandDenyReason, "")
		return
	}
	input, ok := h.buildCommandInput(w, r, s, cmd, commandID)
	if !ok {
		return
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		writeInternalJSONError(w, r, "Failed to build input", err)
		return
	}
	owner := principal.From(r.Context())
	ctx, cancel := h.jobs.runContext()
	j := &commandJob{id: newJobID(), command: commandID, label: commandLabel(commandID, cmd), owner: owner,
		cancel: cancel}
	if err := h.jobs.add(j); err != nil {
		cancel()
		writeV1Error(w, r, http.StatusTooManyRequests, "too_many_jobs", "Too many commands are running",
			"wait for a running command to end")
		return
	}
	run := commandRun{
		cmd: cmd, commandID: commandID, input: input, inputJSON: inputJSON,
		execID: jobExecPrefix + j.id, owner: owner, runKey: newRunKey(),
	}
	go func() {
		defer cancel()
		ok := h.runCommand(ctx, run, func(msg CommandMessage) {
			j.add(msg)
			h.jobs.changed(j.id)
		})
		j.finish(ok, h.jobs.now())
		h.jobs.changed(j.id)
		slog.Debug("jobs: command job ended", "command", commandID, "success", ok)
	}()
	writeV1JSON(w, http.StatusCreated, j.view(0))
}

// commandLabel is the label a command shows: its own, else its id.
func commandLabel(id string, cmd CommandConfig) string {
	if cmd.Label != "" {
		return cmd.Label
	}
	return id
}

func (h *commandHandler) readJob(w http.ResponseWriter, r *http.Request, id string) {
	j := h.jobs.get(id, principal.From(r.Context()))
	if j == nil {
		writeV1Error(w, r, http.StatusNotFound, "job_not_found", "No such job",
			"jobs live in the server process that started them")
		return
	}
	after, err := strconv.Atoi(cmp.Or(r.URL.Query().Get("after"), "0"))
	if err != nil || after < 0 {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_after", "after must be a line number", "")
		return
	}
	recordWake(r.Context(), jobTopic(id))
	writeV1JSON(w, http.StatusOK, j.view(after))
}

func (h *commandHandler) cancelJob(w http.ResponseWriter, r *http.Request, id string) {
	j := h.jobs.get(id, principal.From(r.Context()))
	if j == nil {
		writeV1Error(w, r, http.StatusNotFound, "job_not_found", "No such job", "")
		return
	}
	j.cancel()
	w.WriteHeader(http.StatusNoContent)
}
