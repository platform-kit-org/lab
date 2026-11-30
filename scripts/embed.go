// Package scripts holds the shell part of the lab tool. pk-lab has the files
// inside and runs them: tool.sh does the work of the commands that change
// the workstation, net.sh makes and removes the lab network, and distro.sh
// names the packages of a distribution.
package scripts

import "embed"

// Tool is the script that pk-lab runs. It needs the other files of FS in its
// folder.
const Tool = "tool.sh"

// FS has the files of the shell part.
//
//go:embed tool.sh net.sh distro.sh
var FS embed.FS
