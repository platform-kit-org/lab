package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/platform-kit-org/lab/sim/fleet"
	"github.com/platform-kit-org/lab/spec"
)

// writeLab writes a lab file with n machines and a kind cluster into a new
// folder, and returns the path of the lab file.
func writeLab(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("machines:\n")
	for i := 1; i <= n; i++ {
		b.WriteString("  - { name: m" + strconv.Itoa(i) + ", memoryMiB: 1024, cpus: 1 }\n")
	}
	b.WriteString("accel: tcg\nkindCluster:\n  config: kind.yaml\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "kind.yaml"), []byte("kind: Cluster\nname: of-the-test\n"), 0o600))
	path := filepath.Join(dir, "lab.yaml")
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o600))
	return path
}

// pk-lab render writes the fleet file, the tap list and the inventory. The
// inventory names the kind cluster by the name in its definition, and the
// kubeconfig in the lab directory.
func TestRenderWritesTheLabDirectory(t *testing.T) {
	lab, dir := writeLab(t, 2), t.TempDir()
	code, _, stderr := runCLI(t, "render", "--lab", lab, "--dir", dir, "--source", "lab.yaml")
	require.Equal(t, 0, code, stderr)

	raw, err := os.ReadFile(filepath.Join(dir, "generated", "fleet.yaml"))
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(raw), "# Generated from lab.yaml."), "--source names the lab file")
	cfg, err := fleet.Parse(raw)
	require.NoError(t, err)
	assert.Len(t, cfg.Machines, 2)
	// Each lab keeps its disks and its image cache in its own directory, so
	// two labs share nothing, and the folder that the fleet starts in does
	// not matter.
	assert.Equal(t, filepath.Join(dir, "state"), cfg.StateDir)
	assert.Equal(t, filepath.Join(dir, "cache"), cfg.MediaCache)
	taps, err := os.ReadFile(filepath.Join(dir, "generated", "taps"))
	require.NoError(t, err)
	assert.Equal(t, "pktap1\npktap2\n", string(taps))

	inv, err := spec.LoadInventory(dir)
	require.NoError(t, err)
	require.NotNil(t, inv.KindCluster)
	assert.Equal(t, "of-the-test", inv.KindCluster.Name)
	assert.Equal(t, filepath.Join(filepath.Dir(lab), "kind.yaml"), inv.KindCluster.Config, "the path is relative to the lab file")
	assert.Equal(t, filepath.Join(dir, "kubeconfig"), inv.KindCluster.Kubeconfig)
	assert.Equal(t, "tcg", inv.Accel)
	require.Len(t, inv.Machines, 2)
	assert.Equal(t, "https://"+cfg.Machines[1].Listen, inv.Machines[1].BMC.URL)
}

// A lab file that is not valid is an error of render, and the message names
// the file.
func TestRenderReportsALabFileThatIsNotValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lab.yaml")
	require.NoError(t, os.WriteFile(path, []byte("machines:\n  - { name: a, memoryMiB: 1024, cpus: 1, personality: no-such-bmc }\n"), 0o600))
	code, _, stderr := runCLI(t, "render", "--lab", path, "--dir", t.TempDir())
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "pk-lab: "+path)
	assert.Contains(t, stderr, `personality "no-such-bmc" is not one of`)
	assert.NotContains(t, stderr, "--help")
}

