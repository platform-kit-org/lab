// Package lab holds the lab file of the virtual lab, for a program or a
// test of another repository that renders the same lab.
package lab

import _ "embed"

// SpecFile is lab.yaml: the lab that `mise run lab:up` and the lab-e2e
// workflow render. Parse it with the package scenarios/metal.
//
//go:embed lab.yaml
var SpecFile []byte
