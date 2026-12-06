package netdiag

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// ── local servers ────────────────────────────────────────────────────────────

// plaintextListener answers every connection with an HTTP response and never
// speaks TLS — a captive portal, a block page, or an http:// service behind an
// https:// URL.
func plaintextListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				// Read the ClientHello first, then answer, then linger before
				// closing. The first version wrote and closed immediately,
				// which reached the client as a CONNECTION RESET rather than
				// as a non-TLS reply — Go reports that as `wsarecv: ... was
				// aborted`, not as a record-header error, and the test failed
				// for the wrong reason. A real interceptor answers and keeps
				// the socket up, which is what is reproduced here.
				buf := make([]byte, 1024)
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				_, _ = c.Read(buf)
				_, _ = c.Write([]byte("HTTP/1.1 302 Found\r\nLocation: http://portal.example/\r\n\r\n"))
				time.Sleep(300 * time.Millisecond)
			}(c)
		}
	}()
	return ln.Addr().String()
}

func selfSignedCert(t *testing.T, name string) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{name},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// tlsListener speaks real TLS. It is the control: a genuine TLS peer that a
// client may still reject (untrusted certificate) must never be mistaken for a
// plaintext interceptor.
func tlsListener(t *testing.T) string {
	t.Helper()
	cert := selfSignedCert(t, "local.test")
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.(*tls.Conn).Handshake()
			}(c)
		}
	}()
	return ln.Addr().String()
}

// rejectingTLSListener is a real TLS implementation that refuses the handshake
// with an alert. For the SNI control that must count as "a TLS peer answered".
func rejectingTLSListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				sc := tls.Server(c, &tls.Config{
					GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
						return nil, errors.New("no configuration for this name")
					},
				})
				_ = sc.Handshake()
			}(c)
		}
	}()
	return ln.Addr().String()
}

func handshakeTo(t *testing.T, addr, serverName string) error {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return tls.Client(conn, &tls.Config{ServerName: serverName}).Handshake()
}

// ── the detector, against real peers ─────────────────────────────────────────

func TestPlaintextPeerIsDetectedAsNotTLS(t *testing.T) {
	err := handshakeTo(t, plaintextListener(t), "anything.test")
	if err == nil {
		t.Fatal("handshake against a plaintext server unexpectedly succeeded")
	}
	if !looksNotTLS(err) {
		t.Errorf("looksNotTLS(%v) = false, want true — this is the reported failure", err)
	}
}

func TestRealTLSPeerIsNotReportedAsPlaintext(t *testing.T) {
	// CONTROL. The certificate is untrusted so the handshake still fails — but
	// it fails as TLS, and must not be reported as interception. Without this,
	// a looksNotTLS that always returned true would pass the test above.
	err := handshakeTo(t, tlsListener(t), "local.test")
	if err == nil {
		t.Fatal("expected an untrusted-certificate failure")
	}
	if looksNotTLS(err) {
		t.Errorf("a genuine TLS peer was reported as plaintext: %v", err)
	}
}

func TestTLSAlertCountsAsATLSAnswer(t *testing.T) {
	err := handshakeTo(t, rejectingTLSListener(t), "local.test")
	if err == nil {
		t.Fatal("expected the server to refuse")
	}
	if looksNotTLS(err) {
		t.Errorf("a TLS alert was reported as plaintext: %v", err)
	}
	if !isTLSAlert(err) {
		t.Errorf("isTLSAlert(%v) = false, want true", err)
	}
}

func TestLooksNotTLSIgnoresNil(t *testing.T) {
	if looksNotTLS(nil) || isTLSAlert(nil) {
		t.Error("nil must not be classified as a failure")
	}
}

// ── the SNI control ──────────────────────────────────────────────────────────

func TestSNIControlPlaintextPeerDoesNotSpeakTLS(t *testing.T) {
	c := runSNIControl(context.Background(), plaintextListener(t))
	if !c.Ran {
		t.Fatal("control did not run")
	}
	if c.SpokeTLS {
		t.Error("a plaintext peer was recorded as speaking TLS — this would flip the verdict from ip_filtered to sni_filtered")
	}
}

func TestSNIControlRefusingTLSPeerCountsAsTLS(t *testing.T) {
	// CONTROL, and the load-bearing half: Cloudflare will refuse a hostname it
	// does not serve on that address, and that refusal is the healthy answer.
	c := runSNIControl(context.Background(), rejectingTLSListener(t))
	if !c.SpokeTLS {
		t.Errorf("a refusing TLS peer was not counted as a TLS answer: %v", c.Error)
	}
}

