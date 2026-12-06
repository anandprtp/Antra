package applog

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Each pair: the secret is gone, the harmless text stays.
func TestRedactionPairs(t *testing.T) {
	cases := []struct{ name, in, secret, keep string }{
		{"legacy key", "using key ak_0123456789abcdef0123456789abcdef01234567 now", "0123456789abcdef", "using key"},
		{"device token", "token at_AAAAAAAAAAAAAAAAAAAA.BBBBBBBBBBBBBBBBBBBB ok", "AAAAAAAAAAAAAAAAAAAA", "ok"},
		{"free token", "got ft_ZZZZZZZZZZZZZZZZZZZZ.YYYYYYYYYYYYYYYYYYYY back", "ZZZZZZZZZZZZZZZZZZZZ", "got"},
		{"bare ft", "tok=ft_ABCDEFGH12345678", "ABCDEFGH1234", "tok="},
		{"go token header", "X-Go-Token: abcdef123456", "abcdef123456", "X-Go-Token"},
		{"go sig header", "x-go-sig=SIGSIGSIGSIG", "SIGSIGSIGSIG", "x-go-sig"},
		{"device header", "X-Antra-Device: dev-secret-1234", "dev-secret-1234", "X-Antra-Device"},
		{"authorization", "Authorization: Bearer sekrit-value-1", "sekrit-value-1", "Authorization"},
		{"sp_dc", "cookie sp_dc=AQCsecretcookievalue; path=/", "AQCsecretcookievalue", "path=/"},
		{"query secret", "GET /v1/x?album=5&token=qqqq1111&page=2", "qqqq1111", "album=5"},
		{"query sig", "GET /p?a=1&sig=zzzSIGzzz", "zzzSIGzzz", "a=1"},
		{"json token", `{"at_token":"at-secret-value","name":"Ann"}`, "at-secret-value", `"name":"Ann"`},
		{"device code json", `{"device_code":"dc-secret-poll-1","expires_in":600}`, "dc-secret-poll-1", `"expires_in":600`},
		{"user code json", `{"user_code":"ABCD-EFGH","interval":5}`, "ABCD-EFGH", `"interval":5`},
		{"device code query", "GET /token?device_code=polling123&x=1", "polling123", "x=1"},
		{"user code query", "open /link?user_code=WXYZ-1234&lang=en", "WXYZ-1234", "lang=en"},
		{"full cookie", "Cookie: a=1; sp_dc=zzzzzzzzzz; sid=secondsecret", "secondsecret", "Cookie"},
		{"free token real shape", "X-Go-Token: ft_AbCdEfGhIjKlMnOpQrStUv.sigsigsigsigsigsig", "AbCdEfGhIjKlMnOpQrSt", "X-Go-Token"},
		{"website token in text", "minted at_Zm9vYmFyYmF6cXV4.cXV4YmFyYmF6Zm9v ok", "Zm9vYmFyYmF6cXV4", "ok"},
		{"json password", `{"password":"hunter2hunter2"}`, "hunter2hunter2", `"password"`},
	}
	for _, c := range cases {
		got := Redact(c.in)
		if strings.Contains(got, c.secret) {
			t.Errorf("%s: secret kept: %q", c.name, got)
		}
		if !strings.Contains(got, c.keep) {
			t.Errorf("%s: harmless text lost: %q", c.name, got)
		}
	}
}

func TestHarmlessLinesUntouched(t *testing.T) {
	for _, l := range []string{
		"download finished: 12 tracks",
		"attack_vector at_the_door",
		"the ftp_server key words and a task_force",
		"GET /go/v1/free/me?device=3 ok",
		"sp_dcard is not a cookie",
		"status code 200 for /code/list",
		`{"code":200,"user":"ann"}`,
	} {
		if got := Redact(l); got != l {
			t.Errorf("changed %q -> %q", l, got)
		}
	}
}

func TestRedactsOnWrite(t *testing.T) {
	r := NewRing()
	fmt.Fprintf(r, "sending X-Go-Token: topsecrettoken99\n")
	if strings.Contains(strings.Join(r.lines, "\n"), "topsecrettoken99") {
		t.Fatal("ring holds the raw secret")
	}
}

func TestPartialLineWaitsForNewline(t *testing.T) {
	r := NewRing()
	r.Write([]byte("half "))
	if c := r.Tail(0); len(c.Lines) != 0 {
		t.Fatalf("partial line shown: %v", c.Lines)
	}
	r.Write([]byte("done\r\n"))
	if c := r.Tail(0); len(c.Lines) != 1 || c.Lines[0] != "half done" {
		t.Fatalf("got %v", c.Lines)
	}
}

func TestRingWrapsAndNextKeepsCounting(t *testing.T) {
	r := NewRing()
	for i := 0; i < Capacity+50; i++ {
		fmt.Fprintf(r, "line %d\n", i)
	}
	c := r.Tail(0)
	if c.Next != Capacity+50 {
		t.Fatalf("next %d", c.Next)
	}
	if len(c.Lines) != Capacity+1 || c.Lines[0] != "[50 lines skipped]" || c.Lines[1] != "line 50" || c.Lines[Capacity] != fmt.Sprintf("line %d", Capacity+49) {
		t.Fatalf("lines: n=%d first=%q %q last=%q", len(c.Lines), c.Lines[0], c.Lines[1], c.Lines[len(c.Lines)-1])
	}
	fmt.Fprintf(r, "more\n")
	if c2 := r.Tail(c.Next); len(c2.Lines) != 1 || c2.Lines[0] != "more" || c2.Next != Capacity+51 {
		t.Fatalf("tail: %+v", c2)
	}
}

func TestOldNextReturnsHeldLinesWithMarker(t *testing.T) {
	r := NewRing()
	for i := 0; i < Capacity+10; i++ {
		fmt.Fprintf(r, "l%d\n", i)
	}
	c := r.Tail(3)
	if c.Lines[0] != "[7 lines skipped]" || c.Lines[1] != "l10" {
		t.Fatalf("%q %q", c.Lines[0], c.Lines[1])
	}
	// A recent next has no marker.
	if c := r.Tail(Capacity + 8); len(c.Lines) != 2 || c.Lines[0] != fmt.Sprintf("l%d", Capacity+8) {
		t.Fatalf("%v", c.Lines)
	}
	// Past the end gives nothing.
	if c := r.Tail(99999); len(c.Lines) != 0 || c.Next != Capacity+10 {
		t.Fatalf("%+v", c)
	}
}

func TestConcurrentWriters(t *testing.T) {
	r := NewRing()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				fmt.Fprintf(r, "w %d token=abcdef%d\n", i, i)
				r.Tail(0)
			}
		}()
	}
	wg.Wait()
	if c := r.Tail(0); c.Next != 4000 {
		t.Fatalf("next %d", c.Next)
	}
}

func TestPartialLineIsCapped(t *testing.T) {
	r := NewRing()
	r.Write([]byte(strings.Repeat("x", maxPartial+10)))
	if len(r.partial) > maxPartial {
		t.Fatalf("partial %d bytes", len(r.partial))
	}
	if c := r.Tail(0); len(c.Lines) != 1 {
		t.Fatalf("lines %d", len(c.Lines))
	}
}
