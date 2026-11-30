package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runAsCLI is set in a child process of the test binary: the child runs as
// metal-lab, with its own arguments.
const runAsCLI = "PK_METAL_LAB_TEST_RUN_CLI"

func TestMain(m *testing.M) {
	if os.Getenv(runAsCLI) != "" {
		os.Args[0] = "metal-lab"
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runCLI runs metal-lab with args in a child process and returns its exit
// code, stdout and stderr.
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

// A wrong command line is an error that names the help. The message is
// escaped: it quotes the command line.
func TestUsageErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"an unknown command":      {[]string{"up"}, "metal-lab: unknown command"},
		"an unknown flag":         {[]string{"render", "--size", "3"}, "metal-lab: unknown flag: --size"},
		"render without --out":    {[]string{"render", "--spec", "lab.yaml"}, "metal-lab: --spec and --out are required"},
		"reach without --spec":    {[]string{"reach"}, "metal-lab: --spec is required"},
		"a hostile flag, escaped": {[]string{"--\x1b]52;c;aGlp\x07"}, `metal-lab: unknown flag: --\x1b]52;c;aGlp\x07`},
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
	assert.Contains(t, stderr, "metal-lab: ")
	assert.Contains(t, stderr, "none.yaml")
	assert.NotContains(t, stderr, "--help")
}

// metal-lab render writes the files of the committed lab file.
func TestRenderWritesTheLab(t *testing.T) {
	out := t.TempDir()
	code, _, stderr := runCLI(t, "render", "--spec", filepath.Join("..", "..", "..", "..", "lab.yaml"), "--out", out,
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