func TestSNIControlSkippedWithNothingToDial(t *testing.T) {
	c := runSNIControl(context.Background(), sniAddr(""))
	if c.Ran || c.Skipped == "" {
		t.Errorf("expected a skip with a reason, got %+v", c)
	}
}

// ── the verdict ──────────────────────────────────────────────────────────────

func ok(label string) Probe { return Probe{Label: label, Stage: "ok", HTTPStatus: 200} }
func notTLS(label string) Probe {
	return Probe{Label: label, Stage: "tls", NotTLS: true, Error: "record header"}
}
func dnsFail(label string) Probe {
	return Probe{Label: label, Stage: "dns", Error: "no such host"}
}
func tcpFail(label string) Probe {
	return Probe{Label: label, Stage: "tcp", Error: "connection refused"}
}

func report(antra, controls []Probe, sni SNIControl) Report {
	r := Report{Antra: antra, Controls: controls, SNI: sni}
	verdictFor(&r)
	return r
}

func TestVerdictAllHealthy(t *testing.T) {
	r := report([]Probe{ok("a"), ok("b")}, []Probe{ok("c")}, SNIControl{})
	if r.Verdict != "ok" {
		t.Errorf("verdict = %q, want ok", r.Verdict)
	}
}

func TestVerdictNoInternetBeatsEverythingElse(t *testing.T) {
	// The ordering is the design: with the controls down too, calling this a
	// block on Antra would send the user chasing the wrong thing.
	r := report(
		[]Probe{notTLS("a"), notTLS("b")},
		[]Probe{dnsFail("github"), dnsFail("cloudflare")},
		SNIControl{Ran: true, SpokeTLS: true},
	)
	if r.Verdict != "no_internet" {
		t.Errorf("verdict = %q, want no_internet", r.Verdict)
	}
	// CONTROL: with the controls healthy, the identical Antra failures give the
	// specific verdict — so the branch above is about the controls, not about
	// swallowing every failure.
	r = report(
		[]Probe{notTLS("a"), notTLS("b")},
		[]Probe{ok("github"), ok("cloudflare")},
		SNIControl{Ran: true, SpokeTLS: true},
	)
	if r.Verdict != "sni_filtered" {
		t.Errorf("with healthy controls, verdict = %q, want sni_filtered", r.Verdict)
	}
}

func TestVerdictSeparatesHostnameFilteringFromAddressFiltering(t *testing.T) {
	// This is the whole reason the SNI control exists: identical Antra
	// symptoms, and the ONLY difference is whether the same address answered
	// with TLS under a different name.
	antra := []Probe{notTLS("tidal"), notTLS("qobuz")}
	controls := []Probe{ok("github"), ok("cloudflare")}

	if got := report(antra, controls, SNIControl{Ran: true, SpokeTLS: true}).Verdict; got != "sni_filtered" {
		t.Errorf("same address answering under another name: verdict = %q, want sni_filtered", got)
	}
	if got := report(antra, controls, SNIControl{Ran: true, SpokeTLS: false}).Verdict; got != "ip_filtered" {
		t.Errorf("same address refusing every name: verdict = %q, want ip_filtered", got)
	}
	// With no control at all it must not guess between the two.
	if got := report(antra, controls, SNIControl{}).Verdict; got != "intercepted" {
		t.Errorf("no SNI control: verdict = %q, want the non-committal intercepted", got)
	}
}

func TestVerdictDNSAndRefusedConnections(t *testing.T) {
	controls := []Probe{ok("github"), ok("cloudflare")}
	if got := report([]Probe{dnsFail("a"), dnsFail("b")}, controls, SNIControl{}).Verdict; got != "dns_blocked" {
		t.Errorf("verdict = %q, want dns_blocked", got)
	}
	if got := report([]Probe{tcpFail("a"), tcpFail("b")}, controls, SNIControl{}).Verdict; got != "connection_refused" {
		t.Errorf("verdict = %q, want connection_refused", got)
	}
	// One host down is a server problem, not a user problem, and must not be
	// reported as a block.
	if got := report([]Probe{ok("a"), tcpFail("b")}, controls, SNIControl{}).Verdict; got != "partial" {
		t.Errorf("verdict = %q, want partial", got)
	}
}

func TestEveryVerdictCarriesAReadableSummary(t *testing.T) {
	controls := []Probe{ok("github"), ok("cloudflare")}
	cases := []Report{
		report([]Probe{ok("a")}, controls, SNIControl{}),
		report([]Probe{notTLS("a")}, controls, SNIControl{Ran: true, SpokeTLS: true}),
		report([]Probe{notTLS("a")}, controls, SNIControl{Ran: true}),
		report([]Probe{dnsFail("a")}, controls, SNIControl{}),
		report([]Probe{tcpFail("a")}, controls, SNIControl{}),
		report([]Probe{notTLS("a")}, []Probe{dnsFail("g"), dnsFail("c")}, SNIControl{}),
	}
	for _, r := range cases {
		if r.Verdict == "" || r.Summary == "" {
			t.Errorf("verdict %q has summary %q", r.Verdict, r.Summary)
		}
		if strings.Contains(r.Summary, "WRONG_VERSION") || strings.Contains(r.Summary, "tls.") {
			t.Errorf("summary leaks a raw error to the user: %q", r.Summary)
		}
	}
}

