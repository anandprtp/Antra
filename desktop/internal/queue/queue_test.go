package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anandprtp/Antra/desktop/internal/job"
	"github.com/anandprtp/Antra/desktop/internal/meta"
)

func tracks(prefix string, n int) []meta.Track {
	var out []meta.Track
	for i := 0; i < n; i++ {
		out = append(out, meta.Track{Title: fmt.Sprintf("%s%d", prefix, i), Artist: "A", RowID: fmt.Sprintf("%s-%d", prefix, i)})
	}
	return out
}

// stub runs every track as done unless fn says otherwise; it records the jobs in order.
type stub struct {
	mu    sync.Mutex
	order []string
	live  int
	max   int
	fn    func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary
}

func (s *stub) run(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
	s.mu.Lock()
	s.order = append(s.order, w.JobID)
	s.live++
	s.max = max(s.max, s.live)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.live--; s.mu.Unlock() }()
	if s.fn != nil {
		return s.fn(ctx, w, ev)
	}
	time.Sleep(5 * time.Millisecond)
	var sum job.Summary
	for _, t := range w.Tracks {
		ev(job.RowEvent{RowID: t.RowID, State: "done", Result: &job.Result{Path: filepath.Join("lib", t.Title+".flac"), Source: "deezer", Format: "FLAC"}})
		sum.Done++
	}
	return sum
}

func open(t *testing.T, s *stub) (*Queue, string) {
	p := filepath.Join(t.TempDir(), "queue.json")
	q := Open(p, s.run)
	t.Cleanup(q.Close) // the writer must finish before the temp dir goes
	return q, p
}

func TestJobsRunInOrderOneAtATime(t *testing.T) {
	s := &stub{}
	q, _ := open(t, s)
	a, _ := q.Add("A", "", "album", tracks("a", 2), true, nil)
	b, _ := q.Add("B", "", "album", tracks("b", 2), true, nil)
	q.Wait()
	if len(s.order) != 2 || s.order[0] != a || s.order[1] != b || s.max != 1 {
		t.Fatalf("order %v max %d", s.order, s.max)
	}
	for _, j := range q.Snapshot().Jobs {
		if j.State != "done" || j.Counts.Done != 2 || j.Rows[0].File != "a0.flac" && j.Rows[0].File != "b0.flac" {
			t.Fatalf("%+v", j)
		}
	}
}

func TestSavedAfterEveryStateChange(t *testing.T) {
	block := make(chan struct{})
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		ev(job.RowEvent{RowID: w.Tracks[0].RowID, State: "downloading"})
		<-block
		return job.Summary{}
	}}
	q, p := open(t, s)
	q.Add("A", "", "album", tracks("a", 3), true, json.RawMessage(`{"format":"mp3"}`))
	var f file
	for i := 0; i < 200; i++ {
		b, _ := os.ReadFile(p)
		f = file{}
		json.Unmarshal(b, &f)
		if len(f.Jobs) == 1 && f.Jobs[0].Rows[0].State == "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(f.Jobs) != 1 || f.Jobs[0].State != "running" || f.Jobs[0].Rows[0].State != "running" || string(f.Jobs[0].Settings) != `{"format":"mp3"}` {
		t.Fatalf("%+v", f)
	}
	matches, _ := filepath.Glob(p + ".*.tmp")
	if len(matches) != 0 {
		t.Fatal("temp file left:", matches)
	}
	close(block)
	q.Wait()
}

