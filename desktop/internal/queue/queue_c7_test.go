package queue

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/anandprtp/Antra/desktop/internal/job"
)

func TestAddJobStoresLinkAndOrigin(t *testing.T) {
	s := &stub{}
	p := filepath.Join(t.TempDir(), "queue.json")
	q := Open(p, s.run)
	q.Pause()
	id, err := q.AddJob(NewJob{Name: "Ep", Art: "https://a/x.jpg", Kind: "podcast", Link: "https://open.spotify.com/episode/512ojhOuo1ktJprKbVcKyQ",
		Origin: "autosync", Tracks: tracks("e", 1), Complete: false, Settings: json.RawMessage(`{"k":1}`)})
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	q.Close()
	q2 := Open(p, s.run)
	defer q2.Close()
	jv := q2.Snapshot().Jobs
	if len(jv) != 1 || jv[0].Kind != "podcast" || jv[0].Link != "https://open.spotify.com/episode/512ojhOuo1ktJprKbVcKyQ" || jv[0].Origin != "autosync" || jv[0].Name != "Ep" {
		t.Fatalf("%+v", jv)
	}
	// Add is still there and leaves Link/Origin empty
	id2, err := q2.Add("A", "", "album", tracks("a", 1), true, nil)
	if err != nil || id2 == "" {
		t.Fatal(err)
	}
	if _, err := q2.AddJob(NewJob{Name: "none"}); err == nil {
		t.Fatal("job with no tracks accepted")
	}
}

func TestFinishedSourcesAndFirstErr(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, w Work, ev func(job.RowEvent)) job.Summary {
		srcs := []string{"deezer", "youtube", "deezer"}
		for i, tr := range w.Tracks[:3] {
			ev(job.RowEvent{RowID: tr.RowID, State: "done", Result: &job.Result{Path: tr.Title + ".flac", Source: srcs[i]}})
		}
		ev(job.RowEvent{RowID: w.Tracks[3].RowID, State: "failed", Kind: "no_source", Err: "first problem"})
		ev(job.RowEvent{RowID: w.Tracks[4].RowID, State: "failed", Kind: "other", Err: "second problem"})
		return job.Summary{Done: 3, Failed: 2}
	}}
	q, _ := open(t, s)
	got := make(chan Finished, 1)
	q.Finished = func(f Finished) { got <- f }
	id, _ := q.AddJob(NewJob{Name: "P", Art: "art", Kind: "playlist", Link: "L", Origin: "autosync", Tracks: tracks("p", 5), Complete: true})
	q.Wait()
	f := <-got
	want := map[string]int{"deezer": 2, "youtube": 1}
	if f.JobID != id || f.Name != "P" || f.Art != "art" || f.Kind != "playlist" || f.Link != "L" || f.Origin != "autosync" ||
		!reflect.DeepEqual(f.Sources, want) || f.FirstErr != "first problem" || f.Summary.Done != 3 || f.Summary.Failed != 2 {
		t.Fatalf("%+v", f)
	}
}
