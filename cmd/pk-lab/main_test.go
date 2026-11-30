package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/GSI-HPC/go-clikit/termtext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/platform-kit-org/lab/sim"
)

// runAsCLI is set in a child process of the test binary: the child runs as
// pk-lab, with its own arguments. A command that serves does not return, so
// the test runs it in a process of its own.
const runAsCLI = "PK_LAB_TEST_RUN_CLI"

func TestMain(m *testing.M) {
	if os.Getenv(runAsCLI) != "" {
		os.Args[0] = "pk-lab"
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runCLI runs pk-lab with args in a child process and returns its exit code,
// stdout and stderr.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), runAsCLI+"=1")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), out.String(), errOut.String()
	}
	require.NoError(t, err)
	return 0, out.String(), errOut.String()
}

// hostile is text that acts on a terminal: a color, a write to the clipboard
// (OSC 52) and a carriage return that overwrites the line.
const hostile = "\x1b[31mred\x1b]52;c;aGlp\x07clip\rover"

// assertEscaped fails when out holds a character that acts on the terminal,
// or does not show the hostile text, escaped.
func assertEscaped(t *testing.T, out string) {
	t.Helper()
	for _, c := range []string{"\x1b", "\x07", "\r"} {
		assert.NotContains(t, out, c, "the output holds a control character")
	}
	assert.Contains(t, out, termtext.Escape(hostile), "the output shows the text, escaped")
}

// A wrong command line is an error that names the help. The message is
// escaped: it quotes the command line.
func TestUsageErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"an unknown command":      {[]string{"up"}, "pk-lab: unknown command"},
		"an unknown flag":         {[]string{"render", "--size", "3"}, "pk-lab: unknown flag: --size"},
		"render without --out":    {[]string{"render", "--spec", "lab.yaml"}, "pk-lab: --spec and --out are required"},
		"reach without --spec":    {[]string{"reach"}, "pk-lab: --spec is required"},
		"fleet without --config":  {[]string{"sim", "fleet"}, "pk-lab: --config is required"},
		"an argument too many":    {[]string{"sim", "serve", "generic"}, "pk-lab: "},
		"a hostile flag, escaped": {[]string{"--\x1b]52;c;aGlp\x07"}, `pk-lab: unknown flag: --\x1b]52;c;aGlp\x07`},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, stderr := runCLI(t, tc.args...)
			assert.Equal(t, 1, code)
			assert.Contains(t, stderr, tc.want)
			assert.Contains(t, stderr, "--help", "the error names the help")
			assert.NotContains(t, stderr, "\x1b")
		})
	}
}

// A file that is not there is an error of the command, not a wrong command
// line: the message does not name the help.
func TestRenderReportsAMissingLabFile(t *testing.T) {
	code, _, stderr := runCLI(t, "render", "--spec", filepath.Join(t.TempDir(), "none.yaml"), "--out", t.TempDir())
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "pk-lab: ")
	assert.Contains(t, stderr, "none.yaml")
	assert.NotContains(t, stderr, "--help")
}

// pk-lab render writes the files of the committed lab file.
func TestRenderWritesTheLab(t *testing.T) {
	out := t.TempDir()
	code, _, stderr := runCLI(t, "render", "--spec", filepath.Join("..", "..", "lab.yaml"), "--out", out,
		"--nodes", "1cp+1w", "--accel", "tcg", "--source", "lab.yaml")
	require.Equal(t, 0, code, stderr)
	fleetFile, err := os.ReadFile(filepath.Join(out, "fleet.yaml"))
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(fleetFile), "# Generated from lab.yaml."), "--source names the lab file")
	assert.Equal(t, 2, strings.Count(string(fleetFile), "- name: node-"), "--nodes sets the size")
	assert.Contains(t, string(fleetFile), "accel: tcg")
	env, err := os.ReadFile(filepath.Join(out, "lab.env"))
	require.NoError(t, err)
	assert.Contains(t, string(env), "ACCEL=tcg\n")
}

func TestCompleteFixtures(t *testing.T) {
	_, stdout, _ := runCLI(t, "__complete", "sim", "serve", "--fixture", "")
	assert.Contains(t, strings.Split(stdout, "\n"), "generic")
}

func TestLoggableBlanksSecrets(t *testing.T) {
	// The bodies a BMC sees that carry a secret: a session login, the media
	// credentials of InsertMedia, and an image URL with userinfo (the iBMC's
	// only credential mechanism).
	assert.Equal(t, `{"UserName":"admin","Password":"***"}`,
		loggable([]byte(`{"UserName":"admin","Password":"s3cr\"et"}`)))
	assert.Equal(t, `{"Image":"https://assets/node.iso", "UserName":"media", "Password": "***"}`,
		loggable([]byte("{\"Image\":\"https://assets/node.iso\",\n  \"UserName\":\"media\",\n  \"Password\": \"grant\"}")))
	assert.Equal(t, `{"VmmControlType":"Connect","Image":"https://***@assets/node.iso"}`,
		loggable([]byte(`{"VmmControlType":"Connect","Image":"https://media:grant@assets/node.iso"}`)))

	long := loggable([]byte(`{"Attributes":{"X":"` + strings.Repeat("a", 2000) + `"}}`))
	assert.LessOrEqual(t, len(long), 520, "a long body is cut")
}

// TestSimListenPresentsTheServedCertificate: `sim serve --tls` presents the
// certificate of the simulated BMC. The Certificate resources show it, and a
// replaced identity reaches the wire.
func TestSimListenPresentsTheServedCertificate(t *testing.T) {
	f, err := sim.LoadFixture("generic")
	require.NoError(t, err)
	st := sim.NewState(f)
	ln, err := simListen("127.0.0.1:0", st, true)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() { _ = http.Serve(ln, sim.NewServer(st)) }()
	presented := func() *x509.Certificate {
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		return conn.ConnectionState().PeerCertificates[0]
	}

	require.NotNil(t, st.ServedLeaf(), "the simulated BMC knows its certificate")
	assert.Equal(t, st.ServedLeaf().Raw, presented().Raw)

	next, err := sim.EphemeralCert()
	require.NoError(t, err)
	st.SetServedCertificate(next)
	assert.Equal(t, st.ServedLeaf().Raw, presented().Raw, "a new identity reaches the wire")
}

// Each log line is escaped: the simulator logs the vendor of its fixture and
// the paths that its clients ask for.
func TestLogEscapesEachLine(t *testing.T) {
	generic, err := os.ReadFile(filepath.Join("..", "..", "sim", "fixtures", "generic.yaml"))
	require.NoError(t, err)
	fixture := filepath.Join(t.TempDir(), "hostile.yaml")
	require.NoError(t, os.WriteFile(fixture,
		bytes.Replace(generic, []byte("vendor: Generic"), []byte("vendor: "+strconv.Quote(hostile)), 1), 0o600))

	cmd := exec.Command(os.Args[0], "sim", "serve", "--listen", "127.0.0.1:0", "--fixture", fixture)
	cmd.Env = append(os.Environ(), runAsCLI+"=1")
	stderr, err := cmd.StderrPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(stderr).ReadString('\n')
	require.NoError(t, err)
	assert.Contains(t, line, "sim: serving generic (")
	assertEscaped(t, line)
}
