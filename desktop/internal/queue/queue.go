// Package queue is the persisted download queue (C6-R1): one job per previewed release,
// one row per track, one job running at a time. The UI polls Snapshot; nothing is pushed.
package queue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/export"
	"github.com/anandprtp/Antra/desktop/internal/fsutil"
	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

// Pause reasons.
const (
	ReasonRestored   = "restored"
	ReasonUser       = "user"
	ReasonSignIn     = "sign_in"
	ReasonDailyLimit = "daily_limit"
	ReasonUnreadable = "unreadable"
	ReasonNoLibrary  = "no_library"
)

// SnapshotRows is how many rows a job that is not running carries in a snapshot.
const SnapshotRows = 50

// Work is what the runner gets: the rows still to download, in release order.
type Work struct {
	JobID    string
	Tracks   []meta.Track
	Complete bool        // the whole release (playlist renumber/prune may run)
	Prior    []job.Prior // rows of the release saved earlier (resume, retry): the playlist end sees them too
	// PriorFailed counts rows of the release that failed earlier (auto prune then only reports).
	PriorFailed int
	NoAutoPrune bool            // the job lost rows (Dismiss): orphans are only reported
	Settings    json.RawMessage // the Settings value the job was enqueued with (Review Focus 5)
}

// Runner downloads one job; it must stop when ctx is cancelled.
type Runner func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary

// Snapshot is what DownloadStatus returns.
type Snapshot struct {
	Paused  bool       `json:"paused"`
	Reason  string     `json:"reason"`
	ResetAt *time.Time `json:"reset_at"`
	Jobs    []JobView  `json:"jobs"`
}

