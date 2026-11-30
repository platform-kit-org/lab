package spec

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"text/template"

	"go.yaml.in/yaml/v4"
)

// Node is one machine of the lab with everything derived for it.
type Node struct {
	Index       int    // 1-based; every synthetic identity below derives from it
	Name        string // the name in the lab file
	Role        string // the word of the scenario, or empty
	Personality string
	MemoryMiB   int
	CPUs        int

	Serial     string     // PKLAB0001
	UUID       string     // 9b1c0001-0000-4000-8000-000000000001
	BMCMAC     string     // 02:77:00:00:01:01
	NICMAC     string     // 52:54:00:77:00:11 (0x10 + index)
	DiskSerial string     // pklab-disk-1
	Tap        string     // pktap1
	Console    string     // <lab directory>/state/<name>/console.log, set by Render
	Listen     string     // 10.77.0.1:8441, the BMC
	Address    netip.Addr // 10.77.0.11, the machine
}

// Constants every machine shares. The disk is sparse, so its size costs
// nothing until written.
const (
	diskGiB     = 20
	bmcPortBase = 8440
)

// Plan lists the machines in the order of the lab file, each with its
// identities. A machine without a personality gets the generic one.
func (l *Lab) Plan() []Node {
	nodes := make([]Node, 0, len(l.Machines))
	for i, m := range l.Machines {
		n := i + 1
		personality := m.Personality
		if personality == "" {
			personality = "generic"
		}
		nodes = append(nodes, Node{
			Index:       n,
			Name:        m.Name,
			Role:        m.Role,
			Personality: personality,
			MemoryMiB:   m.MemoryMiB,
			CPUs:        m.CPUs,
			Serial:      fmt.Sprintf("PKLAB%04d", n),
			UUID:        fmt.Sprintf("9b1c%04x-0000-4000-8000-%012x", n, n),
			BMCMAC:      fmt.Sprintf("02:77:00:00:01:%02x", n),
			NICMAC:      fmt.Sprintf("52:54:00:77:00:%02x", 0x10+n),
			DiskSerial:  fmt.Sprintf("pklab-disk-%d", n),
			Tap:         fmt.Sprintf("pktap%d", n),
			Listen:      fmt.Sprintf("%s:%d", labGateway, bmcPortBase+n),
			Address:     Address(n),
		})
	}
	return nodes
}

// The files Render produces, relative to the output directory.
const (
	FileFleet     = "fleet.yaml"
	FileTaps      = "taps"
	FileInventory = "inventory.yaml"
)

// Dirs of a lab directory. The lab tool keeps all state of one lab below one
// directory.
const (
	// DirGenerated holds the files of Render.
	DirGenerated = "generated"
	// FileKubeconfig is the kubeconfig of the kind cluster.
	FileKubeconfig = "kubeconfig"
	// DirState holds one folder for each machine: disk, UEFI variables,
	// console log.
	DirState = "state"
	// DirCache holds the installer images that a BMC downloaded.
	DirCache = "cache"
	// FileConsole is the capture of the serial console of a machine, in the
	// folder of the machine below DirState.
	FileConsole = "console.log"
)

// Options say where a lab runs. They go into the headers and the inventory.
type Options struct {
	// Source names the file that a person edits, in the generated headers.
	Source string
	// Dir is the lab directory. The fleet keeps the disks of the machines and
	// the image cache in it, and the inventory names the kubeconfig of the
	// kind cluster in it. A lab that has its own directory shares nothing with
	// a different lab.
	Dir string
	// KindName is the name of the kind cluster (KindName). It is necessary
	// when the lab file has a kind cluster.
	KindName string
}

// Files are rendered file contents by path relative to the output directory.
type Files map[string][]byte

