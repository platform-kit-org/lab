package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GSI-HPC/go-clikit/cobratree"
	"github.com/spf13/cobra"

	"github.com/platform-kit-org/lab/machine/qemu"
	"github.com/platform-kit-org/lab/reach"
	"github.com/platform-kit-org/lab/scripts"
	"github.com/platform-kit-org/lab/sim"
	"github.com/platform-kit-org/lab/sim/fleet"
	"github.com/platform-kit-org/lab/spec"
)

// The commands of a lab: a scenario gives a lab file, and gets machines with
// BMCs, a network, a kind cluster and an inventory file. The commands that
// change the workstation run the shell part that pk-lab has inside (package
// scripts).

// The names of the variables that set a default of a flag, and of the
// variable that says how a message names a command to run next.
const (
	envDir        = "PK_LAB_DIR"
	envMinFreeGiB = "PK_LAB_MIN_FREE_GIB"
	envHint       = "PK_LAB_HINT"
)

// hint names a command of the lab for a message: "pk-lab render", or the
// task of a scenario that has tasks of the same names around pk-lab
// (PK_LAB_HINT, for example "mise run lab:").
func hint(command string) string {
	prefix := os.Getenv(envHint)
	if prefix == "" {
		prefix = "pk-lab "
	}
	return prefix + command
}

// exitError is the exit status of the shell part. The shell part wrote its
// own message, so run prints nothing for it.
type exitError struct{ code int }

func (e exitError) Error() string { return "exit status " + strconv.Itoa(e.code) }

// labCmds are the commands of a lab, in the order of their use.
func labCmds() []*cobra.Command {
	return []*cobra.Command{
		doctorCmd(), renderCmd(), upCmd(), statusCmd(), collectCmd(), downCmd(), resetCmd(), reachCmd(), scriptCmd(),
	}
}

// dirFlag adds --dir, the lab directory.
func dirFlag(cmd *cobra.Command) *string {
	def := os.Getenv(envDir)
	if def == "" {
		def = ".lab"
	}
	dir := cmd.Flags().String("dir", def, "the lab directory, which holds all state of one lab; $"+envDir+" sets the default")
	_ = cmd.MarkFlagDirname("dir")
	return dir
}

// labFlags adds --lab and --source.
func labFlags(cmd *cobra.Command) (lab, source *string) {
	lab = cmd.Flags().String("lab", "", "the lab file: the machines, and the kind cluster if the lab has one")
	source = cmd.Flags().String("source", "", "how the messages and the generated headers name the file that a person edits (default: the value of --lab)")
	_ = cmd.MarkFlagFilename("lab", "yaml", "yml")
	return lab, source
}

// loadLab reads a lab file and fills what the workstation decides: the
// architecture and the accelerator of the machines.
func loadLab(path string) (*spec.Lab, error) {
	l, err := spec.Load(path)
	if err != nil {
		return nil, err
	}
	if err := l.Resolve(spec.Host{Arch: qemu.HostArch(), KVM: kvmUsable()}); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// A personality that names no fixture would only fail when the fleet
	// starts, after the network and the kind cluster are up.
	known := sim.Fixtures()
	for _, n := range l.Plan() {
		if !slices.Contains(known, n.Personality) {
			return nil, fmt.Errorf("%s: %s: personality %q is not one of %v", path, n.Name, n.Personality, known)
		}
	}
	return l, nil
}

// kvmUsable tells that this user can open /dev/kvm for reading and writing,
// which is what QEMU needs for -accel kvm.
func kvmUsable() bool {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// runTool runs one verb of the shell part for the lab directory dir. The
// shell part is written to a temporary folder for the run. Its output goes to
// the terminal of pk-lab.
func runTool(ctx context.Context, dir string, args ...string) error {
	bash, err := exec.LookPath("bash")
	if err != nil {
		return errors.New("bash is not on the PATH, and the lab tool needs it")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "pk-lab-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	entries, err := fs.ReadDir(scripts.FS, ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		raw, err := fs.ReadFile(scripts.FS, e.Name())
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, e.Name()), raw, 0o600); err != nil {
			return err
		}
	}
	cmd := exec.CommandContext(ctx, bash, append([]string{filepath.Join(tmp, scripts.Tool)}, args...)...) //nolint:gosec // the script is a part of this program
	cmd.Env = append(os.Environ(), "PK_LAB="+exe, envDir+"="+abs)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exitError{code: exit.ExitCode()}
	}
	return err
}