// TestRestoreMidJob: quit at track 5 of 20; reopen shows the job queued and paused "restored",
// 1-4 done, 5-20 queued; resume runs only 5-20 (Review Focus 1).
func TestRestoreMidJob(t *testing.T) {
	stop := make(chan struct{})
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		for i, tr := range w.Tracks {
			if i == 4 {
				ev(job.RowEvent{RowID: tr.RowID, State: "downloading"})
				<-stop
				return job.Summary{}
			}
			ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: "x"}})
		}
		return job.Summary{}
	}}
	q, p := open(t, s)
	q.Add("A", "", "playlist", tracks("t", 20), true, json.RawMessage(`{"k":1}`))
	for i := 0; i < 200 && q.Snapshot().Jobs[0].Rows[4].State != "running"; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	// "quit": the app shutdown flush, then reopen; the old queue never finishes
	q.Close()
	var got Work
	s2 := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary { got = w; return job.Summary{} }}
	q2 := Open(p, s2.run)
	t.Cleanup(q2.Close) // its delayed save must land before the temp dir goes
	sn := q2.Snapshot()
	j := sn.Jobs[0]
	if !sn.Paused || sn.Reason != ReasonRestored || j.State != "queued" || j.Counts.Done != 4 {
		t.Fatalf("%+v", sn)
	}
	for i, r := range j.Rows {
		if (i < 4) != (r.State == "done") || i >= 4 && r.State != "queued" {
			t.Fatalf("row %d %+v", i, r)
		}
	}
	q2.Resume()
	q2.Wait()
	// the run gets the rows already saved, so the playlist end (.m3u, renumber, orphans) sees the whole release (I2)
	if len(got.Tracks) != 16 || got.Tracks[0].RowID != "t-4" || !got.Complete || string(got.Settings) != `{"k":1}` {
		t.Fatalf("%+v", got)
	}
	if len(got.Prior) != 4 || got.Prior[0].Track.RowID != "t-0" || got.Prior[3].Path != "x" {
		t.Fatalf("prior %+v", got.Prior)
	}
	close(stop)
	q.Wait()
}

func TestRowEventTouchesOnlyThatRow(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		ev(job.RowEvent{RowID: w.Tracks[1].RowID, State: "failed", Kind: "no_source", Err: "none"})
		return job.Summary{Failed: 1}
	}}
	q, _ := open(t, s)
	q.Add("A", "", "album", tracks("a", 3), true, nil)
	q.Wait()
	rows := q.Snapshot().Jobs[0].Rows
	if rows[0].State != "queued" || rows[2].State != "queued" || rows[1].State != "failed" || rows[1].Kind != "no_source" {
		t.Fatalf("%+v", rows)
	}
}

func TestSnapshotSizeCap(t *testing.T) {
	block := make(chan struct{})
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary { <-block; return job.Summary{} }}
	q, _ := open(t, s)
	q.Add("run", "", "playlist", tracks("r", 2000), true, nil)
	q.Add("wait", "", "playlist", tracks("w", 2000), true, nil)
	for i := 0; i < 200 && q.Snapshot().Jobs[0].State != "running"; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	sn := q.Snapshot()
	if len(sn.Jobs[0].Rows) != 2000 || sn.Jobs[0].MoreRows != 0 {
		t.Fatal("running job not complete", len(sn.Jobs[0].Rows))
	}
	if len(sn.Jobs[1].Rows) != SnapshotRows || sn.Jobs[1].MoreRows != 1950 || sn.Jobs[1].Counts.Total != 2000 {
		t.Fatal("waiting job", len(sn.Jobs[1].Rows), sn.Jobs[1].MoreRows)
	}
	q.CancelAll()
	close(block)
	q.Wait()
}

func TestSignedOutPausesAndNextDoesNotStart(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		for _, tr := range w.Tracks {
			ev(job.RowEvent{RowID: tr.RowID, State: "failed", Kind: "signed_out"})
		}
		return job.Summary{SignedOut: true, Failed: len(w.Tracks)}
	}}
	q, _ := open(t, s)
	q.Add("A", "", "album", tracks("a", 2), true, nil)
	q.Add("B", "", "album", tracks("b", 2), true, nil)
	q.Wait()
	sn := q.Snapshot()
	if !sn.Paused || sn.Reason != ReasonSignIn || len(s.order) != 1 || sn.Jobs[1].State != "queued" {
		t.Fatalf("%+v order %v", sn, s.order)
	}
}

func TestDailyLimitPausesWithReset(t *testing.T) {
	reset := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		return job.Summary{Failed: 1, DailyLimit: 1, Reset: &reset}
	}}
	q, _ := open(t, s)
	q.Add("A", "", "album", tracks("a", 1), true, nil)
	q.Add("B", "", "album", tracks("b", 1), true, nil)
	q.Wait()
	sn := q.Snapshot()
	if !sn.Paused || sn.Reason != ReasonDailyLimit || sn.ResetAt == nil || !sn.ResetAt.Equal(reset) || len(s.order) != 1 {
		t.Fatalf("%+v", sn)
	}
	// other failures move on
	s2 := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary { return job.Summary{Failed: 1} }}
	q2, _ := open(t, s2)
	q2.Add("A", "", "album", tracks("a", 1), true, nil)
	q2.Add("B", "", "album", tracks("b", 1), true, nil)
	q2.Wait()
	if len(s2.order) != 2 || q2.Snapshot().Paused {
		t.Fatal("ordinary failure stopped the queue")
	}
}

