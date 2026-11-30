// Package spec turns a lab file into the files that the lab runs from: the
// fleet file that the simulated BMCs serve, and the tap list for the lab
// network.
//
// These files, and the files of a scenario, must agree on serials, MACs,
// addresses and ports. Each identity of a machine comes from the position of
// the machine in the lab file, so the files agree by construction. A
// scenario that needs the same values, for example for the manifests of an
// operator, gets them from Plan.
package spec

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v4"

	"github.com/platform-kit-org/lab/machine/qemu"
)

// Lab is the lab file: the machines that the lab builds. It has no word
// about what runs on them.
//
//	machines:
//	  - { name: node-1, role: controlplane, memoryMiB: 4096, cpus: 2 }
//	  - { name: node-2, role: worker, memoryMiB: 2048, cpus: 2, personality: supermicro-x12 }
//	arch: arm64
//	accel: tcg
//	kindCluster:
//	  config: kind.yaml
type Lab struct {
	// Machines are the machines, in order. The machine at position n (from
	// 1) gets each identity from n.
	Machines []Machine `yaml:"machines"`
	// Arch is the machines' CPU architecture, amd64 or arm64. Empty is the
	// workstation's own (Resolve).
	Arch string `yaml:"arch"`
	// Accel is how QEMU runs the machines: kvm (the workstation's CPU) or
	// tcg (an emulated CPU, several times slower). Empty is kvm where the
	// workstation can run the machines with it, else tcg (Resolve).
	Accel string `yaml:"accel"`
	// KindCluster asks for a kind cluster on the lab network. Without it, the
	// lab has machines only.
	KindCluster *KindCluster `yaml:"kindCluster"`
}

// KindCluster is the kind cluster of a lab. The lab tool starts it after the
// network, because its definition can publish a port on the address of the
// lab bridge.
type KindCluster struct {
	// Config is the kind cluster definition, a file of the scenario. Load
	// makes a relative path absolute: it is relative to the lab file.
	Config string `yaml:"config"`
}

// Machine is one machine of the lab file.
type Machine struct {
	Name string `yaml:"name"`
	// Role is a word of the scenario for this machine, for example
	// controlplane. The lab shows it and gives it no meaning. It can be
	// empty.
	Role string `yaml:"role"`
	// Personality is the BMC dialect the simulator speaks (an embedded
	// fixture name). Empty is generic.
	Personality string `yaml:"personality"`
	MemoryMiB   int    `yaml:"memoryMiB"`
	CPUs        int    `yaml:"cpus"`
}

// Host is what the workstation offers the lab's machines.
type Host struct {
	// Arch is the workstation's CPU architecture, as Go names it.
	Arch string
	// KVM tells that /dev/kvm is there and usable.
	KVM bool
}

// ResolveArch fills an empty architecture and an empty accelerator from what
// the host offers: the host's architecture, and kvm when the host can run
// it, else tcg. It refuses kvm that the host cannot give.
func ResolveArch(arch, accel string, h Host) (resolvedArch, resolvedAccel string, err error) {
	if arch == "" {
		arch = h.Arch
	}
	native := arch == h.Arch && h.KVM
	switch {
	case accel == "" && native:
		accel = qemu.AccelKVM
	case accel == "":
		accel = qemu.AccelTCG
	case accel == qemu.AccelKVM && arch != h.Arch:
		return "", "", fmt.Errorf("accel kvm runs only machines of the workstation's architecture (%s), not %s: use accel tcg, or remove accel", h.Arch, arch)
	case accel == qemu.AccelKVM && !h.KVM:
		return "", "", errors.New("accel kvm needs a usable /dev/kvm, and this workstation has none: use accel tcg, or remove accel (lab:doctor says how to get KVM)")
	}
	return arch, accel, nil
}

// Resolve fills an empty Arch and Accel from what the host offers
// (ResolveArch), and validates the result.
func (l *Lab) Resolve(h Host) error {
	arch, accel, err := ResolveArch(l.Arch, l.Accel, h)
	if err != nil {
		return err
	}
	l.Arch, l.Accel = arch, accel
	return l.Validate()
}

// The lab network. scripts/net.sh and the kind file of a scenario use the
// same gateway address; it is fixed here rather than in the lab file so that
// the three cannot drift apart.
var (
	labGateway = netip.MustParseAddr("10.77.0.1")
	labPrefix  = netip.MustParsePrefix("10.77.0.0/24")
)

// Bridge is the name of the lab bridge on the workstation (scripts/net.sh).
const Bridge = "pkbr0"

// Gateway is the workstation's address on the lab bridge. The machines route
// through it, and the simulated BMCs listen on it.
func Gateway() netip.Addr { return labGateway }

// Prefix is the lab network.
func Prefix() netip.Prefix { return labPrefix }