// renderLab writes the files of the lab into the lab directory: the fleet
// file, the tap list and the inventory. It refuses when the lab runs other
// machines than the lab file describes.
func renderLab(ctx context.Context, labPath, dir, source string) error {
	if source == "" {
		source = labPath
	}
	l, err := loadLab(labPath)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	o := spec.Options{Source: source, Dir: abs}
	if l.KindCluster != nil {
		if o.KindName, err = spec.KindName(l.KindCluster.Config); err != nil {
			return fmt.Errorf("%s: %w", labPath, err)
		}
	}
	files, err := spec.Render(l, o)
	if err != nil {
		return err
	}
	// Only a lab that has a fleet can run other machines. The shell part
	// knows if the fleet is alive.
	if _, err := os.Stat(filepath.Join(abs, "fleet.pid")); err == nil {
		next, err := os.CreateTemp("", "pk-lab-fleet-*.yaml")
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(next.Name()) }()
		if _, err := next.Write(files[spec.FileFleet]); err != nil {
			return err
		}
		if err := next.Close(); err != nil {
			return err
		}
		if err := runTool(ctx, abs, "guard", next.Name(), source); err != nil {
			return err
		}
	}
	return spec.Write(filepath.Join(abs, spec.DirGenerated), files)
}

// inventory reads the inventory of a lab directory. Without one, nothing is
// rendered there.
func inventory(dir string) (*spec.Inventory, error) {
	inv, err := spec.LoadInventory(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("nothing is rendered in %s. Render the lab: %s", dir, hint("render"))
	}
	return inv, err
}

func doctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor [--lab <file>]",
		Short: "check the workstation for what the lab needs; each miss names its fix",
		Long: "The checks are for the machines of the lab file: KVM, QEMU, the UEFI firmware, the network\n" +
			"tools, memory and disk, and Docker and kind if the lab has a kind cluster. Without --lab,\n" +
			"the checks are for machines of the architecture of the workstation under KVM, and memory\n" +
			"is not checked. The command changes nothing.",
		Args: cobra.NoArgs,
	}
	dir := dirFlag(cmd)
	lab, source := labFlags(cmd)
	minFree := 15
	if v, err := strconv.Atoi(os.Getenv(envMinFreeGiB)); err == nil && v > 0 {
		minFree = v
	}
	free := cmd.Flags().Int("min-free-gib", minFree, "the free disk space that the lab directory must have, in GiB (default: $"+envMinFreeGiB+", else 15)")
	count := cmd.Flags().Bool("count", false, "write the number of failed checks to stdout and exit with 0, for a scenario that adds checks of its own")
	kindConfig := cmd.Flags().String("kind-config", "", "without a valid lab file: also check for a kind cluster with this definition")
	_ = cmd.MarkFlagFilename("kind-config", "yaml", "yml")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if *source == "" {
			*source = *lab
		}
		if *source == "" {
			*source = "the lab file"
		}
		arch, accel, kind := qemu.HostArch(), qemu.AccelKVM, *kindConfig
		memory, machines, misses := 0, 0, 0
		if *lab != "" {
			l, err := loadLab(*lab)
			if err != nil {
				// The other checks are still of use: they are for a machine
				// of the workstation's own architecture.
				misses++
				fmt.Fprintf(cmd.ErrOrStderr(), "MISS  the lab file %s is valid\n", *source)
				for line := range strings.SplitSeq(err.Error(), "\n") {
					fmt.Fprintf(cmd.ErrOrStderr(), "      %s\n", line)
				}
			} else {
				arch, accel, memory, machines, kind = l.Arch, l.Accel, l.MemoryMiB(), len(l.Machines), ""
				if l.KindCluster != nil {
					kind = l.KindCluster.Config
				}
			}
		}
		countArg := "0"
		if *count {
			countArg = "1"
		}
		return runTool(cmd.Context(), *dir, "doctor", arch, accel, *source,
			strconv.Itoa(memory), strconv.Itoa(machines), strconv.Itoa(*free), kind, countArg, strconv.Itoa(misses))
	}
	return cmd
}

func renderCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "render --lab <file>",
		Short: "write the files of the lab from the lab file; start nothing",
		Long: "The files go into <lab directory>/generated: the fleet file for the simulated BMCs, the tap\n" +
			"list for the lab network and the inventory for the scenario. The command refuses when the\n" +
			"lab runs other machines than the lab file describes.",
		Args: cobra.NoArgs,
	}
	dir := dirFlag(cmd)
	lab, source := labFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if *lab == "" {
			return cobratree.Usagef("--lab is required")
		}
		return renderLab(cmd.Context(), *lab, *dir, *source)
	}
	return cmd
}

// The parts of up, in the order that up starts them.
var upParts = []string{"network", "cluster", "fleet"}

func upCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "up [--lab <file>] [network] [cluster] [fleet]",
		Short: "start the lab network, the kind cluster and the simulated BMCs with their machines",
		Long: "With --lab, the command renders the lab file first. Without it, the command uses the files\n" +
			"that the last render wrote. With one or more parts, the command starts only these parts, in\n" +
			"the order network, cluster, fleet. A part that runs is not started again. The machines stay\n" +
			"off: a BMC powers a machine on when a client tells it to.",
		Args:      cobra.OnlyValidArgs,
		ValidArgs: upParts,
	}
	dir := dirFlag(cmd)
	lab, source := labFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if *lab != "" {
			if err := renderLab(ctx, *lab, *dir, *source); err != nil {
				return err
			}
		}
		inv, err := inventory(*dir)
		if err != nil {
			return err
		}
		for _, part := range upParts {
			if len(args) > 0 && !slices.Contains(args, part) {
				continue
			}
			switch {
			case part != "cluster":
				err = runTool(ctx, *dir, part)
			case inv.KindCluster != nil:
				err = runTool(ctx, *dir, part, inv.KindCluster.Name, inv.KindCluster.Config)
			case len(args) > 0:
				err = errors.New("the lab has no kind cluster: the lab file has no kindCluster")
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	return cmd
}

func statusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "show the lab network, the kind cluster, the BMCs and the machines",
		Long:  "The exit status is 1 when a part of the lab is missing.",
		Args:  cobra.NoArgs,
	}
	dir := dirFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		inv, err := inventory(*dir)
		if err != nil {
			return err
		}
		kind := ""
		if inv.KindCluster != nil {
			kind = inv.KindCluster.Name
		}
		toolErr := runTool(cmd.Context(), *dir, "status", kind)
		machines(cmd.Context(), cmd.OutOrStdout(), inv)
		return toolErr
	}
	return cmd
}

// machines writes one line for each machine: its name, its address and what
// the fleet says about it. The fleet serves the state of its machines on
// loopback (sim fleet --state-listen).
func machines(ctx context.Context, w io.Writer, inv *spec.Inventory) {
	states := map[string]fleet.MachineState{}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+defaultStateListen+fleet.StatePath, http.NoBody); err == nil {
		if resp, err := http.DefaultClient.Do(req); err == nil {
			var st fleet.State
			if json.NewDecoder(resp.Body).Decode(&st) == nil {
				for _, m := range st.Machines {
					states[m.Name] = m
				}
			}
			_ = resp.Body.Close()
		}
	}
	for _, m := range inv.Machines {
		state := "no state: the fleet does not answer"
		if s, ok := states[m.Name]; ok {
			state = "power " + s.Power
			if s.BootProgress != "" {
				state += ", " + s.BootProgress
			}
		}
		fmt.Fprintf(w, "machine  %s %s %s\n", m.Name, m.Address, state)
	}
}

func collectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "collect",
		Short: "write the network state, the fleet log and the machine logs to <lab directory>/diagnostics",
		Long: "The command removes the diagnostics of an earlier run first. The directory is safe to\n" +
			"publish: it has no disk, no kubeconfig and no secret. A scenario adds its own files.",
		Args: cobra.NoArgs,
	}
	dir := dirFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return runTool(cmd.Context(), *dir, "collect")
	}
	return cmd
}

func downCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "down",
		Short: "stop the machines and the BMCs, delete the kind cluster, remove the lab network",
		Long:  "The disks of the machines and the image cache stay. The command reset removes the disks.",
		Args:  cobra.NoArgs,
	}
	dir := dirFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		// A lab directory without an inventory has no kind cluster that this
		// command knows. The fleet and the network do not need the inventory.
		kind := ""
		if inv, err := spec.LoadInventory(*dir); err == nil && inv.KindCluster != nil {
			kind = inv.KindCluster.Name
		}
		return runTool(cmd.Context(), *dir, "down", kind)
	}
	return cmd
}

func resetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "remove the disks and the firmware state of the machines; the lab must be down",
		Args:  cobra.NoArgs,
	}
	dir := dirFlag(cmd)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return runTool(cmd.Context(), *dir, "reset")
	}
	return cmd
}

func reachCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reach --probes <file>",
		Short: "check that the workstation and the machines reach a list of endpoints",
		Long: "The probe file is the list of a scenario: each endpoint, who needs it (the workstation, or\n" +
			"the machines through the NAT of the workstation), and the fix. The table goes to stdout.\n" +
			"The exit status is 1 when an endpoint that is not optional does not answer.",
		Args: cobra.NoArgs,
	}
	probesPath := cmd.Flags().String("probes", "", "the probe file (YAML)")
	timeout := cmd.Flags().Duration("timeout", reach.ProbeTimeout, "how long each check waits for an answer")
	count := cmd.Flags().Bool("count", false, "write the table to stderr and the number of misses to stdout, and exit with 0")
	_ = cmd.MarkFlagFilename("probes", "yaml", "yml")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if *probesPath == "" {
			return cobratree.Usagef("--probes is required")
		}
		probes, err := reach.Load(*probesPath)
		if err != nil {
			return err
		}
		table := cmd.OutOrStdout()
		if *count {
			table = cmd.ErrOrStderr()
		}
		misses := reach.FormatReach(table, reach.Check(cmd.Context(), probes, *timeout))
		if *count {
			fmt.Fprintln(cmd.OutOrStdout(), misses)
			return nil
		}
		if misses > 0 {
			return fmt.Errorf("%d endpoint(s) that the lab needs do not answer", misses)
		}
		return nil
	}
	return cmd
}

func scriptCmd() *cobra.Command {
	names := func() []string {
		entries, _ := fs.ReadDir(scripts.FS, ".")
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return out
	}
	cmd := &cobra.Command{
		Use:   "script [name]",
		Short: "print a file of the shell part that pk-lab has inside, to read what runs as root",
		Long: "Without a name, the command lists the files. Only net.sh uses sudo. pk-lab writes the files\n" +
			"to a temporary folder for each run.",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: names(),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			for _, n := range names() {
				fmt.Fprintln(cmd.OutOrStdout(), n)
			}
			return nil
		}
		raw, err := fs.ReadFile(scripts.FS, args[0])
		if err != nil {
			return fmt.Errorf("%q is not one of %v", args[0], names())
		}
		_, err = cmd.OutOrStdout().Write(raw)
		return err
	}
	return cmd
}