type Counts struct {
	Done    int `json:"done"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
	Total   int `json:"total"`
}

type JobView struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Art       string         `json:"art"`
	Kind      string         `json:"kind"` // track, album, playlist, podcast, ...
	Link      string         `json:"link"`
	Origin    string         `json:"origin"` // "" (the user) or e.g. "autosync"
	State     string         `json:"state"`
	Counts    Counts         `json:"counts"`
	Rows      []RowView      `json:"rows"`
	MoreRows  int            `json:"more_rows"`
	Sources   map[string]int `json:"sources"` // saved rows per source, all rows (not only the ones sent)
	Summary   *job.Summary   `json:"summary"`
	OrphanSet string         `json:"orphan_set"`
}

type RowView struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Artist  string   `json:"artist"`
	State   string   `json:"state"`
	Kind    string   `json:"kind"`
	Err     string   `json:"err"`
	Notes   []string `json:"notes"`
	Tried   []string `json:"tried"` // a failed row: "<service>[:<quality>]: <why>" per source tried
	Done    int64    `json:"done"`
	Total   int64    `json:"total"`
	Quality string   `json:"quality"`
	Source  string   `json:"source"`
	File    string   `json:"file"` // basename only; the path stays in Go
}

type row struct {
	Track   meta.Track `json:"track"`
	State   string     `json:"state"`
	Kind    string     `json:"kind,omitempty"`
	Err     string     `json:"err,omitempty"`
	Notes   []string   `json:"notes,omitempty"`
	Tried   []string   `json:"tried,omitempty"`
	Quality string     `json:"quality,omitempty"`
	Source  string     `json:"source,omitempty"`
	Path    string     `json:"path,omitempty"`
	Part    string     `json:"part,omitempty"` // a cancelled row's kept .part: deleted when the row is dismissed or cleared
	done    int64      // byte progress: not a state change, never saved
	total   int64
}

type jobRec struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Art       string          `json:"art"`
	Kind      string          `json:"kind"`
	Link      string          `json:"link,omitempty"`
	Origin    string          `json:"origin,omitempty"`
	State     string          `json:"state"`
	Complete  bool            `json:"complete"`
	Settings  json.RawMessage `json:"settings"`
	Prior     []job.Prior     `json:"prior,omitempty"` // saved rows of the release moved out by Retry
	Lost      bool            `json:"lost,omitempty"`  // a row was dismissed: its old copy is not ours to auto-delete
	Rows      []*row          `json:"rows"`
	Summary   *job.Summary    `json:"summary,omitempty"`
	OrphanSet string          `json:"orphan_set,omitempty"`
}

type file struct {
	Paused  bool       `json:"paused"`
	Reason  string     `json:"reason"`
	ResetAt *time.Time `json:"reset_at,omitempty"`
	Jobs    []*jobRec  `json:"jobs"`
}

// NewJob is one release to enqueue.
type NewJob struct {
	Name, Art, Kind, Link, Origin string
	Tracks                        []meta.Track
	Complete                      bool // the whole release (playlist renumber/prune may run)
	Settings                      json.RawMessage
}

// Finished is what the Finished hook gets after a job's end is saved (history, C7-R11).
type Finished struct {
	JobID, Name, Art, Kind, Link, Origin string
	Sources                              map[string]int // row Source -> count
	FirstErr                             string         // the first failed row's failure kind (its error text when it has none), in release order
	Summary                              job.Summary
}

// Queue is safe for concurrent use.
type Queue struct {
	// RegisterOrphans stores the playlist orphan paths of a finished job and returns an
	// opaque id for the UI; nil gives "".
	RegisterOrphans func(paths []string) string
	// Finished is called after a job's end is saved.
	Finished func(Finished)
	// NewSettings gives the current Settings for a retry job; nil reuses the original job's.
	NewSettings func() json.RawMessage

	path      string
	run       Runner
	write     func(path string, b []byte) error
	saveDelay time.Duration

	mu sync.Mutex
	f  file
	// Saving: row events only mark dirty (saved at most every saveDelay); state changes marshal
	// at once. One writer goroutine does the fsynced write outside mu, always the newest bytes.
	readOnly bool // queue.json could not be read: never write over it
	dirty    bool
	timer    *time.Timer
	pending  []byte
	pseq     uint64 // newest marshalled
	wseq     uint64 // newest written
	wsig     chan struct{}
	wdone    *sync.Cond
	running  string // job id
	cancel   context.CancelFunc
	pumping  bool
	idle     *sync.Cond
}

// orphanPaths reads the playlist orphan paths of a summary (a var so tests can swap it).
var orphanPaths = func(s job.Summary) []string { return s.OrphanPaths }

// Open loads path (a corrupt file is kept as path+".corrupt" and the queue starts empty).
// A restored queue with work left is paused with reason "restored" (C6-R2).
func Open(path string, run Runner) *Queue {
	q := &Queue{path: path, run: run, write: fsutil.WriteAtomic, saveDelay: time.Second}
	q.idle = sync.NewCond(&q.mu)
	q.wdone = sync.NewCond(&q.mu)
	q.wsig = make(chan struct{}, 1)
	go q.writer()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) { // locked or unreadable: keep it, never replace it
		log.Printf("queue.json could not be read, downloads are off until restart: %v", err)
		q.readOnly = true
		q.f.Paused, q.f.Reason = true, ReasonUnreadable
		return q
	}
	if err == nil {
		if err := json.Unmarshal(b, &q.f); err != nil {
			log.Printf("queue.json unreadable, starting empty: %v", err)
			os.Rename(path, path+".corrupt")
			q.f = file{}
		}
	}
	pending := false
	for _, j := range q.f.Jobs {
		j.OrphanSet = "" // orphan sets live in memory (internal/orphans): after a restart they are gone
		if j.State == "running" {
			j.State = "queued"
		}
		for _, r := range j.Rows {
			if r.State == "running" {
				r.State = "queued"
			}
		}
		if j.State == "queued" {
			pending = true
		}
	}
	if pending {
		q.f.Paused, q.f.Reason = true, ReasonRestored
		q.saveLocked()
	}
	return q
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// saveLocked marshals now and hands the bytes to the writer (state changes).
func (q *Queue) saveLocked() {
	if q.readOnly {
		return
	}
	q.dirty = false
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
	b, err := json.Marshal(q.f)
	if err != nil {
		log.Printf("queue.json not saved: %v", err)
		return
	}
	q.pending, q.pseq = b, q.pseq+1
	select {
	case q.wsig <- struct{}{}:
	default:
	}
}

// dirtyLocked schedules a save within saveDelay (row events).
func (q *Queue) dirtyLocked() {
	if q.readOnly || q.dirty {
		return
	}
	q.dirty = true
	q.timer = time.AfterFunc(q.saveDelay, func() {
		q.mu.Lock()
		if q.dirty {
			q.saveLocked()
		}
		q.mu.Unlock()
	})
}

func (q *Queue) writer() {
	for range q.wsig {
		q.mu.Lock()
		b, seq := q.pending, q.pseq
		q.pending = nil
		q.mu.Unlock()
		if b == nil {
			continue
		}
		if err := q.write(q.path, b); err != nil {
			log.Printf("queue.json not saved: %v", err)
		}
		q.mu.Lock()
		q.wseq = max(q.wseq, seq)
		q.wdone.Broadcast()
		q.mu.Unlock()
	}
}

// Close saves anything pending and waits until it is on disk (app shutdown).
func (q *Queue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.dirty {
		q.saveLocked()
	}
	for q.wseq < q.pseq {
		q.wdone.Wait()
	}
}

// Add enqueues one job and starts it unless the queue is paused or busy.
func (q *Queue) Add(name, art, kind string, tracks []meta.Track, complete bool, settings json.RawMessage) (string, error) {
	return q.AddJob(NewJob{Name: name, Art: art, Kind: kind, Tracks: tracks, Complete: complete, Settings: settings})
}

// AddJob enqueues one job and starts it unless the queue is paused or busy.
func (q *Queue) AddJob(n NewJob) (string, error) { return q.add(n, nil, false) }

func (q *Queue) add(n NewJob, prior []job.Prior, lost bool) (string, error) {
	if len(n.Tracks) == 0 {
		return "", errors.New("no tracks selected")
	}
	q.mu.Lock()
	ro := q.readOnly
	q.mu.Unlock()
	if ro {
		return "", errors.New("the download list could not be read. Restart Antra and try again")
	}
	j := &jobRec{ID: newID(), Name: n.Name, Art: n.Art, Kind: n.Kind, Link: n.Link, Origin: n.Origin, State: "queued",
		Complete: n.Complete, Settings: n.Settings, Prior: prior, Lost: lost}
	for _, t := range n.Tracks {
		j.Rows = append(j.Rows, &row{Track: t, State: "queued"})
	}
	q.mu.Lock()
	q.f.Jobs = append(q.f.Jobs, j)
	q.saveLocked()
	q.mu.Unlock()
	q.pump()
	return j.ID, nil
}

// pump starts the loop that runs queued jobs one at a time, if it is not running.
func (q *Queue) pump() {
	q.mu.Lock()
	if q.pumping {
		q.mu.Unlock()
		return
	}
	q.pumping = true
	q.mu.Unlock()
	go q.loop()
}

func (q *Queue) loop() {
	for {
		q.mu.Lock()
		var j *jobRec
		if !q.f.Paused {
			for _, c := range q.f.Jobs {
				if c.State == "queued" {
					j = c
					break
				}
			}
		}
		if j == nil {
			q.pumping = false
			q.idle.Broadcast()
			q.mu.Unlock()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		q.running, q.cancel = j.ID, cancel
		j.State = "running"
		w := Work{JobID: j.ID, Settings: j.Settings, Complete: j.Complete, Prior: append([]job.Prior(nil), j.Prior...), NoAutoPrune: j.Lost}
		for _, r := range j.Rows {
			switch {
			case r.State == "queued":
				w.Tracks = append(w.Tracks, r.Track)
			case (r.State == "done" || r.State == "skipped") && r.Path != "":
				w.Prior = append(w.Prior, job.Prior{Track: r.Track, Path: r.Path})
			case r.State == "failed":
				w.PriorFailed++
			}
		}
		q.saveLocked()
		q.mu.Unlock()

		var sum job.Summary
		if len(w.Tracks) > 0 {
			sum = q.run(ctx, w, func(e job.RowEvent) { q.event(j, e) })
		}
		cancel()

		q.mu.Lock()
		q.running, q.cancel = "", nil
		if sum.NoLibrary { // nothing ran: the job waits as it was until the folder is back (I3)
			if j.State == "running" {
				j.State = "queued"
			}
			q.f.Paused, q.f.Reason, q.f.ResetAt = true, ReasonNoLibrary, nil
			q.saveLocked()
			q.mu.Unlock()
			continue
		}
		for old, nw := range sum.Moved { // renumbered files: the rows keep the real name (a later retry's Prior)
			for _, r := range j.Rows {
				if r.Path == old {
					r.Path = nw
				}
			}
			for i := range j.Prior {
				if j.Prior[i].Path == old {
					j.Prior[i].Path = nw
				}
			}
		}
		j.Summary = &sum
		if j.State == "running" {
			j.State = "done"
		}
		if sum.Cancelled && j.State != "stopped" { // cancelled from outside the queue
			j.State = "stopped"
		}
		if paths := orphanPaths(sum); len(paths) > 0 && q.RegisterOrphans != nil {
			j.OrphanSet = q.RegisterOrphans(paths)
		}
		switch { // a known stop pauses the queue so the next job does not run into it (Review Focus 2)
		case sum.SignedOut:
			q.f.Paused, q.f.Reason, q.f.ResetAt = true, ReasonSignIn, nil
		case sum.Reset != nil:
			q.f.Paused, q.f.Reason, q.f.ResetAt = true, ReasonDailyLimit, sum.Reset
		}
		q.saveLocked()
		done := q.Finished
		fin := Finished{JobID: j.ID, Name: j.Name, Art: j.Art, Kind: j.Kind, Link: j.Link, Origin: j.Origin,
			Sources: map[string]int{}, Summary: sum}
		for _, r := range j.Rows {
			if r.Source != "" && r.State == "done" { // a cancelled or failed row saved nothing from its source
				fin.Sources[r.Source]++
			}
			if r.State == "failed" && fin.FirstErr == "" {
				// the failure KIND ("no_source"), which History turns into a sentence; its raw text
				// would only ever show as "Something went wrong" (BUG-AMZ-MSG-1)
				fin.FirstErr = r.Kind
				if fin.FirstErr == "" {
					fin.FirstErr = r.Err
				}
			}
		}
		q.mu.Unlock()
		if done != nil && len(w.Tracks) > 0 {
			done(fin)
		}
	}
}

var stateOf = map[string]string{"waiting": "queued", "downloading": "running", "done": "done", "skipped": "skipped", "failed": "failed"}

// event applies one row event to that row only (by RowID, BUG-ROW-1).
func (q *Queue) event(j *jobRec, e job.RowEvent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, r := range j.Rows {
		if r.Track.RowID != e.RowID {
			continue
		}
		st := stateOf[e.State]
		if st == "" {
			return
		}
		changed := st != r.State
		r.State, r.done, r.total = st, e.Done, e.Total
		if e.Kind != "" || st == "failed" {
			r.Kind, r.Err, r.Tried = e.Kind, e.Err, e.Tried
		}
		if len(e.Notes) > 0 {
			r.Notes = e.Notes
		}
		if e.Result != nil {
			r.Quality, r.Source, r.Path, r.Part = e.Result.Format, e.Result.Source, e.Result.Path, e.Result.Part
			changed = true
		}
		if changed { // byte progress is not saved
			q.dirtyLocked()
		}
		return
	}
}

// Snapshot: the running job carries every row, the others their first 50 plus every failed row (Review Focus 3).
func (q *Queue) Snapshot() Snapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := Snapshot{Paused: q.f.Paused, Reason: q.f.Reason, ResetAt: q.f.ResetAt, Jobs: []JobView{}}
	for _, j := range q.f.Jobs {
		v := JobView{ID: j.ID, Name: j.Name, Art: j.Art, Kind: j.Kind, Link: j.Link, Origin: j.Origin, State: j.State, Summary: j.Summary, OrphanSet: j.OrphanSet, Rows: []RowView{}, Sources: map[string]int{}}
		v.Counts.Total = len(j.Rows)
		for i, r := range j.Rows {
			switch r.State {
			case "done":
				v.Counts.Done++
				if r.Source != "" {
					v.Sources[r.Source]++
				}
			case "skipped":
				v.Counts.Skipped++
			case "failed":
				v.Counts.Failed++
			}
			if j.ID != q.running && i >= SnapshotRows && r.State != "failed" { // failed rows always go out (retry, dismiss)
				v.MoreRows++
				continue
			}
			v.Rows = append(v.Rows, RowView{ID: rowKey(j, r), Title: r.Track.Title, Artist: r.Track.Artist, State: r.State,
				Kind: r.Kind, Err: r.Err, Notes: r.Notes, Tried: r.Tried, Done: r.done, Total: r.total, Quality: r.Quality, Source: r.Source,
				File: base(r.Path)})
		}
		s.Jobs = append(s.Jobs, v)
	}
	return s
}

// rowKey is the row id the UI sees: unique across jobs, even when one release is queued twice.
func rowKey(j *jobRec, r *row) string { return j.ID + ":" + r.Track.RowID }

func base(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (q *Queue) findLocked(id string) (*jobRec, int) {
	jid, rid, ok := strings.Cut(id, ":")
	if !ok {
		return nil, -1
	}
	for _, j := range q.f.Jobs {
		if j.ID == jid {
			for i, r := range j.Rows {
				if r.Track.RowID == rid {
					return j, i
				}
			}
		}
	}
	return nil, -1
}

// Pause stops the next job from starting; a running job finishes.
func (q *Queue) Pause() {
	q.mu.Lock()
	if q.readOnly {
		q.mu.Unlock()
		return
	}
	q.f.Paused, q.f.Reason, q.f.ResetAt = true, ReasonUser, nil
	q.saveLocked()
	q.mu.Unlock()
}

func (q *Queue) Resume() {
	q.mu.Lock()
	if q.readOnly {
		q.mu.Unlock()
		return
	}
	q.f.Paused, q.f.Reason, q.f.ResetAt = false, "", nil
	q.saveLocked()
	q.mu.Unlock()
	q.pump()
}

// Cancel stops one job: a queued job never starts, a running one is cancelled.
func (q *Queue) Cancel(jobID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.f.Jobs {
		if j.ID == jobID && (j.State == "queued" || j.State == "running") {
			q.stopLocked(j)
		}
	}
	q.saveLocked()
}

func (q *Queue) CancelAll() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.f.Jobs {
		if j.State == "queued" || j.State == "running" {
			q.stopLocked(j)
		}
	}
	q.saveLocked()
}

func (q *Queue) stopLocked(j *jobRec) {
	if j.ID == q.running && q.cancel != nil {
		q.cancel()
	}
	j.State = "stopped"
}

// ClearFinished removes done and stopped jobs.
func (q *Queue) ClearFinished() {
	q.mu.Lock()
	defer q.mu.Unlock()
	keep := q.f.Jobs[:0]
	for _, j := range q.f.Jobs {
		if j.State == "queued" || j.State == "running" {
			keep = append(keep, j)
			continue
		}
		for _, r := range j.Rows { // a cleared job is never resumed: its kept parts go too
			if r.State != "done" && r.Part != "" {
				job.RemovePart(r.Part)
			}
		}
	}
	q.f.Jobs = keep
	q.saveLocked()
}

// Dismiss removes one failed row from its job.
func (q *Queue) Dismiss(rowID string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	j, i := q.findLocked(rowID)
	if j == nil || j.Rows[i].State != "failed" {
		return errors.New("that row is not a failed download")
	}
	if p := j.Rows[i].Part; p != "" {
		job.RemovePart(p)
	}
	j.Rows = append(j.Rows[:i], j.Rows[i+1:]...)
	j.Lost = true
	q.dropIfEmptyLocked(j)
	q.saveLocked()
	return nil
}

// dropIfEmptyLocked removes a finished job whose last row was retried or dismissed: its card read "0 / 0 Saved".
// A job still holding a playlist-orphan question keeps its card (only its summary asks it).
func (q *Queue) dropIfEmptyLocked(j *jobRec) {
	if len(j.Rows) > 0 || j.State == "running" || j.State == "queued" || j.OrphanSet != "" {
		return
	}
	for i, x := range q.f.Jobs {
		if x == j {
			q.f.Jobs = append(q.f.Jobs[:i], q.f.Jobs[i+1:]...)
			return
		}
	}
}

// Retry moves one failed row into a new one-row job of the same release.
func (q *Queue) Retry(rowID string) error {
	q.mu.Lock()
	j, i := q.findLocked(rowID)
	if j == nil || j.Rows[i].State != "failed" {
		q.mu.Unlock()
		return errors.New("that row is not a failed download")
	}
	r := j.Rows[i]
	j.Rows = append(j.Rows[:i], j.Rows[i+1:]...)
	prior, complete := restOf(j)
	q.dropIfEmptyLocked(j)
	q.mu.Unlock()
	return q.addRetry(j, []meta.Track{r.Track}, complete, prior)
}

// RetryFailed moves every failed row of a job into one new job.
func (q *Queue) RetryFailed(jobID string) error {
	q.mu.Lock()
	var src *jobRec
	var tracks []meta.Track
	for _, j := range q.f.Jobs {
		if j.ID != jobID || j.State == "running" {
			continue
		}
		src = j
		keep := j.Rows[:0]
		for _, r := range j.Rows {
			if r.State == "failed" {
				tracks = append(tracks, r.Track)
			} else {
				keep = append(keep, r)
			}
		}
		j.Rows = keep
	}
	var prior []job.Prior
	complete := false
	if src != nil {
		prior, complete = restOf(src)
		if len(tracks) > 0 {
			q.dropIfEmptyLocked(src)
		}
	}
	q.mu.Unlock()
	if len(tracks) == 0 {
		return errors.New("no failed rows to retry")
	}
	return q.addRetry(src, tracks, complete, prior)
}

// restOf: when every row left in a complete job is saved, a retry job finishes the release, and it gets those
// rows so the playlist end (.m3u, renumber, orphans) sees all of it (I2).
func restOf(j *jobRec) ([]job.Prior, bool) {
	if !j.Complete || j.State == "running" || j.State == "queued" {
		return nil, false
	}
	prior := append([]job.Prior(nil), j.Prior...)
	for _, r := range j.Rows {
		if (r.State != "done" && r.State != "skipped") || r.Path == "" {
			return nil, false
		}
		prior = append(prior, job.Prior{Track: r.Track, Path: r.Path})
	}
	return prior, true
}

func (q *Queue) addRetry(src *jobRec, tracks []meta.Track, complete bool, prior []job.Prior) error {
	_, err := q.add(NewJob{Name: src.Name, Art: src.Art, Kind: src.Kind, Link: src.Link, Origin: src.Origin,
		Tracks: tracks, Complete: complete, Settings: q.settingsFor(src)}, prior, src.Lost)
	return err
}

func (q *Queue) settingsFor(j *jobRec) json.RawMessage {
	if q.NewSettings != nil {
		return q.NewSettings()
	}
	return j.Settings
}

// Path is the file of a row, for "show in folder"; "" when it has none.
func (q *Queue) Path(rowID string) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if j, i := q.findLocked(rowID); j != nil {
		return j.Rows[i].Path
	}
	return ""
}

// ForgetOrphans drops a job's orphan set once it was answered, so no view offers it again; a deleted
// set also drops its file names from the summary (they no longer exist).
func (q *Queue) ForgetOrphans(set string, deleted bool) {
	if set == "" {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.f.Jobs {
		if j.OrphanSet == set {
			j.OrphanSet = ""
			if deleted && j.Summary != nil {
				s := *j.Summary
				s.Orphans = nil
				j.Summary = &s
			}
			q.saveLocked()
		}
	}
}

// ExportRows is a job's tracklist (every row, with its saved file when it has one) and release name.
func (q *Queue) ExportRows(jobID string) ([]export.Row, string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.f.Jobs {
		if j.ID == jobID {
			rows := make([]export.Row, len(j.Rows))
			for i, r := range j.Rows {
				rows[i] = export.Row{Track: r.Track, Path: r.Path}
			}
			return rows, j.Name, nil
		}
	}
	return nil, "", errors.New("no such job")
}

// Busy says whether the run loop is active (a job is running or about to start).
func (q *Queue) Busy() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pumping
}

// Wait blocks until no job is running or startable (tests and shutdown).
func (q *Queue) Wait() {
	q.mu.Lock()
	for q.pumping {
		q.idle.Wait()
	}
	q.mu.Unlock()
}