// Render produces the files of the lab from a valid, resolved lab file: the
// fleet file, the tap list and the inventory.
func Render(l *Lab, o Options) (Files, error) {
	if err := l.Validate(); err != nil {
		return nil, err
	}
	if l.Arch == "" || l.Accel == "" {
		return nil, errors.New("the spec's arch and accel are not resolved: call Resolve first")
	}
	if o.Dir == "" {
		return nil, errors.New("the lab directory is not known: set Options.Dir")
	}
	if l.KindCluster != nil && o.KindName == "" {
		return nil, errors.New("the lab file has a kind cluster, and its name is not known: read it with KindName")
	}
	data := struct {
		Source   string
		Machines []Node
		Arch     string
		Accel    string
		Username string
		Password string
		DiskGiB  int
		Bridge   string
		Gateway  string
		Subnet   string
		Kind     *InventoryKind
		StateDir string
		Cache    string
	}{
		Source:   o.Source,
		StateDir: filepath.Join(o.Dir, DirState),
		Cache:    filepath.Join(o.Dir, DirCache),
		Machines: l.Plan(),
		Arch:     l.Arch,
		Accel:    l.Accel,
		Username: BMCUsername,
		Password: BMCPassword,
		DiskGiB:  diskGiB,
		Bridge:   Bridge,
		Gateway:  labGateway.String(),
		Subnet:   labPrefix.String(),
	}
	for i := range data.Machines {
		data.Machines[i].Console = filepath.Join(data.StateDir, data.Machines[i].Name, FileConsole)
	}
	if l.KindCluster != nil {
		data.Kind = &InventoryKind{
			Name:       o.KindName,
			Config:     l.KindCluster.Config,
			Kubeconfig: filepath.Join(o.Dir, FileKubeconfig),
		}
	}
	files := Files{}
	for path, tmpl := range templates {
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		files[path] = buf.Bytes()
	}
	return files, nil
}

// Write puts the files into dir. Each file is written to a temporary name and
// renamed, so that a reader never sees half a file.
func Write(dir string, files Files) error {
	for _, path := range slices.Sorted(maps.Keys(files)) {
		target := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		tmp := target + ".tmp"
		if err := os.WriteFile(tmp, files[path], 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, target); err != nil {
			return err
		}
	}
	return nil
}

var templates = map[string]*template.Template{
	FileFleet:     Template(FileFleet, fleetTemplate),
	FileTaps:      Template(FileTaps, tapsTemplate),
	FileInventory: Template(FileInventory, inventoryTemplate),
}

// Template parses the template of a rendered file. A value that the data
// does not have is an error, not an empty string. The function quote writes
// a string as a YAML string: a path is the text of a person.
func Template(name, text string) *template.Template {
	return template.Must(template.New(name).Option("missingkey=error").
		Funcs(template.FuncMap{"quote": strconv.Quote}).Parse(text))
}

// Inventory is what the lab tool built: the network, the kind cluster and the
// machines with their identities. A scenario reads it to find the BMCs and
// the machines. The lab tool reads it to start and stop the kind cluster.
type Inventory struct {
	Network     InventoryNetwork   `yaml:"network"`
	KindCluster *InventoryKind     `yaml:"kindCluster"`
	Arch        string             `yaml:"arch"`
	Accel       string             `yaml:"accel"`
	Machines    []InventoryMachine `yaml:"machines"`
}

// InventoryNetwork is the lab network on the workstation.
type InventoryNetwork struct {
	Bridge  string `yaml:"bridge"`
	Address string `yaml:"address"`
	Subnet  string `yaml:"subnet"`
}

// InventoryKind is the kind cluster of the lab.
type InventoryKind struct {
	Name       string `yaml:"name"`
	Config     string `yaml:"config"`
	Kubeconfig string `yaml:"kubeconfig"`
}

// InventoryMachine is one machine and its BMC.
type InventoryMachine struct {
	Name       string   `yaml:"name"`
	Role       string   `yaml:"role"`
	Address    string   `yaml:"address"`
	Serial     string   `yaml:"serial"`
	UUID       string   `yaml:"uuid"`
	NICMACs    []string `yaml:"nicMACs"`
	DiskSerial string   `yaml:"diskSerial"`
	MemoryMiB  int      `yaml:"memoryMiB"`
	CPUs       int      `yaml:"cpus"`
	// Console is the file that gets the text of the serial console. It is
	// there after the first power-on of the machine.
	Console string       `yaml:"console"`
	BMC     InventoryBMC `yaml:"bmc"`
}