// Address is the address of the machine at position index (from 1).
func Address(index int) netip.Addr {
	a := labGateway.As4()
	a[3] = byte(10 + index)
	return netip.AddrFrom4(a)
}

// MaxNodes bounds the lab. Machine n gets the address .(10+n), and its NIC
// MAC and BMC MAC end in one octet each; 99 machines stay well inside all of
// that, and far above what a workstation runs.
const MaxNodes = 99

// The credentials of each simulated BMC. They open nothing but a simulator.
const (
	BMCUsername = "admin"
	BMCPassword = "admin-pass"
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ValidArch reports an architecture or an accelerator that the lab does not
// have. An empty value is valid: Resolve fills it.
func ValidArch(arch, accel string) error {
	var errs []error
	if arch != "" && !slices.Contains(qemu.Arches(), arch) {
		errs = append(errs, fmt.Errorf("arch %q is not one of %v", arch, qemu.Arches()))
	}
	if accel != "" && accel != qemu.AccelKVM && accel != qemu.AccelTCG {
		errs = append(errs, fmt.Errorf("accel %q is not one of %s, %s", accel, qemu.AccelKVM, qemu.AccelTCG))
	}
	return errors.Join(errs...)
}

// Load reads and validates a lab file. A relative path of the kind cluster
// definition becomes absolute: it is relative to the lab file.
func Load(path string) (*Lab, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	l, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if k := l.KindCluster; k != nil && !filepath.IsAbs(k.Config) {
		abs, err := filepath.Abs(filepath.Join(filepath.Dir(path), k.Config))
		if err != nil {
			return nil, fmt.Errorf("%s: kindCluster.config: %w", path, err)
		}
		k.Config = abs
	}
	return l, nil
}

// KindName reads the name of the kind cluster from its definition. kind
// names a cluster "kind" when the definition has no name.
func KindName(config string) (string, error) {
	raw, err := os.ReadFile(config)
	if err != nil {
		return "", fmt.Errorf("the kind cluster definition: %w", err)
	}
	var def struct {
		Name string `yaml:"name"`
	}
	if err := yaml.Unmarshal(raw, &def); err != nil {
		return "", fmt.Errorf("the kind cluster definition %s: %w", config, err)
	}
	if def.Name == "" {
		return "kind", nil
	}
	if !dnsLabel.MatchString(def.Name) {
		return "", fmt.Errorf("the kind cluster definition %s: name %q must be lower-case letters, digits and dashes", config, def.Name)
	}
	return def.Name, nil
}

// MemoryMiB is the memory of all machines together.
func (l *Lab) MemoryMiB() int {
	sum := 0
	for _, m := range l.Machines {
		sum += m.MemoryMiB
	}
	return sum
}

// Parse decodes and validates a lab file. Unknown keys are errors: a misspelt
// option must not silently become a default.
func Parse(raw []byte) (*Lab, error) {
	var l Lab
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&l); err != nil {
		return nil, err
	}
	if err := l.Validate(); err != nil {
		return nil, err
	}
	return &l, nil
}

// Validate reports everything that is wrong at once, so that a lab file is
// fixed in one pass.
func (l *Lab) Validate() error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	switch n := len(l.Machines); {
	case n == 0:
		bad("machines is empty: a lab has at least one machine")
	case n > MaxNodes:
		bad("%d machines is more than the lab supports (%d)", n, MaxNodes)
	}
	seen := map[string]int{}
	for i, m := range l.Machines {
		where := fmt.Sprintf("machines[%d]", i)
		switch first, twice := seen[m.Name]; {
		case !dnsLabel.MatchString(m.Name):
			bad("%s.name %q must be lower-case letters, digits and dashes", where, m.Name)
		case twice:
			bad("%s.name %q is also the name of machines[%d]", where, m.Name, first)
		default:
			seen[m.Name] = i
		}
		if m.Role != "" && !dnsLabel.MatchString(m.Role) {
			bad("%s.role %q must be lower-case letters, digits and dashes", where, m.Role)
		}
		if m.MemoryMiB < 1 {
			bad("%s.memoryMiB is %d: at least 1", where, m.MemoryMiB)
		}
		if m.CPUs < 1 {
			bad("%s.cpus is %d: at least 1", where, m.CPUs)
		}
		if m.Personality != "" && !dnsLabel.MatchString(m.Personality) {
			bad("%s.personality %q is not a fixture name like generic or supermicro-x12", where, m.Personality)
		}
	}
	if err := ValidArch(l.Arch, l.Accel); err != nil {
		errs = append(errs, err)
	}
	if l.KindCluster != nil && l.KindCluster.Config == "" {
		bad("kindCluster.config is empty: name the kind cluster definition, or remove kindCluster")
	}
	return errors.Join(errs...)
}
