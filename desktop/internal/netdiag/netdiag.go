// Package netdiag answers "why can't Antra reach its servers?". It probes each
// host (DNS, TCP, TLS, HTTP), runs an SNI control, and turns the result into one verdict.
//
// A peer that answers on 443 with something that is not TLS (Go: tls.RecordHeaderError,
// OpenSSL: WRONG_VERSION_NUMBER) means a device on the path replied instead of the server.
// The SNI control tells hostname filtering from address filtering. Go's TLS stack is not
// the engine's, so a pass here is about the network path, not about any one library.
package netdiag

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	probeTimeout = 8 * time.Second
	// Only ever a name in a ClientHello; no request is sent to it.
	sniControlName = "www.cloudflare.com"
)

// Host is one thing to probe.
type Host struct{ Label, Host string }

// Controls are reachable for everyone: they separate "no internet" from "cannot reach Antra".
var Controls = []Host{
	{"General internet (GitHub)", "api.github.com"},
	{"Cloudflare-hosted control", sniControlName},
}

// Probe is one host, taken as far as it gets. Stage: dns | tcp | tls | http | ok.
type Probe struct {
	Label       string   `json:"label"`
	Host        string   `json:"host"`
	IPs         []string `json:"ips,omitempty"`
	Stage       string   `json:"stage"`
	Error       string   `json:"error,omitempty"`
	NotTLS      bool     `json:"notTls,omitempty"`
	TLSVersion  string   `json:"tlsVersion,omitempty"`
	CertIssuer  string   `json:"certIssuer,omitempty"`
	CertSubject string   `json:"certSubject,omitempty"`
	HTTPStatus  int      `json:"httpStatus,omitempty"`
	ElapsedMS   int64    `json:"elapsedMs"`
}

// SNIControl dials an address that just failed and offers a reputable name:
// a TLS answer (even an alert) means the name is filtered, junk means the address is.
type SNIControl struct {
	Ran        bool   `json:"ran"`
	IP         string `json:"ip,omitempty"`
	ServerName string `json:"serverName,omitempty"`
	SpokeTLS   bool   `json:"spokeTls"`
	Error      string `json:"error,omitempty"`
	Skipped    string `json:"skipped,omitempty"`
}

// Report is what the UI renders; Text is the same thing for the Copy button. No credentials.
type Report struct {
	GeneratedAt string     `json:"generatedAt"`
	OS          string     `json:"os"`
	Arch        string     `json:"arch"`
	Proxy       string     `json:"proxy,omitempty"`
	Antra       []Probe    `json:"antra"`
	Controls    []Probe    `json:"controls"`
	SNI         SNIControl `json:"sni"`
	Verdict     string     `json:"verdict"`
	Summary     string     `json:"summary"`
	Advice      string     `json:"advice,omitempty"`
	Text        string     `json:"text,omitempty"`
}

func looksNotTLS(err error) bool {
	if err == nil {
		return false
	}
	var rhe tls.RecordHeaderError
	if errors.As(err, &rhe) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "first record does not look like a tls handshake") ||
		strings.Contains(s, "record header") || strings.Contains(s, "wrong version number")
}

// isTLSAlert: the peer sent a real TLS alert, a refusal from an actual TLS implementation.
// The "remote error: tls:" prefix is the signal, whatever description follows.
func isTLSAlert(err error) bool {
	if err == nil {
		return false
	}
	var ae tls.AlertError
	if errors.As(err, &ae) {
		return true
	}
	return strings.HasPrefix(strings.ToLower(err.Error()), "remote error: tls:")
}

func probeHost(ctx context.Context, label, host string) Probe {
	started := time.Now()
	r := Probe{Label: label, Host: host, Stage: "dns"}
	defer func() { r.ElapsedMS = time.Since(started).Milliseconds(); r.Error = redactText(r.Error) }()

	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	sort.Strings(ips)
	r.IPs = ips

	r.Stage = "tcp"
	conn, err := (&net.Dialer{Timeout: probeTimeout}).DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Stage = "tls"
	_ = conn.SetDeadline(time.Now().Add(probeTimeout))
	tc := tls.Client(conn, &tls.Config{ServerName: host})
	if err := tc.HandshakeContext(ctx); err != nil {
		r.Error, r.NotTLS = err.Error(), looksNotTLS(err)
		_ = conn.Close()
		return r
	}
	st := tc.ConnectionState()
	r.TLSVersion = tlsVersionName(st.Version)
	if len(st.PeerCertificates) > 0 {
		r.CertIssuer = st.PeerCertificates[0].Issuer.CommonName
		r.CertSubject = st.PeerCertificates[0].Subject.CommonName
	}
	_ = tc.Close()

	// The handshake is the finding; a non-200 from a healthy server is not a network failure.
	r.Stage = "http"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	resp, err := (&http.Client{Timeout: probeTimeout}).Do(req)
	if err != nil {
		r.Error, r.NotTLS = err.Error(), r.NotTLS || looksNotTLS(err)
		return r
	}
	resp.Body.Close()
	r.HTTPStatus, r.Stage = resp.StatusCode, "ok"
	return r
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	}
	return fmt.Sprintf("0x%04x", v)
}

