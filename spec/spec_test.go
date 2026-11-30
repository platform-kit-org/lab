package spec_test

import (
	"flag"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/platform-kit-org/lab/machine/qemu"
	"github.com/platform-kit-org/lab/sim"
	"github.com/platform-kit-org/lab/sim/fleet"
	"github.com/platform-kit-org/lab/spec"
)

var update = flag.Bool("update", false, "rewrite the golden files under testdata/golden")

const minimal = `
machines:
  - { name: node-1, role: controlplane, memoryMiB: 4096, cpus: 2 }
  - { name: node-2, memoryMiB: 2048, cpus: 2 }
`

var x86Host = spec.Host{Arch: "amd64", KVM: true}

func TestLabRejects(t *testing.T) {
	for name, tc := range map[string]struct{ lab, want string }{
		"unknown key":   {minimal + "cluster: { name: lab }\n", "cluster"},
		"no machines":   {"machines: []\n", "at least one machine"},
		"bad name":      {strings.Replace(minimal, "name: node-2", "name: Node_2", 1), "machines[1].name"},
		"name twice":    {strings.Replace(minimal, "name: node-2", "name: node-1", 1), `machines[1].name "node-1" is also the name of machines[0]`},
		"bad role":      {strings.Replace(minimal, "role: controlplane", "role: 'control plane'", 1), "machines[0].role"},
		"no memory":     {strings.Replace(minimal, "memoryMiB: 2048", "memoryMiB: 0", 1), "machines[1].memoryMiB"},
		"no cpus":       {strings.Replace(minimal, "cpus: 2 }\n  - { name: node-2", "cpus: 0 }\n  - { name: node-2", 1), "machines[0].cpus"},
		"bad fixture":   {strings.Replace(minimal, "name: node-2,", "name: node-2, personality: Super Micro,", 1), "machines[1].personality"},
		"arch":          {minimal + "arch: x86_64\n", `arch "x86_64" is not one of [amd64 arm64]`},
		"accel":         {minimal + "accel: hvf\n", `accel "hvf" is not one of kvm, tcg`},
		"all at a time": {"machines:\n  - { name: a, memoryMiB: 0, cpus: 0 }\n", "memoryMiB is 0: at least 1\nmachines[0].cpus is 0"},
		"kind, no file": {minimal + "kindCluster: {}\n", "kindCluster.config is empty"},
		"kind, a name":  {minimal + "kindCluster: { config: kind.yaml, name: lab }\n", "name"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := spec.Parse([]byte(tc.lab))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	var many strings.Builder
	many.WriteString("machines:\n")
	for i := range spec.MaxNodes + 1 {
		many.WriteString("  - { name: m" + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ", memoryMiB: 1024, cpus: 1 }\n")
	}
	_, err := spec.Parse([]byte(many.String()))
	assert.ErrorContains(t, err, "100 machines is more than the lab supports (99)")
}

// Identities are a function of the position alone, so that the fleet file
// and the files of a scenario agree on them by construction.
func TestPlanDerivesIdentities(t *testing.T) {
	l, err := spec.Parse([]byte(minimal))
	require.NoError(t, err)
	for range 10 {
		l.Machines = append(l.Machines, spec.Machine{Name: "m" + string(rune('a'+len(l.Machines))), MemoryMiB: 8192, CPUs: 2})
	}
	require.NoError(t, l.Validate())
	nodes := l.Plan()
	require.Len(t, nodes, 12)

	assert.Equal(t, "controlplane", nodes[0].Role)
	assert.Empty(t, nodes[1].Role)
	n12 := nodes[11]
	assert.Equal(t, spec.Node{
		Index: 12, Name: "ml", Personality: "generic",
		MemoryMiB: 8192, CPUs: 2,
		Serial:     "PKLAB0012",
		UUID:       "9b1c000c-0000-4000-8000-00000000000c",
		BMCMAC:     "02:77:00:00:01:0c",
		NICMAC:     "52:54:00:77:00:1c",
		DiskSerial: "pklab-disk-12", Tap: "pktap12",
		Listen: "10.77.0.1:8452", Address: spec.Address(12),
	}, n12)
	assert.Equal(t, "10.77.0.22", n12.Address.String())
	assert.True(t, spec.Prefix().Contains(n12.Address))
	assert.Equal(t, "10.77.0.1", spec.Gateway().String())
}

// Resolve picks the best the workstation offers: its own architecture, and
// kvm where /dev/kvm is usable. What the lab file names wins, and kvm that
// the workstation cannot give is refused before anything starts.
func TestResolve(t *testing.T) {
	resolve := func(extra string, host spec.Host) (*spec.Lab, error) {
		t.Helper()
		l, err := spec.Parse([]byte(minimal + extra))
		require.NoError(t, err)
		return l, l.Resolve(host)
	}
	for name, tc := range map[string]struct {
		lab               string
		host              spec.Host
		wantArch, wantAcc string
	}{
		"x86 with kvm":           {"", x86Host, "amd64", "kvm"},
		"x86 without kvm":        {"", spec.Host{Arch: "amd64"}, "amd64", "tcg"},
		"another arch, emulated": {"arch: amd64\n", spec.Host{Arch: "arm64", KVM: true}, "amd64", "tcg"},
		"the file names it all":  {"arch: arm64\naccel: kvm\n", spec.Host{Arch: "arm64", KVM: true}, "arm64", "kvm"},
	} {
		t.Run(name, func(t *testing.T) {
			l, err := resolve(tc.lab, tc.host)
			require.NoError(t, err)
			assert.Equal(t, tc.wantArch, l.Arch)
			assert.Equal(t, tc.wantAcc, l.Accel)
		})
	}

	_, err := resolve("accel: kvm\n", spec.Host{Arch: "arm64"})
	assert.ErrorContains(t, err, "needs a usable /dev/kvm")
}

// The lab file of the tests renders a fleet file that the simulator loads,
// with one machine and one tap for each entry, and the files are the
// committed ones.
func TestRender(t *testing.T) {
	l, err := spec.Load(filepath.Join("testdata", "lab.yaml"))
	require.NoError(t, err)
	// Load makes the path of the kind cluster definition absolute. The golden
	// files must not name the folder of one workstation.
	abs, err := filepath.Abs(filepath.Join("testdata", "kind.yaml"))
	require.NoError(t, err)
	require.Equal(t, abs, l.KindCluster.Config)
	name, err := spec.KindName(l.KindCluster.Config)
	require.NoError(t, err)
	require.Equal(t, "lab-test", name)
	l.KindCluster.Config = "testdata/kind.yaml"
	o := spec.Options{Source: "lab.yaml", Dir: ".lab", KindName: name}

	_, err = spec.Render(l, o)
	require.ErrorContains(t, err, "call Resolve first")
	require.NoError(t, l.Resolve(x86Host))
	_, err = spec.Render(l, spec.Options{Source: "lab.yaml", Dir: ".lab"})
	require.ErrorContains(t, err, "its name is not known")
	_, err = spec.Render(l, spec.Options{Source: "lab.yaml", KindName: name})
	require.ErrorContains(t, err, "the lab directory is not known")
	files, err := spec.Render(l, o)
	require.NoError(t, err)

	// The inventory has the same identities as the fleet file.
	inv, err := spec.ParseInventory(files[spec.FileInventory])
	require.NoError(t, err)
	assert.Equal(t, spec.InventoryNetwork{Bridge: "pkbr0", Address: "10.77.0.1", Subnet: "10.77.0.0/24"}, inv.Network)
	assert.Equal(t, &spec.InventoryKind{Name: "lab-test", Config: "testdata/kind.yaml", Kubeconfig: ".lab/kubeconfig"}, inv.KindCluster)
	assert.Equal(t, "amd64", inv.Arch)
	assert.Equal(t, "kvm", inv.Accel)
	require.Len(t, inv.Machines, 3)
	assert.Equal(t, spec.InventoryMachine{
		Name: "right", Role: "compute", Address: "10.77.0.13",
		Serial: "PKLAB0003", UUID: "9b1c0003-0000-4000-8000-000000000003",
		NICMACs: []string{"52:54:00:77:00:13"}, DiskSerial: "pklab-disk-3",
		MemoryMiB: 4096, CPUs: 4, Console: ".lab/state/right/console.log",
		BMC: spec.InventoryBMC{
			URL: "https://10.77.0.1:8443", MAC: "02:77:00:00:01:03",
			Username: spec.BMCUsername, Password: spec.BMCPassword, Personality: "supermicro-x12",
		},
	}, inv.Machines[2])
	assert.Empty(t, inv.Machines[1].Role)

	cfg, err := fleet.Parse(files[spec.FileFleet])
	require.NoError(t, err)
	require.Len(t, cfg.Machines, 3)
	for i, m := range cfg.Machines {
		_, err := sim.LoadFixture(m.Personality)
		require.NoError(t, err, "machine %s", m.Name)
		assert.Equal(t, fleet.BackendQemu, m.Backend, "machine %s", m.Name)
		assert.Equal(t, l.Machines[i].Name, m.Name)
		assert.Equal(t, "https://"+m.Listen, inv.Machines[i].BMC.URL, "machine %s", m.Name)
		assert.Equal(t, m.Identity.Serial, inv.Machines[i].Serial, "machine %s", m.Name)
		// The fleet gives each machine a folder with its name in the state
		// directory, and the machine writes its console there.
		// The machine makes the path absolute.
		console := qemu.New(qemu.Options{Dir: filepath.Join(cfg.StateDir, m.Name)}).ConsoleLog()
		want, err := filepath.Abs(inv.Machines[i].Console)
		require.NoError(t, err)
		assert.Equal(t, console, want, "machine %s", m.Name)
	}
	fleetFile := string(files[spec.FileFleet])
	assert.Contains(t, fleetFile, "  - name: left # storage\n", "the role is a comment")
	assert.Contains(t, fleetFile, "  - name: middle\n", "a machine without a role has no comment")
	assert.Equal(t, "pktap1\npktap2\npktap3\n", string(files[spec.FileTaps]))

	dir := filepath.Join("testdata", "golden")
	if *update {
		require.NoError(t, os.RemoveAll(dir))
		require.NoError(t, spec.Write(dir, files))
	}
	for path, got := range files {
		want, err := os.ReadFile(filepath.Join(dir, path))
		require.NoError(t, err, "run go test ./spec -update to write the golden files")
		assert.Equal(t, string(want), string(got), path)
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var stored []string
	for _, e := range entries {
		stored = append(stored, e.Name())
	}
	assert.ElementsMatch(t, slices.Collect(maps.Keys(files)), stored,
		"a golden file that Render no longer writes; run go test ./spec -update")
}