// A running lab is not given other machines: render refuses, and the files
// of the lab that runs stay. The same machines render again.
func TestRenderRefusesOtherMachinesOfARunningLab(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the shell part of the lab tool runs on Linux only")
	}
	two, three, dir := writeLab(t, 2), writeLab(t, 3), t.TempDir()
	code, _, stderr := runCLI(t, "render", "--lab", two, "--dir", dir, "--source", "lab.yaml")
	require.Equal(t, 0, code, stderr)
	fleetFile := filepath.Join(dir, "generated", "fleet.yaml")
	before, err := os.ReadFile(fleetFile)
	require.NoError(t, err)

	// Without a fleet, the lab directory takes other machines.
	code, _, stderr = runCLI(t, "render", "--lab", three, "--dir", dir, "--source", "lab.yaml")
	require.Equal(t, 0, code, stderr)
	code, _, stderr = runCLI(t, "render", "--lab", two, "--dir", dir, "--source", "lab.yaml")
	require.Equal(t, 0, code, stderr)

	// A process with the command line of the fleet of this lab directory, as
	// pk-lab up leaves it: the pid file and the copy of the fleet file.
	stand := exec.Command("bash", "-c", "sleep 60; true", "pk-lab", "sim", "fleet", "--config", fleetFile)
	require.NoError(t, stand.Start())
	t.Cleanup(func() { _ = stand.Process.Kill(); _ = stand.Wait() })
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fleet.pid"), []byte(strconv.Itoa(stand.Process.Pid)+"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fleet.running.yaml"), before, 0o600))

	t.Setenv("PK_LAB_HINT", "mise run lab:")
	code, _, stderr = runCLI(t, "render", "--lab", three, "--dir", dir, "--source", "lab.yaml")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "the lab runs other machines than lab.yaml describes now")
	assert.Contains(t, stderr, "mise run lab:down && mise run lab:reset && mise run lab:up", "the message names the tasks of the scenario")
	assert.NotContains(t, stderr, "pk-lab: ", "the shell part wrote the message")
	after, err := os.ReadFile(fleetFile)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "the files of the lab that runs stay")

	code, _, stderr = runCLI(t, "render", "--lab", two, "--dir", dir, "--source", "lab.yaml")
	assert.Equal(t, 0, code, stderr)

	// Only the machines count: a lab that an earlier version started has a
	// fleet file with a different header, and it is the same lab.
	older := "# The header of an earlier version.\n" + string(before)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fleet.running.yaml"), []byte(older), 0o600))
	code, _, stderr = runCLI(t, "render", "--lab", two, "--dir", dir, "--source", "lab.yaml")
	assert.Equal(t, 0, code, stderr)
	code, _, _ = runCLI(t, "render", "--lab", three, "--dir", dir, "--source", "lab.yaml")
	assert.Equal(t, 1, code)
}

// Without a render, the lab directory has no lab to start or to show.
func TestUpAndStatusNeedARender(t *testing.T) {
	for _, command := range []string{"up", "status"} {
		code, _, stderr := runCLI(t, command, "--dir", t.TempDir())
		assert.Equal(t, 1, code, command)
		assert.Contains(t, stderr, "nothing is rendered in", command)
		assert.Contains(t, stderr, "pk-lab render", command)
	}
}

// pk-lab reach reads the probe file of a scenario. A miss of an endpoint that
// is not optional is the exit status 1; with --count it is a number on
// stdout.
func TestReach(t *testing.T) {
	dir := t.TempDir()
	none := filepath.Join(dir, "none.yaml")
	require.NoError(t, os.WriteFile(none, []byte("probes: []\n"), 0o600))
	code, stdout, stderr := runCLI(t, "reach", "--probes", none)
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stdout, "endpoint")

	// Port 1 of loopback has no listener.
	closed := filepath.Join(dir, "closed.yaml")
	require.NoError(t, os.WriteFile(closed, []byte(`probes:
  - { kind: tls, target: "127.0.0.1:1", who: machines, for: a test, fix: "open the port" }
  - { kind: tls, target: "127.0.0.1:1", who: machines, for: a test, optional: true }
`), 0o600))
	code, stdout, stderr = runCLI(t, "reach", "--probes", closed, "--timeout", "2s")
	assert.Equal(t, 1, code)
	assert.Contains(t, stdout, "MISS")
	assert.Contains(t, stdout, "warn")
	assert.Contains(t, stdout, "fix: open the port")
	assert.Contains(t, stderr, "pk-lab: 1 endpoint(s) that the lab needs do not answer")

	code, stdout, stderr = runCLI(t, "reach", "--probes", closed, "--timeout", "2s", "--count")
	assert.Equal(t, 0, code)
	assert.Equal(t, "1\n", stdout)
	assert.Contains(t, stderr, "MISS")

	code, _, stderr = runCLI(t, "reach", "--probes", filepath.Join(dir, "missing.yaml"))
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "missing.yaml")
}

// pk-lab script shows the shell part that pk-lab has inside, so that a
// person can read what runs as root.
func TestScriptPrintsTheShellPart(t *testing.T) {
	code, stdout, stderr := runCLI(t, "script")
	require.Equal(t, 0, code, stderr)
	assert.Equal(t, "distro.sh\nnet.sh\ntool.sh\n", stdout)

	code, stdout, stderr = runCLI(t, "script", "net.sh")
	require.Equal(t, 0, code, stderr)
	assert.True(t, strings.HasPrefix(stdout, "#!/usr/bin/env bash\n"))
	assert.Contains(t, stdout, "as_root()")

	code, _, stderr = runCLI(t, "script", "lab.sh")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, `"lab.sh" is not one of [distro.sh net.sh tool.sh]`)
}
