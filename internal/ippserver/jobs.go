package ippserver

import (
	"sort"
	"strconv"
	"time"

	"github.com/OpenPrinting/goipp"

	"github.com/giovannirco/platen/internal/hub"
)

// maxJobs bounds the jobs the server remembers; the oldest are forgotten first.
// Platen's own history keeps them for longer.
const maxJobs = 500

// documentTimeout is how long a job from Create-Job waits for its document.
const documentTimeout = 5 * time.Minute

// job is an IPP job. Until its document is printed it lives only here; then
// its state is the state of the job in Platen's history.
type job struct {
	id       int
	printer  string
	name     string
	user     string
	created  time.Time
	template hub.PrintRequest // from Create-Job, used by Send-Document
	received bool             // Send-Document has started
	printing bool             // the document is on its way to the printer

	platenID string // the job in Platen's history, once printed
	state    string // pending, canceled or aborted while there is no platenID
	message  string
	finished time.Time
}

// jobStates are the IPP job-state values.
var jobStates = map[string]int{"pending": 3, "held": 4, "processing": 5, "stopped": 6, "canceled": 7, "aborted": 8, "completed": 9}

func (s *Server) add(j *job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	j.id = s.nextID
	s.jobs[j.id] = j
	if len(s.jobs) > maxJobs {
		oldest := j.id
		for id := range s.jobs {
			oldest = min(oldest, id)
		}
		delete(s.jobs, oldest)
	}
}

// list returns the printer's jobs, newest first.
func (s *Server) list(printer string) []*job {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*job
	for _, j := range s.jobs {
		if j.printer == printer {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].id > out[b].id })
	return out
}

func (s *Server) lookup(r *request) (*job, error) {
	id, ok := r.jobID()
	if !ok {
		return nil, fail(goipp.StatusErrorBadRequest, "the request names no job (job-id or job-uri)")
	}
	s.mu.Lock()
	j := s.jobs[id]
	s.mu.Unlock()
	if j == nil || j.printer != r.printer {
		return nil, fail(goipp.StatusErrorNotFound, "there is no job %d on %s", id, r.printer)
	}
	return j, nil
}

// startPrinting claims a job for the printer, unless it was canceled while its
// document arrived.
func (s *Server) startPrinting(j *job) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	j.printing = j.state != "canceled"
	return j.printing
}

// finish ends a job that is not printed; a job that has ended stays as it is.
func (s *Server) finish(j *job, state, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !j.finished.IsZero() {
		return
	}
	j.state, j.message, j.finished = state, message, time.Now()
}

// localState is the state of a job that has not been printed. A job that
// waited too long for its document is aborted. s.mu must be held.
func (s *Server) localState(j *job) string {
	if j.state == "pending" && !j.received && time.Since(j.created) > documentTimeout {
		j.state, j.message, j.finished = "aborted", "no document arrived", time.Now()
	}
	return j.state
}

// status is how a job stands.
type status struct {
	state   string
	reason  string
	message string
	// processing and completed are when the job reached those states, or zero.
	processing, completed time.Time
}

func (st status) done() bool { return jobStates[st.state] >= 7 }

// status returns the job's IPP state, from Platen's history once it is printed.
func (s *Server) status(j *job) status {
	s.mu.Lock()
	platenID := j.platenID
	st := status{state: s.localState(j), message: j.message, completed: j.finished}
	if st.state == "pending" && j.received {
		st.state = "processing"
	}
	s.mu.Unlock()
	if platenID != "" {
		rec, err := s.hub.Job(platenID)
		st = status{state: rec.State, message: rec.Message, processing: rec.CreatedAt}
		if err != nil || jobStates[st.state] == 0 {
			st.state, st.reason = "completed", "job-completed-with-warnings"
		}
		if st.done() {
			st.completed = rec.UpdatedAt
		}
	}
	if st.reason == "" {
		st.reason = map[string]string{
			"pending": "job-queued", "held": "job-hold-until-specified", "processing": "job-printing", "stopped": "printer-stopped",
			"canceled": "job-canceled-by-user", "aborted": "aborted-by-system", "completed": "job-completed-successfully",
		}[st.state]
	}
	if st.state == "pending" && platenID == "" {
		st.reason = "job-incoming"
	}
	return st
}

// addJobAttributes writes a job's attributes; names limits them (nil is all).
func (s *Server) addJobAttributes(r *request, g *goipp.Attributes, j *job, names []string) {
	st := s.status(j)
	up := func(t time.Time) goipp.Integer { return goipp.Integer(max(int(t.Sub(s.started).Seconds()), 0) + 1) }
	upOrNone := func(name string, t time.Time) goipp.Attribute {
		if t.IsZero() {
			return goipp.MakeAttr(name, goipp.TagNoValue, goipp.Void{})
		}
		return goipp.MakeAttr(name, goipp.TagInteger, up(t))
	}
	all := goipp.Attributes{
		goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(j.id)),
		goipp.MakeAttr("job-uri", goipp.TagURI, goipp.String(r.printerURI()+"/"+strconv.Itoa(j.id))),
		goipp.MakeAttr("job-printer-uri", goipp.TagURI, goipp.String(r.printerURI())),
		goipp.MakeAttr("job-name", goipp.TagName, goipp.String(orDefault(j.name, "Untitled"))),
		goipp.MakeAttr("job-originating-user-name", goipp.TagName, goipp.String(orDefault(j.user, "anonymous"))),
		goipp.MakeAttr("job-state", goipp.TagEnum, goipp.Integer(jobStates[st.state])),
		goipp.MakeAttr("job-state-reasons", goipp.TagKeyword, goipp.String(st.reason)),
		goipp.MakeAttr("job-printer-up-time", goipp.TagInteger, up(time.Now())),
		goipp.MakeAttr("time-at-creation", goipp.TagInteger, up(j.created)),
		upOrNone("time-at-processing", st.processing),
		upOrNone("time-at-completed", st.completed),
		goipp.MakeAttr("date-time-at-creation", goipp.TagDateTime, goipp.Time{Time: j.created}),
	}
	if st.message != "" {
		all = append(all, goipp.MakeAttr("job-state-message", goipp.TagText, goipp.String(truncate(st.message, 255))))
	}
	for _, a := range all {
		if names == nil || contains(names, a.Name) {
			g.Add(a)
		}
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