// runSNIControl dials addr (host:port) and offers sniControlName.
func runSNIControl(ctx context.Context, addr string) SNIControl {
	c := SNIControl{IP: addr, ServerName: sniControlName}
	if addr == "" {
		c.Skipped = "no host resolved to an address, so there was nothing to dial"
		return c
	}
	c.Ran = true
	conn, err := (&net.Dialer{Timeout: probeTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		c.Error = err.Error()
		return c
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(probeTimeout))
	err = tls.Client(conn, &tls.Config{ServerName: sniControlName}).HandshakeContext(ctx)
	if err == nil {
		c.SpokeTLS = true
		return c
	}
	c.Error = err.Error()
	c.SpokeTLS = isTLSAlert(err) && !looksNotTLS(err)
	return c
}

func sniAddr(ip string) string {
	if ip == "" {
		return ""
	}
	return net.JoinHostPort(ip, "443")
}

func proxySummary() string {
	var out []string
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			out = append(out, k+"="+redactProxy(v))
		}
	}
	if len(out) == 0 {
		if u, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: "go.anandserver.cfd"}}); err == nil && u != nil {
			out = append(out, "effective="+redactProxy(u.String()))
		}
	}
	return strings.Join(out, ", ")
}

// userinfo matches credentials before an @, with or without a scheme ("user:pw@host:3128" is a valid proxy value).
var userinfo = regexp.MustCompile(`(?i)((?:[a-z][a-z0-9+.-]*://)?)[^/\s@]+@`)

func redactText(s string) string { return userinfo.ReplaceAllString(s, "${1}***@") }

func redactProxy(raw string) string { return redactText(raw) }

// verdictFor: the ORDER is the design; each branch is reached only when the cheaper,
// likelier explanation above it is ruled out.
func verdictFor(r *Report) {
	ok, notTLS, dnsFail, tcpFail := 0, 0, 0, 0
	for _, p := range r.Antra {
		switch {
		case p.Stage == "ok":
			ok++
		case p.NotTLS:
			notTLS++
		case p.Stage == "dns":
			dnsFail++
		case p.Stage == "tcp":
			tcpFail++
		}
	}
	mitm := detectInspection(r.Controls, r.Antra)
	controlsOK := 0
	for _, p := range r.Controls {
		if p.Stage == "ok" {
			controlsOK++
		}
	}
	switch {
	case ok == len(r.Antra):
		r.Verdict, r.Summary = "ok", "Every Antra server and source was reachable from this machine."
		r.Advice = "If downloads still fail, the cause is not the network path. Please attach the activity log."
	case controlsOK == 0:
		r.Verdict = "no_internet"
		r.Summary = "This machine could not reach anything, including GitHub, so this is a general connectivity problem and not something specific to Antra."
		r.Advice = "Check that you are online, then run this again."
	case mitm != "":
		r.Verdict = "https_inspection"
		r.Summary = fmt.Sprintf("HTTPS traffic on this machine is being inspected by %q rather than served by the real certificate.", mitm)
		r.Advice = "That is usually antivirus HTTPS scanning, a corporate firewall or a proxy. Exempt the Antra domains from HTTPS inspection, or use a different network."
	case dnsFail == len(r.Antra):
		r.Verdict = "dns_blocked"
		r.Summary = "None of the Antra hostnames could be looked up, while other sites resolved fine, so your DNS resolver is refusing them."
		r.Advice = "Switch DNS to 1.1.1.1 or 8.8.8.8, or turn off DNS-level filtering, and try again."
	case notTLS > 0 && r.SNI.Ran && r.SNI.SpokeTLS:
		r.Verdict = "sni_filtered"
		r.Summary = "Something on your network is blocking connections by hostname: the same server address answers normally under a different name, but refuses the Antra ones."
		r.Advice = "This is usually an ISP filter, a router security feature, or a school or workplace network. A VPN fixes it. It is not a problem with the Antra servers."
	case notTLS > 0 && r.SNI.Ran && !r.SNI.SpokeTLS:
		r.Verdict = "ip_filtered"
		r.Summary = "Connections to the Antra servers' addresses are being intercepted whatever hostname is asked for, so the block is on the address range rather than on the Antra names."
		r.Advice = "A VPN fixes this. On a corporate or campus network the block is likely deliberate."
	case notTLS > 0:
		r.Verdict = "intercepted"
		r.Summary = "The Antra servers answered with something that is not HTTPS, which means a device on your network replied instead of the server."
		r.Advice = "A VPN, proxy, firewall or public Wi-Fi sign-in page is the usual cause. Try another network or turn a VPN on."
	// Partial comes after interception: failures with the interception signature are not "one server is down".
	case ok > 0:
		r.Verdict = "partial"
		r.Summary = fmt.Sprintf("%d of %d Antra servers were reachable and the rest failed.", ok, len(r.Antra))
		r.Advice = "That usually means one server is down rather than a problem on your side. Please attach this report."
	case tcpFail > 0:
		r.Verdict = "connection_refused"
		r.Summary = "The Antra servers resolved but would not accept a connection, while other sites did."
		r.Advice = "A firewall is the usual cause. Try another network or turn a VPN on."
	default:
		r.Verdict = "unreachable"
		r.Summary = "The Antra servers could not be reached, though the rest of the internet works from this machine."
		r.Advice = "A VPN usually fixes this. Please attach this report."
	}
}

