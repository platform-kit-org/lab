package reach

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"

	"go.yaml.in/yaml/v4"
)

// file is the form of a probe file: the list of the endpoints that a
// scenario needs.
//
//	probes:
//	  - { kind: https, target: "https://ghcr.io/v2/", who: machines, for: images }
//	  - { kind: dns, target: "1.1.1.1:53", who: machines, for: names, name: ghcr.io }
type file struct {
	Probes []Probe `yaml:"probes"`
}

// Load reads and validates a probe file.
func Load(path string) ([]Probe, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	probes, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return probes, nil
}

// Parse decodes and validates a probe file. An unknown key is an error.
func Parse(raw []byte) ([]Probe, error) {
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	var errs []error
	for i, p := range f.Probes {
		where := fmt.Sprintf("probes[%d]", i)
		if !slices.Contains([]string{ProbeDNS, ProbeNTP, ProbeHTTPS, ProbeTLS}, p.Kind) {
			errs = append(errs, fmt.Errorf("%s.kind %q is not one of %s, %s, %s, %s", where, p.Kind, ProbeDNS, ProbeNTP, ProbeHTTPS, ProbeTLS))
		}
		if p.Who != FromWorkstation && p.Who != FromMachines {
			errs = append(errs, fmt.Errorf("%s.who %q is not one of %s, %s", where, p.Who, FromWorkstation, FromMachines))
		}
		if p.Target == "" {
			errs = append(errs, fmt.Errorf("%s.target is empty", where))
		}
		if p.Kind == ProbeDNS && p.Name == "" {
			errs = append(errs, fmt.Errorf("%s.name is empty: a dns probe asks the server for a name", where))
		}
	}
	return f.Probes, errors.Join(errs...)
}

// Marshal writes the probes as a probe file.
func Marshal(probes []Probe) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(file{Probes: probes}); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