func failOne(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
	var s job.Summary
	for i, tr := range w.Tracks {
		if i == 1 {
			ev(job.RowEvent{RowID: tr.RowID, State: "failed", Kind: "other"})
			s.Failed++
			continue
		}
		ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: "/lib/" + tr.Title + ".flac"}})
		s.Done++
	}
	return s
}

func TestRetryMakesOneRowJob(t *testing.T) {
	s := &stub{fn: failOne}
	q, _ := open(t, s)
	q.Add("A", "art", "album", tracks("a", 3), true, json.RawMessage(`{"s":1}`))
	q.Wait()
	id := q.Snapshot().Jobs[0].Rows[1].ID
	var got Work
	s.fn = func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary { got = w; return job.Summary{} }
	if err := q.Retry(id); err != nil {
		t.Fatal(err)
	}
	q.Wait()
	sn := q.Snapshot()
	if len(sn.Jobs) != 2 || sn.Jobs[1].Name != "A" || sn.Jobs[1].Counts.Total != 1 || len(got.Tracks) != 1 || got.Tracks[0].RowID != "a-1" || string(got.Settings) != `{"s":1}` {
		t.Fatalf("%+v %+v", sn, got)
	}
	if sn.Jobs[0].Counts.Total != 2 || sn.Jobs[0].Counts.Failed != 0 {
		t.Fatalf("source job %+v", sn.Jobs[0].Counts)
	}
	if q.Retry(sn.Jobs[0].Rows[0].ID) == nil {
		t.Fatal("retried a done row")
	}
}

// A job whose last row is retried or dismissed leaves no empty "0 / 0 Saved" card behind.
func TestEmptiedJobDropped(t *testing.T) {
	allFail := func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		for _, tr := range w.Tracks {
			ev(job.RowEvent{RowID: tr.RowID, State: "failed", Kind: "other"})
		}
		return job.Summary{Failed: len(w.Tracks)}
	}
	q, _ := open(t, &stub{fn: allFail})
	q.Add("A", "", "album", tracks("a", 1), true, nil)
	q.Wait()
	if err := q.Retry(q.Snapshot().Jobs[0].Rows[0].ID); err != nil {
		t.Fatal(err)
	}
	q.Wait()
	if sn := q.Snapshot(); len(sn.Jobs) != 1 || sn.Jobs[0].Counts.Total != 1 {
		t.Fatalf("retry of the last row: %+v", sn.Jobs)
	}
	if err := q.RetryFailed(q.Snapshot().Jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	q.Wait()
	if sn := q.Snapshot(); len(sn.Jobs) != 1 {
		t.Fatalf("retry failed: %+v", sn.Jobs)
	}
	if err := q.Dismiss(q.Snapshot().Jobs[0].Rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if sn := q.Snapshot(); len(sn.Jobs) != 0 {
		t.Fatalf("dismiss of the last row: %+v", sn.Jobs)
	}
}

func TestDismissKeepsCounts(t *testing.T) {
	q, _ := open(t, &stub{fn: failOne})
	q.Add("A", "", "album", tracks("a", 3), true, nil)
	q.Wait()
	j := q.Snapshot().Jobs[0]
	if err := q.Dismiss(j.Rows[0].ID); err == nil {
		t.Fatal("dismissed a done row")
	}
	if err := q.Dismiss(j.Rows[1].ID); err != nil {
		t.Fatal(err)
	}
	c := q.Snapshot().Jobs[0].Counts
	if c != (Counts{Done: 2, Total: 2}) {
		t.Fatalf("%+v", c)
	}
	if q.Path(j.Rows[0].ID) != "/lib/a0.flac" || q.Path("bogus") != "" {
		t.Fatal("path lookup")
	}
}

func TestCorruptFileKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "queue.json")
	os.WriteFile(p, []byte("{not json"), 0o644)
	q := Open(p, (&stub{}).run)
	if len(q.Snapshot().Jobs) != 0 || q.Snapshot().Paused {
		t.Fatal("not empty")
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || !strings.HasPrefix(string(b), "{not") {
		t.Fatal("corrupt file not kept", err)
	}
}

