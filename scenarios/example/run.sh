#!/usr/bin/env bash
# The example scenario, from start to stop. It has no component: it uses only
# what each scenario gets from the lab tool, and shows how.
#
#   1. pk-lab doctor, up and status make the lab from lab.yaml.
#   2. The inventory names the kind cluster, the machines and their BMCs.
#   3. The script powers one machine on through its BMC (Redfish), reads the
#      serial console of the machine, and powers it off.
#   4. pk-lab down and reset remove the lab.
#
# The workflow lab-e2e runs this script as the round of the lab tool.
#
# usage: scenarios/example/run.sh     (or: mise run lab:example)
#   PK_LAB_DIR=<dir>   the lab directory (default: .lab-example)
set -euo pipefail

HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
PK_LAB=$ROOT/bin/pk-lab
# pk-lab reads the lab directory from this variable. The example has its own
# directory, so that it shares no disk with a different scenario.
export PK_LAB_DIR=${PK_LAB_DIR:-$ROOT/.lab-example}
INVENTORY=$PK_LAB_DIR/generated/inventory.yaml

die() {
  echo "example: $*" >&2
  exit 1
}

step() {
  echo >&2
  echo "== $*" >&2
}

# inv <expression> prints one value of the inventory.
inv() { yq -r "$1" "$INVENTORY"; }

# redfish <path> [curl args] sends one request to the BMC of the first
# machine. The BMC is on the workstation, so no proxy is between.
redfish() {
  local path=$1
  shift
  curl --silent --show-error --fail --insecure --noproxy '*' --max-time 10 \
    --user "$BMC_USER:$BMC_PASSWORD" "$@" "$BMC_URL$path"
}

# power_of <BMC URL> prints the power state that a BMC shows.
power_of() {
  local url=$1 system
  system=$(curl --silent --show-error --fail --insecure --noproxy '*' --max-time 10 \
    --user "$BMC_USER:$BMC_PASSWORD" "$url/redfish/v1/Systems" | jq -r '.Members[0]."@odata.id"')
  curl --silent --show-error --fail --insecure --noproxy '*' --max-time 10 \
    --user "$BMC_USER:$BMC_PASSWORD" "$url$system" | jq -r '.PowerState'
}

# power <type> sends the reset action of the system (On, ForceOff).
power() {
  redfish "$RESET" --output /dev/null --request POST \
    --header 'Content-Type: application/json' --data "{\"ResetType\":\"$1\"}"
}

# wait_for <seconds> <what> <command...> runs the command once a second until
# it succeeds.
wait_for() {
  local seconds=$1 what=$2 deadline
  shift 2
  deadline=$((SECONDS + seconds))
  until "$@"; do
    ((SECONDS < deadline)) || die "$what did not occur in $seconds seconds"
    sleep 1
  done
}

power_is() { [[ $(power_of "$BMC_URL") == "$1" ]]; }
console_has() { [[ -r $CONSOLE ]] && grep --quiet --text --fixed-strings "$1" "$CONSOLE"; }

# After a failure, the lab stays as it is, for a look.
STARTED=
finish() {
  local status=$?
  [[ $status -ne 0 && -n $STARTED ]] || return 0
  echo >&2
  echo "example: the round failed. The lab stays as it is." >&2
  echo "  State:       $PK_LAB status --dir $PK_LAB_DIR" >&2
  echo "  Diagnostics: $PK_LAB collect --dir $PK_LAB_DIR" >&2
  echo "  Stop:        $PK_LAB down --dir $PK_LAB_DIR" >&2
}
trap finish EXIT

[[ -x $PK_LAB ]] || die "$PK_LAB is missing. Build it: mise run build:pk-lab"
for name in curl jq yq; do
  command -v "$name" >/dev/null || die "$name is not on the PATH. Run the example through mise: mise run lab:example"
done

step "check the workstation"
"$PK_LAB" doctor --lab "$HERE/lab.yaml"

step "start the lab"
STARTED=yes
"$PK_LAB" up --lab "$HERE/lab.yaml"
"$PK_LAB" status

step "the kind cluster"
KIND_KUBECONFIG=$(inv '.kindCluster.kubeconfig')
kubectl --kubeconfig "$KIND_KUBECONFIG" wait --for=condition=Ready node --all --timeout=180s

step "power $(inv '.machines[0].name') on through its BMC"
BMC_URL=$(inv '.machines[0].bmc.url')
BMC_USER=$(inv '.machines[0].bmc.username')
BMC_PASSWORD=$(inv '.machines[0].bmc.password')
CONSOLE=$(inv '.machines[0].console')
OTHER_BMC_URL=$(inv '.machines[1].bmc.url')
SYSTEM=$(redfish /redfish/v1/Systems | jq -r '.Members[0]."@odata.id"')
RESET=$(redfish "$SYSTEM" | jq -r '.Actions."#ComputerSystem.Reset".target')
[[ $RESET == /* ]] || die "the system $SYSTEM of $BMC_URL names no reset action"
redfish "$SYSTEM" | jq -r '"\(.SerialNumber)  power \(.PowerState)"'
[[ $(redfish "$SYSTEM" | jq -r '.SerialNumber') == "$(inv '.machines[0].serial')" ]] \
  || die "the BMC shows a different serial than the inventory"
power_is Off || die "the machine has power before the round gave it power"
OTHER_POWER=$(power_of "$OTHER_BMC_URL")
power On
wait_for 30 "power On" power_is On
# Each BMC has its own machine.
[[ $(power_of "$OTHER_BMC_URL") == "$OTHER_POWER" ]] \
  || die "the power of $(inv '.machines[1].name') changed, and the round sent its BMC no request"

# The disk is empty, so the firmware finds nothing to start. Its lines on the
# serial console show that the machine runs.
step "read the console ($CONSOLE)"
wait_for 180 "a line of the firmware on the console" console_has "BdsDxe:"
grep --text --fixed-strings "BdsDxe:" "$CONSOLE" | tr -d '\r' | head -n 5
"$PK_LAB" status

step "power the machine off"
power ForceOff
wait_for 30 "power Off" power_is Off

step "stop the lab"
"$PK_LAB" down
STARTED=
if "$PK_LAB" status >/dev/null 2>&1; then
  die "pk-lab status finds the lab after pk-lab down"
fi
"$PK_LAB" reset
[[ ! -e $PK_LAB_DIR/state ]] || die "$PK_LAB_DIR/state is there after pk-lab reset"

step "done"
