// Package reach checks that a workstation reaches the endpoints that a lab
// needs outside it: what the workstation downloads, and what the machines of
// the lab reach through its NAT. A scenario gives the list of the endpoints.
package reach

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"
)

// The protocols a Probe speaks.
const (
	// ProbeDNS asks a DNS server, over UDP port 53, for the address of the
	// Name of the probe.
	ProbeDNS = "dns"
	// ProbeNTP asks an NTP server, over UDP port 123, for the time.
	ProbeNTP = "ntp"
	// ProbeHTTPS sends a GET and accepts any HTTP answer: a registry answers
	// 401 to a client without a token, and that proves the path is open. It
	// follows redirects, so a registry that sends its clients to a mirror
	// (registry.k8s.io) is checked together with that mirror.
	ProbeHTTPS = "https"
	// ProbeTLS opens a TLS connection and checks the certificate, for a
	// host that answers no plain GET (a gRPC service, a CDN).
	ProbeTLS = "tls"
)

// Who reaches an endpoint, and so how the probe reaches it.
const (
	// FromWorkstation is a request of the workstation itself: a program in
	// the kind cluster, Docker, go. It goes through the workstation's proxy,
	// if one is set.
	FromWorkstation = "workstation"
	// FromMachines is a request of the machines of the lab. They go through
	// the workstation's NAT, without its proxy and with their own DNS servers.
	FromMachines = "machines"
)

// Probe is one endpoint the lab needs from outside the workstation.
type Probe struct {
	Kind   string `yaml:"kind"`   // ProbeDNS, ProbeNTP, ProbeHTTPS or ProbeTLS
	Target string `yaml:"target"` // host:port, or the URL for ProbeHTTPS
	Who    string `yaml:"who"`    // FromWorkstation or FromMachines
	For    string `yaml:"for"`    // what needs it, a few words
	// Optional is true for an endpoint the lab works without, slower or
	// with less: the table warns and does not count a miss.
	Optional bool `yaml:"optional,omitempty"`
	// Proxy is the proxy URL the machines use for HTTPS; empty is none.
	Proxy string `yaml:"proxy,omitempty"`
	// Name is the name that a ProbeDNS asks the server for.
	Name string `yaml:"name,omitempty"`
	// Fix says what to do when the endpoint does not answer. The table
	// shows each fix one time.
	Fix string `yaml:"fix,omitempty"`
}

func (p Probe) String() string {
	s := p.Kind + " " + p.Target
	if p.Kind == ProbeHTTPS {
		s = p.Target
	}
	if p.Proxy != "" {
		s += " via proxy"
	}
	return s
}

// Reach is the outcome of one probe.
type Reach struct {
	Probe
	Err  error         // nil when the endpoint answered
	Took time.Duration // how long the answer took
	Note string        // what answered, for example "HTTP 401"
}

// ProbeTimeout is how long a probe waits for an answer.
const ProbeTimeout = 5 * time.Second

// Check runs the probes in parallel, each for at most timeout, and returns
// their outcomes in the order of probes.
func Check(ctx context.Context, probes []Probe, timeout time.Duration) []Reach {
	out := make([]Reach, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			start := time.Now()
			note, err := check(ctx, p)
			out[i] = Reach{Probe: p, Err: explain(err, timeout), Took: time.Since(start), Note: note}
		})
	}
	wg.Wait()
	return out
}

func check(ctx context.Context, p Probe) (string, error) {
	switch p.Kind {
	case ProbeDNS:
		return checkDNS(ctx, p.Target, p.Name)
	case ProbeNTP:
		return checkNTP(ctx, p.Target)
	case ProbeHTTPS:
		return checkHTTPS(ctx, p.Target, proxyOf(p))
	case ProbeTLS:
		if p.Proxy != "" {
			// Through a proxy, a TLS connection is a CONNECT; any HTTP
			// answer at the end of it proves the way is open.
			return checkHTTPS(ctx, "https://"+p.Target+"/", proxyOf(p))
		}
		return checkTLS(ctx, p.Target)
	}
	return "", fmt.Errorf("unknown probe kind %q", p.Kind)
}

// proxyOf is how a probe finds its proxy: the workstation's own requests
// use its environment, the machines' the proxy of the probe, if any.
func proxyOf(p Probe) func(*http.Request) (*url.URL, error) {
	if p.Who == FromWorkstation {
		return workstationProxy
	}
	if p.Proxy == "" {
		return nil
	}
	return func(*http.Request) (*url.URL, error) { return url.Parse(p.Proxy) }
}