// InventoryBMC is the simulated BMC of a machine.
type InventoryBMC struct {
	URL         string `yaml:"url"`
	MAC         string `yaml:"mac"`
	Username    string `yaml:"username"`
	Password    string `yaml:"password"`
	Personality string `yaml:"personality"`
}

// LoadInventory reads the inventory of a lab directory.
func LoadInventory(dir string) (*Inventory, error) {
	raw, err := os.ReadFile(filepath.Join(dir, DirGenerated, FileInventory))
	if err != nil {
		return nil, err
	}
	return ParseInventory(raw)
}

// ParseInventory decodes an inventory. An unknown key is an error.
func ParseInventory(raw []byte) (*Inventory, error) {
	var inv Inventory
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&inv); err != nil {
		return nil, fmt.Errorf("%s: %w", FileInventory, err)
	}
	return &inv, nil
}

const fleetTemplate = `# Generated from {{.Source}}. Do not edit: change the lab file and render again.
#
# The machines of the lab, as ` + "`pk-lab sim fleet --config`" + ` serves them:
# one simulated BMC per entry, each driving one QEMU machine. All values are
# synthetic and derived from the machine's index: the MACs are locally
# administered, the addresses are the lab bridge's, and the credentials open
# nothing but a simulator.
stateDir: {{quote .StateDir}} # per machine: disk, UEFI variables, console log
mediaCache: {{quote .Cache}} # downloaded installer images, kept when the lab stops
machines:
{{- range .Machines}}
  - name: {{.Name}}{{with .Role}} # {{.}}{{end}}
    listen: {{.Listen}}
    personality: {{.Personality}}
    credentials: { username: {{$.Username}}, password: {{$.Password}} }
    identity:
      serial: {{.Serial}}
      uuid: {{.UUID}}
      bmcMAC: "{{.BMCMAC}}"
      nicMACs: ["{{.NICMAC}}"]
    backend: qemu
    qemu: { tap: {{.Tap}}, memoryMiB: {{.MemoryMiB}}, cpus: {{.CPUs}}, diskGiB: {{$.DiskGiB}}, diskSerial: {{.DiskSerial}}, arch: {{$.Arch}}, accel: {{$.Accel}} }
{{- end}}
`

// The inventory: what a scenario needs to know about the lab.
const inventoryTemplate = `# Generated from {{.Source}}. Do not edit: change the lab file and render again.
#
# What the lab tool builds from the lab file: the lab network, the kind
# cluster and the machines with their simulated BMCs. All identities are
# synthetic and come from the position of the machine in the lab file.
network: { bridge: {{.Bridge}}, address: {{.Gateway}}, subnet: {{.Subnet}} }
{{- with .Kind}}
kindCluster:
  name: {{.Name}}
  config: {{quote .Config}}
  kubeconfig: {{quote .Kubeconfig}}
{{- end}}
arch: {{.Arch}}
accel: {{.Accel}}
machines:
{{- range .Machines}}
  - name: {{.Name}}
{{- with .Role}}
    role: {{.}}
{{- end}}
    address: {{.Address}}
    serial: {{.Serial}}
    uuid: {{.UUID}}
    nicMACs: ["{{.NICMAC}}"]
    diskSerial: {{.DiskSerial}}
    memoryMiB: {{.MemoryMiB}}
    cpus: {{.CPUs}}
    console: {{quote .Console}}
    bmc: { url: "https://{{.Listen}}", mac: "{{.BMCMAC}}", username: {{$.Username}}, password: {{$.Password}}, personality: {{.Personality}} }
{{- end}}
`

// One tap per line, for scripts/net.sh up.
const tapsTemplate = `{{range .Machines}}{{.Tap}}
{{end}}`