func TestCancelAndClear(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return job.Summary{Cancelled: true}
	}}
	q, _ := open(t, s)
	a, _ := q.Add("A", "", "album", tracks("a", 1), true, nil)
	q.Add("B", "", "album", tracks("b", 1), true, nil)
	<-started
	q.Cancel(a)
	for i := 0; i < 200 && len(q.Snapshot().Jobs) == 2 && q.Snapshot().Jobs[1].State != "running"; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	q.CancelAll()
	q.Wait()
	sn := q.Snapshot()
	if sn.Jobs[0].State != "stopped" || sn.Jobs[1].State != "stopped" || len(s.order) != 2 {
		t.Fatalf("%+v %v", sn, s.order)
	}
	q.ClearFinished()
	if n := len(q.Snapshot().Jobs); n != 0 {
		t.Fatal("not cleared", n)
	}
}

func TestOrphanHook(t *testing.T) {
	old := orphanPaths
	defer func() { orphanPaths = old }()
	orphanPaths = func(job.Summary) []string { return []string{"/lib/p/x.flac"} }
	q, _ := open(t, &stub{})
	var got []string
	q.RegisterOrphans = func(p []string) string { got = p; return "set1" }
	q.Add("A", "", "playlist", tracks("a", 1), true, nil)
	q.Wait()
	if q.Snapshot().Jobs[0].OrphanSet != "set1" || len(got) != 1 {
		t.Fatal("hook not used")
	}
}

// countWriter counts saves and keeps the last bytes; block, when set, holds every write.
type countWriter struct {
	mu    sync.Mutex
	n     int
	last  []byte
	block chan struct{}
}

func (c *countWriter) write(_ string, b []byte) error {
	if c.block != nil {
		<-c.block
	}
	c.mu.Lock()
	c.n++
	c.last = append([]byte(nil), b...)
	c.mu.Unlock()
	return nil
}

func TestRowBurstDebounced(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		for _, tr := range w.Tracks {
			ev(job.RowEvent{RowID: tr.RowID, State: "downloading"})
			ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: "x"}})
		}
		return job.Summary{Done: len(w.Tracks)}
	}}
	q, _ := open(t, s)
	cw := &countWriter{}
	q.write = cw.write
	q.Add("A", "", "playlist", tracks("a", 500), true, nil)
	q.Wait()
	q.Close()
	if cw.n > 6 {
		t.Fatalf("%d writes for 1,000 row events", cw.n)
	}
	var f file
	json.Unmarshal(cw.last, &f)
	if f.Jobs[0].State != "done" || f.Jobs[0].Rows[499].State != "done" {
		t.Fatal("final state not saved")
	}
}

func TestSnapshotNotBlockedBySlowWrite(t *testing.T) {
	q, _ := open(t, &stub{})
	cw := &countWriter{block: make(chan struct{})}
	q.write = cw.write
	go q.Pause() // an immediate save that hangs in the writer
	time.Sleep(20 * time.Millisecond)
	done := make(chan struct{})
	go func() { q.Snapshot(); close(done) }()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Snapshot blocked behind a write")
	}
	close(cw.block)
}

func TestCloseFlushesPendingRows(t *testing.T) {
	hold := make(chan struct{})
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		ev(job.RowEvent{RowID: w.Tracks[0].RowID, State: "done", Result: &job.Result{Path: "x"}})
		<-hold
		return job.Summary{}
	}}
	q, p := open(t, s)
	q.saveDelay = time.Hour
	q.Add("A", "", "album", tracks("a", 2), true, nil)
	for i := 0; i < 200 && q.Snapshot().Jobs[0].Rows[0].State != "done"; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	q.Close()
	b, _ := os.ReadFile(p)
	var f file
	json.Unmarshal(b, &f)
	if f.Jobs[0].Rows[0].State != "done" {
		t.Fatalf("row state lost: %s", b)
	}
	close(hold)
	q.Wait()
}

func TestUnreadableFileNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "queue.json")
	os.Mkdir(p, 0o755) // reading a directory fails with an error that is not "not exist"
	q := Open(p, (&stub{}).run)
	sn := q.Snapshot()
	if !sn.Paused || sn.Reason != ReasonUnreadable {
		t.Fatalf("%+v", sn)
	}
	if _, err := q.Add("A", "", "album", tracks("a", 1), true, nil); err == nil {
		t.Fatal("Add accepted on an unreadable queue")
	}
	q.Resume()
	q.Close()
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		t.Fatal("unreadable queue.json was replaced")
	}
}

func TestOrphanPathsFromSummary(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		return job.Summary{Orphans: []string{"x.flac"}, OrphanPaths: []string{"/lib/p/x.flac"}}
	}}
	q, _ := open(t, s)
	var got []string
	q.RegisterOrphans = func(p []string) string { got = p; return "set1" }
	q.Add("P", "", "playlist", tracks("p", 1), true, nil)
	q.Wait()
	if q.Snapshot().Jobs[0].OrphanSet != "set1" || len(got) != 1 || got[0] != "/lib/p/x.flac" {
		t.Fatalf("summary orphans not registered: %v", got)
	}
}

func TestExportRows(t *testing.T) {
	q, _ := open(t, &stub{})
	id, _ := q.Add("Album", "", "album", tracks("a", 3), true, nil)
	q.Wait()
	rows, name, err := q.ExportRows(id)
	if err != nil || name != "Album" || len(rows) != 3 || rows[1].Track.Title != "a1" || filepath.Base(rows[1].Path) != "a1.flac" {
		t.Fatalf("%v %q %+v", err, name, rows)
	}
	if _, _, err := q.ExportRows("nope"); err == nil {
		t.Fatal("unknown job exported")
	}
}

func TestForgetOrphans(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		return job.Summary{Orphans: []string{"x.flac"}, OrphanPaths: []string{"/lib/p/x.flac"}}
	}}
	q, _ := open(t, s)
	q.RegisterOrphans = func([]string) string { return "set1" }
	q.Add("P", "", "playlist", tracks("p", 1), true, nil)
	q.Add("Q", "", "playlist", tracks("q", 1), true, nil)
	q.Wait()
	q.ForgetOrphans("set1", true) // both jobs carry set1 here; a real registry gives each its own
	for _, j := range q.Snapshot().Jobs {
		if j.OrphanSet != "" || len(j.Summary.Orphans) != 0 {
			t.Fatalf("deleted set still offered: %+v", j)
		}
	}
	q2, _ := open(t, s)
	q2.RegisterOrphans = func([]string) string { return "set2" }
	q2.Add("P", "", "playlist", tracks("p", 1), true, nil)
	q2.Wait()
	q2.ForgetOrphans("set2", false)
	if j := q2.Snapshot().Jobs[0]; j.OrphanSet != "" || len(j.Summary.Orphans) != 1 {
		t.Fatalf("kept set: %+v", j)
	}
}

func TestRestartDropsOrphanSets(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		return job.Summary{Orphans: []string{"x.flac"}, OrphanPaths: []string{"/lib/p/x.flac"}}
	}}
	q, p := open(t, s)
	q.RegisterOrphans = func([]string) string { return "set1" }
	q.Add("P", "", "playlist", tracks("p", 1), true, nil)
	q.Wait()
	q.Close()
	q2 := Open(p, s.run)
	defer q2.Close()
	if j := q2.Snapshot().Jobs[0]; j.OrphanSet != "" || len(j.Summary.Orphans) != 1 {
		t.Fatalf("restored a dead orphan set: %+v", j)
	}
}

// TestRetryFailedOfCompletePlaylist: retrying the failed rows of a whole playlist still writes its .m3u (I2).
func TestRetryFailedOfCompletePlaylist(t *testing.T) {
	first := true
	var got Work
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		if !first {
			got = w
			return job.Summary{}
		}
		first = false
		for i, tr := range w.Tracks {
			if i == 1 {
				ev(job.RowEvent{RowID: tr.RowID, State: "failed", Kind: "no_source"})
				continue
			}
			ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: tr.RowID}})
		}
		return job.Summary{}
	}}
	q, _ := open(t, s)
	id, _ := q.Add("P", "", "playlist", tracks("p", 3), true, nil)
	q.Wait()
	if err := q.RetryFailed(id); err != nil {
		t.Fatal(err)
	}
	q.Wait()
	if !got.Complete || len(got.Tracks) != 1 || len(got.Prior) != 2 || got.Prior[1].Path != "p-2" {
		t.Fatalf("%+v", got)
	}
}

