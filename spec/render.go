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
	"text/template"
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
	FileFleet = "fleet.yaml"
	FileTaps  = "taps"
)

// Files are rendered file contents by path relative to the output directory.
type Files map[string][]byte

// Render produces the files of the lab from a valid, resolved lab file.
// source names the file that a person edits in the generated headers.
func Render(l *Lab, source string) (Files, error) {
	if err := l.Validate(); err != nil {
		return nil, err
	}
	if l.Arch == "" || l.Accel == "" {
		return nil, errors.New("the spec's arch and accel are not resolved: call Resolve first")
	}
	data := struct {
		Source   string
		Machines []Node
		Arch     string
		Accel    string
		Username string
		Password string
		DiskGiB  int
	}{
		Source:   source,
		Machines: l.Plan(),
		Arch:     l.Arch,
		Accel:    l.Accel,
		Username: BMCUsername,
		Password: BMCPassword,
		DiskGiB:  diskGiB,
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
	FileFleet: Template(FileFleet, fleetTemplate),
	FileTaps:  Template(FileTaps, tapsTemplate),
}

// Template parses the template of a rendered file. A value that the data
// does not have is an error, not an empty string.
func Template(name, text string) *template.Template {
	return template.Must(template.New(name).Option("missingkey=error").Parse(text))
}

const fleetTemplate = `# Generated from {{.Source}}. Do not edit: change the spec and run mise run lab:up.
#
# The machines of the virtual lab, as ` + "`pk-lab sim fleet --config`" + ` serves them:
# one simulated BMC per entry, each driving one QEMU machine. All values are
# synthetic and derived from the machine's index: the MACs are locally
# administered, the addresses are the lab bridge's, and the credentials open
# nothing but a simulator.
#
# Relative paths are relative to the repository root.
stateDir: .lab/state # per machine: disk, UEFI variables, console log
mediaCache: .lab/cache # downloaded installer images, kept across lab:down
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

// One tap per line, for scripts/net.sh up.
const tapsTemplate = `{{range .Machines}}{{.Tap}}
{{end}}`