// checkDNS asks server for the address of name, as a machine does.
func checkDNS(ctx context.Context, server, name string) (string, error) {
	if name == "" {
		return "", errors.New("the probe has no name to ask the DNS server for")
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, server)
	}}
	addrs, err := r.LookupHost(ctx, name)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s has %d address(es)", name, len(addrs)), nil
}

// checkNTP sends an SNTP client request (RFC 4330) and waits for a server
// answer.
func checkNTP(ctx context.Context, server string) (string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", server)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	req := make([]byte, 48)
	req[0] = 0x23 // leap 0, version 4, mode 3 (client)
	if _, err := conn.Write(req); err != nil {
		return "", err
	}
	resp := make([]byte, 48)
	n, err := conn.Read(resp)
	if err != nil {
		return "", err
	}
	if n < 48 || resp[0]&0x07 != 4 {
		return "", errors.New("the answer is not an NTP server reply")
	}
	if resp[1] == 0 {
		return "", errors.New("the server is not synchronized (stratum 0)")
	}
	if binary.BigEndian.Uint32(resp[40:44]) == 0 {
		return "", errors.New("the reply has no time")
	}
	return fmt.Sprintf("stratum %d", resp[1]), nil
}

// probeRoots are the CAs the probes trust; nil is the system's. Tests set it.
var probeRoots *x509.CertPool

// workstationProxy picks the proxy of the workstation's own requests. Tests
// set it: http.ProxyFromEnvironment reads the environment only once.
var workstationProxy = http.ProxyFromEnvironment

// checkHTTPS sends a GET, through proxy unless it is nil, and accepts any
// HTTP status.
func checkHTTPS(ctx context.Context, target string, proxy func(*http.Request) (*url.URL, error)) (string, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = proxy
	tr.TLSClientConfig = &tls.Config{RootCAs: probeRoots, MinVersion: tls.VersionTLS12}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	note := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if resp.Request.URL.Host != req.URL.Host {
		note += " from " + resp.Request.URL.Host
	}
	return note, nil
}

// checkTLS opens a TLS connection and verifies the certificate.
func checkTLS(ctx context.Context, target string) (string, error) {
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		return "", err
	}
	d := &tls.Dialer{Config: &tls.Config{ServerName: host, RootCAs: probeRoots, MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		return "", err
	}
	_ = conn.Close()
	return "TLS handshake", nil
}

// explain turns a network error into the words a person can act on.
func explain(err error, timeout time.Duration) error {
	if err == nil {
		return nil
	}
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	switch {
	case errors.As(err, &certErr):
		return fmt.Errorf("the certificate is not trusted, so something on the way answers in place of the server (a captive portal or a TLS proxy): %w", err)
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return fmt.Errorf("no answer in %s: a firewall on the way drops the packets", timeout)
	case errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("connection refused: a firewall on the way rejects the port: %w", err)
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return fmt.Errorf("no route: %w", err)
	case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		return fmt.Errorf("the name does not resolve: %w", err)
	}
	return err
}

// FormatReach writes the outcomes as a table, one line per probe, in the
// style of lab:doctor: "ok", "MISS" for a probe the lab needs, "warn" for an
// optional one. Below the table, it writes the fix of each probe that got no
// answer. It returns the number of MISS lines.
func FormatReach(w io.Writer, rs []Reach) int {
	var b bytes.Buffer
	widths := [3]int{len("who"), len("endpoint"), len("for")}
	for _, r := range rs {
		widths[0] = max(widths[0], len(r.Who))
		widths[1] = max(widths[1], len(r.String()))
		widths[2] = max(widths[2], len(r.For))
	}
	row := func(mark, who, endpoint, what, result string) {
		fmt.Fprintf(&b, "%-6s%-*s  %-*s  %-*s  %s\n", mark, widths[0], who, widths[1], endpoint, widths[2], what, result)
	}
	row("", "who", "endpoint", "for", "result")
	misses := 0
	for _, r := range rs {
		mark, result := "ok", r.Note+", "+r.Took.Round(time.Millisecond).String()
		if r.Err != nil {
			mark, result = "MISS", r.Err.Error()
			if r.Optional {
				mark = "warn"
			} else {
				misses++
			}
		}
		row(mark, r.Who, r.String(), r.For, result)
	}
	var shown []string
	for _, r := range rs {
		if r.Err == nil {
			continue
		}
		fix := r.Fix
		if fix == "" || slices.Contains(shown, fix) {
			continue
		}
		shown = append(shown, fix)
		fmt.Fprintf(&b, "      fix: %s\n", fix)
	}
	_, _ = w.Write(b.Bytes())
	return misses
}
