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

func TestReadErrorNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.json")
	os.WriteFile(p, []byte(`[{"date":"d","url":"u","total":1,"downloaded":1,"failed":0,"skipped":0,"sources":{}}]`), 0o600)
	orig := readFile
	readFile = func(string) ([]byte, error) { return nil, fmt.Errorf("sharing violation") }
	s := Open(p)
	if err := s.Add(Entry{Date: "n", Link: "x"}); err == nil {
		t.Fatal("Add accepted while the file is unreadable")
	}
	readFile = orig
	if b, _ := os.ReadFile(p); len(b) == 0 || string(b)[:3] != `[{"` || !contains(string(b), `"u"`) {
		t.Fatalf("file replaced: %s", b)
	}
	if err := s.Add(Entry{Date: "n", Link: "x"}); err != nil || len(s.List()) != 2 {
		t.Fatalf("no recovery: %v %v", err, s.List())
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func TestFileNameIsNotTheOldAppsFile(t *testing.T) {
	if FileName != "free-history.json" {
		t.Fatal(FileName)
	}
}