// TestNoLibraryPausesQueue: a missing music folder pauses the queue and leaves the jobs as they were (I3).
func TestNoLibraryPausesQueue(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		return job.Summary{NoLibrary: true}
	}}
	q, _ := open(t, s)
	ended := 0
	q.Finished = func(Finished) { ended++ }
	q.Add("A", "", "album", tracks("a", 2), true, nil)
	q.Add("B", "", "album", tracks("b", 2), true, nil)
	q.Wait()
	sn := q.Snapshot()
	if !sn.Paused || sn.Reason != ReasonNoLibrary || len(s.order) != 1 || ended != 0 {
		t.Fatalf("%+v runs %v ended %d", sn, s.order, ended)
	}
	for _, j := range sn.Jobs {
		if j.State != "queued" || j.Summary != nil || j.Counts.Failed != 0 || j.Rows[0].State != "queued" {
			t.Fatalf("%+v", j)
		}
	}
}

// TestSnapshotKeepsLateFailedRows: failed rows past the first 50 of a finished job stay visible (retry/dismiss), M8.
func TestSnapshotKeepsLateFailedRows(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		for i, tr := range w.Tracks {
			st := "done"
			if i == 60 || i == 90 {
				st = "failed"
			}
			ev(job.RowEvent{RowID: tr.RowID, State: st, Result: &job.Result{Path: "x"}})
		}
		return job.Summary{}
	}}
	q, _ := open(t, s)
	q.Add("A", "", "album", tracks("a", 100), true, nil)
	q.Wait()
	j := q.Snapshot().Jobs[0]
	if len(j.Rows) != SnapshotRows+2 || j.MoreRows != 48 || j.Rows[SnapshotRows].State != "failed" || j.Rows[SnapshotRows+1].Title != "a90" {
		t.Fatalf("rows %d more %d", len(j.Rows), j.MoreRows)
	}
}

// TestMovedPathsStoredAndDismissBlocksAutoPrune (R2): paths moved by a renumber are written back to the rows, so a
// later retry carries the new name; a job that lost a row (Dismiss) never auto-prunes in its retry.
func TestMovedPathsStoredAndDismissBlocksAutoPrune(t *testing.T) {
	runs := 0
	var got Work
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		runs++
		if runs > 1 {
			got = w
			return job.Summary{}
		}
		for i, tr := range w.Tracks {
			if i >= 2 {
				ev(job.RowEvent{RowID: tr.RowID, State: "failed", Kind: "no_source"})
				continue
			}
			ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: "old-" + tr.RowID}})
		}
		return job.Summary{Failed: 2, Moved: map[string]string{"old-p-1": "new-p-1"}}
	}}
	q, _ := open(t, s)
	id, _ := q.Add("P", "", "playlist", tracks("p", 4), true, nil)
	q.Wait()
	if err := q.RetryFailed(id); err != nil {
		t.Fatal(err)
	}
	q.Wait()
	if !got.Complete || got.NoAutoPrune || len(got.Prior) != 2 || got.Prior[1].Path != "new-p-1" {
		t.Fatalf("%+v", got)
	}
	// second job: one row fails again, the user dismisses it, then retries the other failure
	runs = 0
	s.fn = func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		runs++
		if runs > 1 {
			got = w
			return job.Summary{}
		}
		for i, tr := range w.Tracks {
			if i >= 1 {
				ev(job.RowEvent{RowID: tr.RowID, State: "failed", Kind: "no_source"})
				continue
			}
			ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: tr.RowID}})
		}
		return job.Summary{}
	}
	id2, _ := q.Add("Q", "", "playlist", tracks("q", 3), true, nil)
	q.Wait()
	var dismiss string
	for _, j := range q.Snapshot().Jobs {
		if j.ID == id2 {
			dismiss = j.Rows[2].ID
		}
	}
	if err := q.Dismiss(dismiss); err != nil {
		t.Fatal(err)
	}
	if err := q.RetryFailed(id2); err != nil {
		t.Fatal(err)
	}
	q.Wait()
	if !got.NoAutoPrune {
		t.Fatalf("retry after dismiss may auto-prune: %+v", got)
	}
}
