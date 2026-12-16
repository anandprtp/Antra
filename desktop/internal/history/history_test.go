package history

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCapOrderAndReload(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	s := Open(p)
	for i := 0; i < Cap+5; i++ {
		if err := s.Add(Entry{Date: fmt.Sprint(i), Link: "l"}); err != nil {
			t.Fatal(err)
		}
	}
	l := s.List()
	if len(l) != Cap || l[0].Date != fmt.Sprint(Cap+4) || l[Cap-1].Date != "5" {
		t.Fatalf("cap/order: %d %s %s", len(l), l[0].Date, l[len(l)-1].Date)
	}
	if got := Open(p).List(); len(got) != Cap || got[0].Date != l[0].Date {
		t.Fatal("reload differs")
	}
	if m, _ := filepath.Glob(p + ".*"); len(m) != 0 {
		t.Fatalf("leftover temp files: %v", m)
	}
}

func TestCorruptKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	os.WriteFile(p, []byte("{not json"), 0o600)
	s := Open(p)
	if len(s.List()) != 0 {
		t.Fatal("not empty")
	}
	if b, err := os.ReadFile(p + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("corrupt copy: %v", err)
	}
	if err := s.Add(Entry{Date: "d", Link: "x"}); err != nil || len(Open(p).List()) != 1 {
		t.Fatal("add after corrupt")
	}
}

func TestImportDedupe(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "h.json"))
	s.Add(Entry{Date: "d2", Link: "b"})
	n, err := s.Import([]Entry{{Date: "d2", Link: "b"}, {Date: "d1", Link: "a"}, {Date: "d1", Link: "a"}})
	if err != nil || n != 1 {
		t.Fatalf("imported %d %v", n, err)
	}
	l := s.List()
	if len(l) != 2 || l[0].Link != "b" || l[1].Link != "a" {
		t.Fatalf("%+v", l)
	}
}

func TestOldJSONNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h.json")
	os.WriteFile(p, []byte(`[{"date":"d","url":"u","title":"t","artwork_url":"a","total":3,"downloaded":2,"failed":1,"skipped":0,"sources":{"qobuz":2}}]`), 0o600)
	e := Open(p).List()[0]
	if e.Link != "u" || e.ArtURL != "a" || e.Done != 2 || e.Sources["qobuz"] != 2 {
		t.Fatalf("%+v", e)
	}
}

func TestClear(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h.json")
	s := Open(p)
	s.Add(Entry{Date: "d"})
	if err := s.Clear(); err != nil || len(s.List()) != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("file left")
	}
	if err := s.Clear(); err != nil {
		t.Fatal("second clear", err)
	}
}
