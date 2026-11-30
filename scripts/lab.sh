#!/usr/bin/env bash
# The verbs of the virtual lab, as the tasks `mise run lab:<verb>` call them.
# The lab has two parts: the lab tool (scripts/tool.sh: the machines, the
# network, the kind cluster) and the scenario that uses it. The only scenario
# is the one of metal, so this script runs it.
set -euo pipefail

exec "$(dirname "$0")/../scenarios/metal/lab.sh" "$@"
