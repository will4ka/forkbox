package daemon

import (
	"context"
	"encoding/json"
	"time"

	"forklient/internal/api"
)

// job is the stored state of one asynchronous operation.
type job struct {
	ID       string
	Kind     string
	State    string
	Progress *api.Progress
	Result   json.RawMessage
	Error    string
	Created  time.Time
}

func (d *Daemon) newJob(kind string) *job {
	id, err := randomHex(4)
	if err != nil {
		id = "00000000"
	}
	j := &job{ID: "j-" + id, Kind: kind, State: api.JobRunning, Created: time.Now()}
	d.mu.Lock()
	for key, old := range d.jobs {
		if old.State != api.JobRunning && time.Since(old.Created) > jobRetention {
			delete(d.jobs, key)
		}
	}
	d.jobs[j.ID] = j
	d.mu.Unlock()
	return j
}

func (d *Daemon) progress(j *job, p api.Progress) {
	d.mu.Lock()
	j.Progress = &p
	d.mu.Unlock()
	d.hub.Publish(api.EventProgress, api.JobProgress{JobID: j.ID, Progress: p})
}

func (d *Daemon) done(j *job, result any) {
	var raw json.RawMessage
	if result != nil {
		if buf, err := json.Marshal(result); err == nil {
			raw = buf
		}
	}
	d.mu.Lock()
	j.State = api.JobDone
	j.Result = raw
	snap := d.jobSnapshotLocked(j)
	d.mu.Unlock()
	d.hub.Publish(api.EventJob, snap)
}

func (d *Daemon) fail(j *job, err error) {
	d.mu.Lock()
	j.State = api.JobError
	if err != nil {
		j.Error = err.Error()
	}
	snap := d.jobSnapshotLocked(j)
	d.mu.Unlock()
	d.hub.Publish(api.EventJob, snap)
}

func (d *Daemon) jobSnapshotLocked(j *job) api.Job {
	out := api.Job{ID: j.ID, Kind: j.Kind, State: j.State, Error: j.Error}
	if j.Progress != nil {
		p := *j.Progress
		out.Progress = &p
	}
	if len(j.Result) > 0 {
		out.Result = append(json.RawMessage(nil), j.Result...)
	}
	return out
}

// Job returns a snapshot of one job.
func (d *Daemon) Job(ctx context.Context, id string) (api.Job, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	j, ok := d.jobs[id]
	if !ok {
		return api.Job{}, api.Fail(api.CodeNotFound, nil, "job %q not found", id)
	}
	return d.jobSnapshotLocked(j), nil
}