// ── HTTPS inspection ─────────────────────────────────────────────────────────

func issued(label, issuer string) Probe {
	p := ok(label)
	p.CertIssuer = issuer
	return p
}

func TestInspectionDetectedWhenUnrelatedCAsCollapse(t *testing.T) {
	// api.github.com and www.cloudflare.com use different CAs in reality, so
	// one issuer across both means something re-signed them.
	got := detectInspection(
		[]Probe{issued("github", "Kaspersky Personal Root"), issued("cloudflare", "Kaspersky Personal Root")},
		[]Probe{issued("tidal", "Kaspersky Personal Root")},
	)
	if got != "Kaspersky Personal Root" {
		t.Errorf("detectInspection = %q, want the interceptor's name", got)
	}
}

func TestInspectionNotReportedForRealCAs(t *testing.T) {
	// CONTROL, and the regression this replaced: the first implementation was a
	// name allowlist, and a live run showed Cloudflare serving these hosts via
	// Google Trust Services intermediates "YE1"/"YE2" that were not on it — so a
	// healthy machine was reported as being intercepted.
	if got := detectInspection(
		[]Probe{issued("github", "Sectigo Public Server Authentication CA DV E36"), issued("cloudflare", "WE1")},
		[]Probe{issued("tidal", "YE2"), issued("apple", "YE2")},
	); got != "" {
		t.Errorf("healthy diverse CAs reported as inspection: %q", got)
	}
	// A single control cannot establish diversity, so it must stay silent
	// rather than guess.
	if got := detectInspection(
		[]Probe{issued("github", "YE2")},
		[]Probe{issued("tidal", "YE2")},
	); got != "" {
		t.Errorf("one control was enough to claim inspection: %q", got)
	}
	// Collapsed controls but a DIFFERENT Antra issuer is not a coherent
	// interception story either.
	if got := detectInspection(
		[]Probe{issued("github", "Corp CA"), issued("cloudflare", "Corp CA")},
		[]Probe{issued("tidal", "YE2")},
	); got != "" {
		t.Errorf("inconsistent issuers reported as inspection: %q", got)
	}
}

// ── the copied report ────────────────────────────────────────────────────────

func TestProxyCredentialsAreRedacted(t *testing.T) {
	got := redactProxy("http://alice:hunter2@proxy.corp:8080")
	if strings.Contains(got, "hunter2") || strings.Contains(got, "alice") {
		t.Errorf("credentials survived redaction: %q", got)
	}
	if !strings.Contains(got, "proxy.corp:8080") {
		t.Errorf("redaction lost the host, which is the useful part: %q", got)
	}
	// CONTROL: a proxy with no credentials must be reported verbatim.
	if got := redactProxy("http://proxy.corp:8080"); got != "http://proxy.corp:8080" {
		t.Errorf("credential-free proxy was altered: %q", got)
	}
}

func TestReportRedactsCredentials(t *testing.T) {
	r := Report{
		GeneratedAt: "2026-12-06T00:00:00Z", OS: "linux", Arch: "amd64",
		Proxy: redactProxy("http://bob:s3cret@proxy.corp:8080"),
		Antra: []Probe{{Label: "Gateway", Host: "go.anandserver.cfd", Stage: "tls", NotTLS: true,
			Error: `Get "https://carol:pw9@go.anandserver.cfd/": record header error`}},
		Controls: []Probe{{Label: "General internet (GitHub)", Host: "api.github.com", Stage: "ok", HTTPStatus: 200}},
		SNI:      SNIControl{Ran: true, IP: "104.21.4.187:443", ServerName: sniControlName, SpokeTLS: true},
	}
	verdictFor(&r)
	text := Render(&r)
	for _, want := range []string{"Antra network diagnostic", "linux/amd64", "go.anandserver.cfd", "NOT-TLS", "api.github.com", sniControlName, r.Verdict, "Go's TLS stack"} {
		if !strings.Contains(text, want) {
			t.Errorf("report is missing %q:\n%s", want, text)
		}
	}
	for _, secret := range []string{"s3cret", "bob", "pw9", "carol"} {
		if strings.Contains(text, secret) {
			t.Errorf("report carries %q:\n%s", secret, text)
		}
	}
}
