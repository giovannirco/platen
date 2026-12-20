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

	platenID string // the job in Platen's history, once printed
	state    string // pending, canceled or aborted while there is no platenID
	message  string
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

func (s *Server) finish(j *job, state, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j.state, j.message = state, message
}

// localState is the state of a job that has not been printed. A job that
// waited too long for its document is aborted. s.mu must be held.
func (s *Server) localState(j *job) string {
	if j.state == "pending" && !j.received && time.Since(j.created) > documentTimeout {
		j.state, j.message = "aborted", "no document arrived"
	}
	return j.state
}

// state returns the IPP job state, its reasons and a message.
func (s *Server) state(j *job) (state string, reasons []string, message string) {
	s.mu.Lock()
	platenID := j.platenID
	if platenID == "" {
		state, message = s.localState(j), j.message
		if state == "pending" && j.received {
			state = "processing"
		}
	}
	s.mu.Unlock()
	if platenID != "" {
		rec, err := s.hub.Job(platenID)
		state, message = rec.State, rec.Message
		if err != nil || jobStates[state] == 0 {
			// Platen lost track of the job (it reports "unknown"); the printer
			// has long finished it.
			return "completed", []string{"job-completed-with-warnings"}, message
		}
	}
	reason := map[string]string{
		"pending": "job-queued", "held": "job-hold-until-specified", "processing": "job-printing", "stopped": "printer-stopped",
		"canceled": "job-canceled-by-user", "aborted": "aborted-by-system", "completed": "job-completed-successfully",
	}[state]
	if state == "pending" && platenID == "" {
		reason = "job-incoming"
	}
	return state, []string{reason}, message
}

// addJobAttributes writes a job's attributes; names limits them (nil is all).
func (s *Server) addJobAttributes(r *request, g *goipp.Attributes, j *job, names []string) {
	state, reasons, message := s.state(j)
	up := func(t time.Time) goipp.Integer { return goipp.Integer(max(int(t.Sub(s.started).Seconds()), 0) + 1) }
	all := goipp.Attributes{
		goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(j.id)),
		goipp.MakeAttr("job-uri", goipp.TagURI, goipp.String(r.printerURI()+"/"+strconv.Itoa(j.id))),
		goipp.MakeAttr("job-printer-uri", goipp.TagURI, goipp.String(r.printerURI())),
		goipp.MakeAttr("job-name", goipp.TagName, goipp.String(orDefault(j.name, "Untitled"))),
		goipp.MakeAttr("job-originating-user-name", goipp.TagName, goipp.String(orDefault(j.user, "anonymous"))),
		goipp.MakeAttr("job-state", goipp.TagEnum, goipp.Integer(jobStates[state])),
		goipp.MakeAttr("job-state-reasons", goipp.TagKeyword, goipp.String(reasons[0])),
		goipp.MakeAttr("job-printer-up-time", goipp.TagInteger, up(time.Now())),
		goipp.MakeAttr("time-at-creation", goipp.TagInteger, up(j.created)),
		goipp.MakeAttr("date-time-at-creation", goipp.TagDateTime, goipp.Time{Time: j.created}),
	}
	if message != "" {
		all = append(all, goipp.MakeAttr("job-state-message", goipp.TagText, goipp.String(truncate(message, 255))))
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