// detectInspection uses CA diversity, with no allowlist of CA names (an allowlist
// reported healthy machines as intercepted when Cloudflare rotated intermediates).
// Two controls served by different real CAs collapsing to ONE issuer means a proxy
// re-signed them; it stays silent with fewer than two observed issuers.
func detectInspection(controls, antra []Probe) string {
	seen, observed, first := map[string]bool{}, 0, ""
	for _, p := range controls {
		if p.CertIssuer != "" {
			seen[strings.ToLower(p.CertIssuer)] = true
			observed++
			if first == "" {
				first = p.CertIssuer
			}
		}
	}
	if observed < 2 || len(seen) != 1 {
		return ""
	}
	for _, p := range antra {
		if p.CertIssuer != "" && !seen[strings.ToLower(p.CertIssuer)] {
			return ""
		}
	}
	return first
}

// Diagnose probes every target plus the controls. Read-only: it sends one GET of "/" per host.
func Diagnose(ctx context.Context, targets []Host) Report {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	r := Report{GeneratedAt: time.Now().UTC().Format(time.RFC3339), OS: runtime.GOOS, Arch: runtime.GOARCH, Proxy: proxySummary()}
	for _, h := range targets {
		r.Antra = append(r.Antra, probeHost(ctx, h.Label, h.Host))
	}
	for _, h := range Controls {
		r.Controls = append(r.Controls, probeHost(ctx, h.Label, h.Host))
	}
	ip := ""
	for _, p := range r.Antra { // prefer an address that failed: it is the one the verdict is about
		if len(p.IPs) > 0 && p.Stage != "ok" {
			ip = p.IPs[0]
			break
		}
	}
	if ip == "" {
		for _, p := range r.Antra {
			if len(p.IPs) > 0 {
				ip = p.IPs[0]
				break
			}
		}
	}
	r.SNI = runSNIControl(ctx, sniAddr(ip))
	verdictFor(&r)
	r.Text = Render(&r)
	return r
}

// Render is the copyable report: proxy userinfo and any URL credentials in error text are redacted.
func Render(r *Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Antra network diagnostic - %s\nPlatform: %s/%s\n", r.GeneratedAt, r.OS, r.Arch)
	if r.Proxy != "" {
		fmt.Fprintf(&b, "Proxy: %s\n", redactText(r.Proxy))
	}
	fmt.Fprintf(&b, "Verdict: %s - %s\n\n", r.Verdict, r.Summary)
	write := func(title string, ps []Probe) {
		fmt.Fprintf(&b, "%s\n", title)
		for _, p := range ps {
			line := fmt.Sprintf("  %-28s %-26s %-5s", p.Label, p.Host, p.Stage)
			if p.HTTPStatus != 0 {
				line += fmt.Sprintf(" HTTP %d", p.HTTPStatus)
			}
			if p.NotTLS {
				line += " NOT-TLS"
			}
			if p.CertIssuer != "" {
				line += " cert=" + p.CertIssuer
			}
			if p.Error != "" {
				line += " err=" + truncate(redactText(p.Error), 120)
			}
			fmt.Fprintln(&b, line)
		}
		fmt.Fprintln(&b)
	}
	write("Antra hosts:", r.Antra)
	write("Controls:", r.Controls)
	fmt.Fprintf(&b, "SNI control (same address, different hostname):\n")
	switch {
	case !r.SNI.Ran:
		fmt.Fprintf(&b, "  skipped - %s\n", r.SNI.Skipped)
	case r.SNI.SpokeTLS:
		fmt.Fprintf(&b, "  %s as %q: answered with TLS\n", r.SNI.IP, r.SNI.ServerName)
	default:
		fmt.Fprintf(&b, "  %s as %q: did NOT answer with TLS (%s)\n", r.SNI.IP, r.SNI.ServerName, truncate(redactText(r.SNI.Error), 120))
	}
	fmt.Fprintf(&b, "\nNote: probed with Go's TLS stack, which is not the one every download source uses.\nA host that passes here can still fail there.\n")
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
