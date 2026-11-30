# shellcheck shell=bash
# The tool part of the virtual lab, sourced by the script of a scenario, never
# run: the machines (a fleet of simulated BMCs, each driving a QEMU machine),
# the lab network, a kind cluster on that network, and the checks of the
# workstation. It knows nothing about what a scenario runs on the machines.
#
# A scenario gives the files: the fleet file and the tap list (the package
# spec renders them) and the kind cluster definition.

# The tools below (realpath -m, /proc, ip) are those of Linux. Without this,
# macOS stops at the first realpath with no word on why.
[[ $(uname -s) == Linux ]] || {
  echo "Error: the virtual lab runs on Linux only. On a Mac, run it in an ARM64 Linux VM: https://lab.platform-kit.org/reference/prerequisites/#apple-silicon" >&2
  exit 1
}

# The repository of the lab tool.
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
# The Go part of the lab, as mise run build puts it into bin/.
PK_LAB=$ROOT/bin/pk-lab
# shellcheck source=scripts/distro.sh
source "$ROOT/scripts/distro.sh"
LAB_DIR=$(realpath -m "${PK_LAB_DIR:-$ROOT/.lab}")
# shellcheck disable=SC2034 # the scenario gives it to its render
ACCEL=${PK_LAB_ACCEL:-}
# Everything rendered from the spec. Generated, never edited, never committed.
GEN=$LAB_DIR/generated
# shellcheck disable=SC2034 # the scenario gives it to fleet_up, collect and reset
FLEET=$GEN/fleet.yaml
# shellcheck disable=SC2034 # the scenario gives it to doctor_disk
MIN_FREE_GIB=${PK_LAB_MIN_FREE_GIB:-15}

# Every kubectl and kind call talks to the lab's own kubeconfig. The person's
# ~/.kube/config is never read and never written.
export KUBECONFIG=$LAB_DIR/kubeconfig

die() {
  echo "Error: $*" >&2
  exit 1
}

step() { echo "== $*" >&2; }

# The file fleet_up leaves in the fleet's state directory. reset removes a
# directory outside the lab directory only when it carries this mark. A lab
# that an older version started has the mark of that version.
STATE_MARK=.pk-lab-state
OLD_STATE_MARK=.pk-metal-lab-state

state_dir_marked() { [[ -f $1/$STATE_MARK || -f $1/$OLD_STATE_MARK ]]; }

# ---------------------------------------------------------------- fleet file

fleet_query() {
  local fleet=$1 expression=$2
  [[ -r $fleet ]] || die "$fleet is not readable. Render the lab: mise run lab:render"
  yq -r "$expression" "$fleet"
}

# The expression stays inside what jq and yq agree on, so the answer does not
# depend on which of the two yq implementations is on the PATH.
fleet_listens() { fleet_query "$1" '.machines[].listen'; }

# The directory the fleet keeps disks and firmware state in. Relative paths in
# the fleet file are relative to the repository root, which is where `fleet`
# starts the process.
fleet_state_dir() {
  local root=$1 fleet=$2 dir
  dir=$(fleet_query "$fleet" '.stateDir')
  [[ -n $dir && $dir != null ]] || die "$fleet has no stateDir. Render the lab again: mise run lab:render"
  case "$dir" in
    /*) echo "$dir" ;;
    *) echo "$root/$dir" ;;
  esac
}

# ---------------------------------------------------------------- doctor

# Prints a line per check and returns the number of failed ones. A check is a
# description, a fix and a command; the command's exit status is the verdict.
check() {
  local what=$1 fix=$2
  shift 2
  if "$@" >/dev/null 2>&1; then
    echo "ok    $what" >&2
    return 0
  fi
  echo "MISS  $what" >&2
  echo "      fix: $fix" >&2
  return 1
}

have() { command -v "$1" >/dev/null 2>&1; }

# A line of information in doctor's output: neither a pass nor a miss.
note() { echo "note  $*" >&2; }

kvm_usable() { [[ -r /dev/kvm && -w /dev/kvm ]]; }

net_tools_present() { have ip && have iptables; }

ip_forward_on() { [[ $(</proc/sys/net/ipv4/ip_forward) == 1 ]]; }

# The workstation's CPU architecture as Go and Talos name it.
host_arch() {
  case "$(uname -m)" in
    x86_64) echo amd64 ;;
    aarch64 | arm64) echo arm64 ;;
    *) uname -m ;;
  esac
}

# The QEMU system emulator for the machines' architecture.
qemu_binary() {
  case "$1" in
    arm64) echo qemu-system-aarch64 ;;
    *) echo qemu-system-x86_64 ;;
  esac
}

# The fleet runs $PK_METAL_QEMU, else the emulator for the machines'
# architecture from the PATH, else, for the workstation's own architecture,
# /usr/libexec/qemu-kvm, where RHEL and its rebuilds install QEMU.
qemu_present() {
  local arch=$1
  if [[ -n "${PK_METAL_QEMU:-}" ]]; then [[ -x "$PK_METAL_QEMU" ]]; return; fi
  have "$(qemu_binary "$arch")" || { [[ $arch == "$(host_arch)" ]] && [[ -x /usr/libexec/qemu-kvm ]]; }
}

qemu_fix() {
  local arch=$1
  if [[ -n "${PK_METAL_QEMU:-}" ]]; then
    echo "PK_METAL_QEMU=$PK_METAL_QEMU is not an executable file; point it at the QEMU system emulator or unset it"
  elif [[ $arch == arm64 ]]; then
    install_hint "qemu-system-arm qemu-utils" "qemu-kvm qemu-img" "qemu-system-aarch64-core qemu-img"
  else
    install_hint "qemu-system-x86 qemu-utils" "qemu-kvm qemu-img" "qemu-system-x86-core qemu-img"
  fi
}

# The UEFI firmware pairs the QEMU driver probes (machine/qemu),
# in its order. amd64 (OVMF): Fedora and RHEL (edk2-ovmf), Debian and Ubuntu
# (ovmf), Arch. arm64 (AAVMF): Debian and Ubuntu (qemu-efi-aarch64), Fedora
# and RHEL (edk2-aarch64), Arch (edk2-aarch64).
firmware_pairs() {
  case "$1" in
    arm64)
      echo "/usr/share/AAVMF/AAVMF_CODE.fd /usr/share/AAVMF/AAVMF_VARS.fd"
      echo "/usr/share/edk2/aarch64/QEMU_EFI-pflash.raw /usr/share/edk2/aarch64/vars-template-pflash.raw"
      echo "/usr/share/edk2/aarch64/QEMU_CODE.fd /usr/share/edk2/aarch64/QEMU_VARS.fd"
      ;;
    *)
      echo "/usr/share/edk2/ovmf/OVMF_CODE.fd /usr/share/edk2/ovmf/OVMF_VARS.fd"
      echo "/usr/share/OVMF/OVMF_CODE.fd /usr/share/OVMF/OVMF_VARS.fd"
      echo "/usr/share/OVMF/OVMF_CODE_4M.fd /usr/share/OVMF/OVMF_VARS_4M.fd"
      echo "/usr/share/edk2-ovmf/x64/OVMF_CODE.fd /usr/share/edk2-ovmf/x64/OVMF_VARS.fd"
      ;;
  esac
}

firmware_present() {
  local arch=$1 code vars
  if [[ -n ${PK_METAL_OVMF_CODE:-} ]]; then
    [[ -r $PK_METAL_OVMF_CODE && -r ${PK_METAL_OVMF_VARS:-} ]]
    return
  fi
  while read -r code vars; do
    [[ -r $code && -r $vars ]] && return 0
  done < <(firmware_pairs "$arch")
  return 1
}

firmware_fix() {
  if [[ $1 == arm64 ]]; then
    echo "$(install_hint qemu-efi-aarch64 edk2-aarch64), or point PK_METAL_OVMF_CODE and PK_METAL_OVMF_VARS at a firmware pair (a CODE file and its VARS template, e.g. under /usr/share/AAVMF or /usr/share/edk2/aarch64)"
  else
    echo "$(install_hint ovmf edk2-ovmf), or point PK_METAL_OVMF_CODE and PK_METAL_OVMF_VARS at a firmware pair (a CODE file and its VARS template, e.g. under /usr/share/edk2/ovmf or /usr/share/OVMF)"
  fi
}

# The lab is built on Docker Engine on the host itself: kind's node sits on a
# host bridge the lab network routes to, and scripts/net.sh puts its forwarding
# rules into Docker's DOCKER-USER chain. Podman (also behind the podman-docker
# shim, where `docker` is podman) and Docker Desktop (the engine runs in a VM)
# answer `docker info` as well, but neither gives that.
docker_is_engine() {
  local version os
  version=$(docker version 2>/dev/null) || return 1
  grep -qi podman <<<"$version" && return 1
  os=$(docker info --format '{{.OperatingSystem}}' 2>/dev/null) || return 1
  [[ $os != *"Docker Desktop"* ]]
}

# Rootless Docker runs the kind node in a user namespace behind a userspace
# network: the node's traffic does not come from a host bridge and there is no
# DOCKER-USER chain in the host's firewall. Nobody has run the lab that way.
docker_is_rootful() {
  local options
  options=$(docker info --format '{{.SecurityOptions}}' 2>/dev/null) || return 1
  [[ $options != *rootless* ]]
}

# The proxy settings the lab's processes inherit, if any.
proxy_in_use() { [[ -n ${HTTPS_PROXY:-}${https_proxy:-}${HTTP_PROXY:-}${http_proxy:-} ]]; }

# Succeeds when NO_PROXY sends the lab network past the proxy. The simulated
# BMCs fetch boot media from https://10.77.0.1:30443 and honour HTTPS_PROXY,
# and so does curl in this script; a proxy cannot reach the lab bridge. Go and
# curl (7.86 and later) both read CIDR entries.
no_proxy_covers_lab() {
  local entry
  local -a entries
  IFS=, read -r -a entries <<<"${NO_PROXY:-},${no_proxy:-}"
  for entry in "${entries[@]}"; do
    entry=${entry// /}
    case "$entry" in
      10.77.0.0/24 | 10.77.0.0/16 | 10.0.0.0/8 | 10.77.0.1 | '*') return 0 ;;
    esac
  done
  return 1
}

sudo_usable() { (( EUID == 0 )) || sudo -n true || sudo -v; }

firewalld_active() { have systemctl && systemctl is-active --quiet firewalld 2>/dev/null; }

nftables_service_active() { have systemctl && systemctl is-active --quiet nftables 2>/dev/null; }

cgroup_v2() { [[ -f /sys/fs/cgroup/cgroup.controllers ]]; }

enough_memory() {
  local need_mib=$1 available_kib
  available_kib=$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo)
  (( available_kib / 1024 >= need_mib ))
}

# Measures the file system the lab directory will be on. The directory may not
# exist yet; doctor creates nothing, so this measures its nearest existing
# parent, which a mistyped PK_LAB_DIR does not leave behind as a new directory.
enough_disk() {
  local dir=$1 need_gib=$2 free_kib
  while [[ ! -d $dir ]]; do
    dir=$(dirname "$dir")
  done
  free_kib=$(df -Pk "$dir" | awk 'NR == 2 {print $4}')
  (( free_kib / 1024 / 1024 >= need_gib ))
}

# ---------------------------------------------------------------- doctor, in parts

# The number of checks that failed. Each part below adds to it. A scenario
# puts its own checks between the parts, and adds to it with doctor_miss.
DOCTOR_MISSES=0

doctor_miss() { DOCTOR_MISSES=$((DOCTOR_MISSES + 1)); }

# The tools that mise installs at their pinned versions (the arguments), then
# curl.
doctor_tools() {
  local tool
  for tool in "$@"; do
    check "$tool" "mise install (the version is pinned in mise.toml)" have "$tool" || doctor_miss
  done
  check "curl" "$(install_hint curl curl)" have curl || doctor_miss
}

# Docker, as the lab network and kind need it. It fails when the daemon does
# not answer: then a scenario has no use for a check that asks Docker.
doctor_docker() {
  if ! check "docker daemon answers" \
    "install Docker Engine (https://docs.docker.com/engine/install/), start it (sudo systemctl enable --now docker), and add yourself to its group: sudo usermod -aG docker \$USER, then log in again. Membership of the docker group is as good as root on this host; on a shared machine, decide that on purpose" \
    docker info; then
    doctor_miss
    return 1
  fi
  check "docker is Docker Engine on this host (not podman, not Docker Desktop)" \
    "the lab needs Docker Engine: kind's node must sit on a host bridge, and scripts/net.sh uses Docker's DOCKER-USER chain. Podman and the podman-docker shim are not supported (on RHEL: sudo dnf remove podman-docker, then install Docker Engine from https://docs.docker.com/engine/install/rhel/); Docker Desktop runs the engine in a VM the lab bridge cannot reach" \
    docker_is_engine || doctor_miss
  check "docker runs as root (rootless Docker is not supported)" \
    "the lab's network expects the kind node on a host bridge and Docker's rules in the host firewall; rootless Docker gives neither. Use the system Docker Engine: unset DOCKER_HOST, or docker context use default" \
    docker_is_rootful || doctor_miss
  # The machines' traffic is routed through the workstation. Docker Engine
  # turns IPv4 forwarding on when it starts; scripts/net.sh does not.
  check "IPv4 forwarding is on (Docker Engine turns it on)" \
    "restart Docker: sudo systemctl restart docker. Do not set \"ip-forward\": false in /etc/docker/daemon.json" \
    ip_forward_on || doctor_miss
}

doctor_kind() {
  local kind_config=$1
  check "kind cluster definition $kind_config" \
    "point PK_LAB_KIND_CONFIG at a kind config file, or unset it to use kind.yaml" \
    test -r "$kind_config" || doctor_miss
}

# What QEMU needs to run machines of this architecture with this accelerator.
doctor_machines() {
  local arch=$1 accel=$2 spec=$3
  if [[ $accel == kvm ]]; then
    check "/dev/kvm is usable by $(id -un)" \
      "enable virtualization in the firmware setup, load the module (sudo modprobe kvm_intel || sudo modprobe kvm_amd) and join the group: sudo usermod -aG kvm \$USER (then log in again). Or run the machines without KVM: set accel: tcg in $spec" \
      kvm_usable || doctor_miss
  elif [[ $arch == "$(host_arch)" ]]; then
    note "the $arch machines run under tcg: QEMU emulates their CPU without KVM, and a boot takes minutes. Once /dev/kvm is usable, the lab uses KVM."
  else
    note "the $arch machines run under tcg: QEMU emulates their CPU, which is not the $(host_arch) CPU of this workstation, and a boot takes minutes."
  fi
  check "QEMU for $arch machines ($(qemu_binary "$arch")$([[ $arch == "$(host_arch)" ]] && echo ", /usr/libexec/qemu-kvm") or \$PK_METAL_QEMU)" \
    "$(qemu_fix "$arch")" qemu_present "$arch" || doctor_miss
  check "qemu-img" "$(install_hint qemu-utils qemu-img)" have qemu-img || doctor_miss
  check "UEFI firmware for $arch machines" "$(firmware_fix "$arch")" firmware_present "$arch" || doctor_miss
}

# What scripts/net.sh needs.
doctor_network() {
  check "ip and iptables" "$(install_hint "iproute2 iptables" "iproute iptables-nft")" \
    net_tools_present || doctor_miss
  # sudo -v only refreshes sudo's timestamp and runs nothing as root, but it can
  # ask for the password here, in a command that otherwise changes nothing.
  check "sudo (the lab network needs root; this may ask for your password)" \
    "run from a terminal where sudo can ask for the password, or configure passwordless sudo for ip, iptables, nft and firewall-cmd" \
    sudo_usable || doctor_miss
  if firewalld_active; then
    # firewalld (RHEL, Fedora) keeps its own nftables table, and its reject
    # there wins over the ACCEPT rules scripts/net.sh adds through iptables.
    check "firewall-cmd (firewalld is active; scripts/net.sh puts pkbr0 into its trusted zone)" \
      "$(install_hint firewalld firewalld)" have firewall-cmd || doctor_miss
  fi
  if nftables_service_active; then
    note "nftables.service is active. scripts/net.sh up warns if its ruleset drops input or forwarded traffic on pkbr0 by policy."
  fi
}

# For a workstation behind a proxy (proxy_in_use).
doctor_no_proxy() {
  check "NO_PROXY includes the lab network 10.77.0.0/24 (a proxy is set)" \
    "export NO_PROXY=\"\${NO_PROXY:+\$NO_PROXY,}10.77.0.0/24,localhost,127.0.0.1,.local\"; export no_proxy=\"\$NO_PROXY\" (add the kind network too: docker network inspect kind --format '{{range .IPAM.Config}}{{.Subnet}} {{end}}')" \
    no_proxy_covers_lab || doctor_miss
}

doctor_disk() {
  local lab_dir=$1 min_free_gib=$2
  check "$min_free_gib GiB free under $lab_dir" \
    "free some space, move the lab (PK_LAB_DIR=/path/with/space), or lower the bar: PK_LAB_MIN_FREE_GIB=10" \
    enough_disk "$lab_dir" "$min_free_gib" || doctor_miss
}

# The last part: it stops the script when a check failed.
doctor_result() {
  (( DOCTOR_MISSES == 0 )) || die "$DOCTOR_MISSES prerequisite(s) missing, see the fix under each MISS above."
  echo "the workstation has what the lab needs" >&2
}

# ---------------------------------------------------------------- up, in parts

network_up() {
  local root=$1 gen=$2 taps
  step "lab network"
  mapfile -t taps <"$gen/taps"
  "$root/scripts/net.sh" up "${taps[@]}"
}

# The host addresses the kind config publishes ports on, other than "all".
kind_listen_addresses() {
  yq -r '.nodes[] | .extraPortMappings // [] | .[] | .listenAddress // ""' "$1" \
    | grep -v -x -e '' -e '0.0.0.0' -e '::' | sort -u
}

# kind.yaml publishes the media port on the lab bridge address only, so the
# simulated BMCs and the media service do not answer on the workstation's other
# interfaces. Docker can bind that address only while the bridge has it: the
# network comes first, and a node container that stopped while the bridge was
# gone (a reboot) is started again once it is back.
cluster_listen_guard() {
  local kind_config=$1 address
  while read -r address; do
    [[ -n $address ]] || continue
    ip -o addr show | grep -qF " $address/" || die "$kind_config publishes a port on $address, and no interface has that address.
  The lab network gives it to the bridge; bring that up first: mise run lab:up (or: scripts/net.sh up)"
  done < <(kind_listen_addresses "$kind_config")
}

cluster_up() {
  local lab_dir=$1 cluster=$2 kind_config=$3 node
  step "kind cluster $cluster"
  mkdir -p "$lab_dir"
  cluster_listen_guard "$kind_config"
  if kind get clusters 2>/dev/null | grep -qx "$cluster"; then
    echo "  exists, reusing it" >&2
    node=$cluster-control-plane
    if [[ $(docker inspect --format '{{.State.Running}}' "$node" 2>/dev/null) == false ]]; then
      echo "  its node container $node is stopped, starting it" >&2
      docker start "$node" >&2 || die "docker could not start $node. Its message above says why; start over with: mise run lab:down && mise run lab:up"
    fi
    kind export kubeconfig --name "$cluster" --kubeconfig "$lab_dir/kubeconfig" >&2
  else
    kind create cluster --name "$cluster" --config "$kind_config" --kubeconfig "$lab_dir/kubeconfig" --wait 180s >&2 \
      || die "kind could not create the cluster. Its own message above says why; a leftover
  from an earlier run is removed with: mise run lab:down"
  fi
  chmod 600 "$lab_dir/kubeconfig"
}

# Succeeds when the pid file names a live fleet process started from this
# repository. The command line is compared, not just the pid: a pid file outlives
# its process, and the number may belong to something else by now.
fleet_running() {
  local lab_dir=$1 pid
  [[ -s $lab_dir/fleet.pid ]] || return 1
  pid=$(<"$lab_dir/fleet.pid")
  [[ $pid =~ ^[0-9]+$ && -r /proc/$pid/cmdline ]] || return 1
  [[ $(tr '\0' ' ' <"/proc/$pid/cmdline") == "$PK_LAB sim fleet "* ]]
}

# Marks the fleet's state directory as the lab's, for reset. Only a directory
# the lab creates, or one that is empty, gets the mark: a stateDir that points
# at existing content (a typo, a source directory) stays unmarked, and reset
# refuses it.
mark_state_dir() {
  local dir=$1
  if ! state_dir_marked "$dir" && [[ -d $dir && -n $(ls -A "$dir") ]]; then
    return 0
  fi
  mkdir -p "$dir"
  echo "The virtual lab's machine disks (stateDir of the rendered fleet). mise run lab:reset removes this directory." \
    >"$dir/$STATE_MARK"
}

fleet_up() {
  local root=$1 lab_dir=$2 fleet=$3
  local listen deadline pid
  step "simulated fleet"
  [[ -x $PK_LAB ]] || die "$PK_LAB is missing. Build it: mise run build"
  mkdir -p "$lab_dir"
  mark_state_dir "$(fleet_state_dir "$root" "$fleet")"
  if fleet_running "$lab_dir"; then
    echo "  already running (pid $(<"$lab_dir/fleet.pid"))" >&2
  else
    # What the fleet was started with, for rerender_guard.
    cp "$fleet" "$lab_dir/fleet.running.yaml"
    # Its own session, so it outlives this script and the terminal; started in
    # the repository root, which the relative paths in the fleet file refer to.
    (
      cd "$root" || exit
      setsid nohup "$PK_LAB" sim fleet --config "$fleet" >>"$lab_dir/fleet.log" 2>&1 </dev/null &
      echo $! >"$lab_dir/fleet.pid"
    )
    echo "  started (pid $(<"$lab_dir/fleet.pid"), log $lab_dir/fleet.log)" >&2
  fi

  # The outcome guard: a started process is not a listening BMC. Wait for every
  # endpoint to answer its service root, and stop waiting when the process dies.
  # Liveness is asked of the pid and not of fleet_running: for a moment after the
  # start, the pid still runs setsid or nohup, which exec into pk-lab later.
  deadline=$((SECONDS + 60))
  pid=$(<"$lab_dir/fleet.pid")
  while read -r listen; do
    until curl --silent --insecure --fail --max-time 3 --output /dev/null "https://$listen/redfish/v1"; do
      kill -0 "$pid" 2>/dev/null || die "the fleet process exited. Its last words:
$(tail -n 20 "$lab_dir/fleet.log" 2>/dev/null)
  Full log: $lab_dir/fleet.log"
      (( SECONDS < deadline )) || die "the BMC at https://$listen/redfish/v1 does not answer after 60s.
  Is the lab network up (scripts/net.sh status)? Log: $lab_dir/fleet.log"
      sleep 1
    done
    echo "  BMC https://$listen answers" >&2
  done < <(fleet_listens "$fleet")
}

fleet_down() {
  local lab_dir=$1
  local pid waited=0
  if ! fleet_running "$lab_dir"; then
    rm -f "$lab_dir/fleet.pid" "$lab_dir/fleet.running.yaml"
    return 0
  fi
  pid=$(<"$lab_dir/fleet.pid")
  echo "  stopping the fleet (pid $pid)" >&2
  kill "$pid"
  # The fleet powers its machines off on the way out; give it time before
  # insisting, or a disk image is left half written.
  while kill -0 "$pid" 2>/dev/null; do
    if (( waited >= 30 )); then
      echo "  it did not stop within 30s, killing it" >&2
      kill -KILL "$pid" 2>/dev/null || true
      break
    fi
    sleep 1
    waited=$((waited + 1))
  done
  rm -f "$lab_dir/fleet.pid" "$lab_dir/fleet.running.yaml"
}

# ---------------------------------------------------------------- collect, down, reset

# The part of the diagnostics that each lab has: the state of the network, the
# log of the fleet and the logs of the machines.
collect_lab() {
  local root=$1 lab_dir=$2 fleet=$3 out=$4
  local state_dir log taps=()
  # net.sh status checks only the taps it is given.
  mapfile -t taps <"$(dirname "$fleet")/taps" || true
  "$root/scripts/net.sh" status "${taps[@]}" >"$out/network.txt" 2>&1 || true
  cp "$lab_dir/fleet.log" "$out/" 2>/dev/null || true
  state_dir=$(fleet_state_dir "$root" "$fleet")
  if [[ -d $state_dir ]]; then
    while IFS= read -r -d '' log; do
      mkdir -p "$out/machines/$(basename "$(dirname "$log")")"
      cp "$log" "$out/machines/$(basename "$(dirname "$log")")/"
    done < <(find "$state_dir" -type f -name '*.log' -print0)
  fi
}

kind_down() {
  local cluster=$1
  if have kind && kind get clusters 2>/dev/null | grep -qx "$cluster"; then
    kind delete cluster --name "$cluster" >&2
  fi
}

network_down() {
  local root=$1
  "$root/scripts/net.sh" down
}

# Succeeds when a directory may be removed as the fleet's state: it is not the
# file system root, the home directory, the repository or a directory above it,
# and it is either inside the lab directory or carries the mark fleet_up
# leaves. The path comes out of a file somebody edits; `stateDir: .` or
# `stateDir: metal` must not take the source tree with it.
state_dir_removable() {
  local dir=$1 root=$2 lab_dir=$3
  dir=$(realpath -m "$dir")
  root=$(realpath -m "$root")
  lab_dir=$(realpath -m "$lab_dir")
  [[ $dir != / && $dir != "$(realpath -m ~)" ]] || return 1
  case "$root/" in
    "$dir"/*) return 1 ;;
  esac
  # Inside the lab directory counts only while the lab directory is not the
  # repository itself (PK_LAB_DIR=. would make the whole tree "inside").
  case "$root/" in
    "$lab_dir"/*) ;;
    *)
      case "$dir" in
        "$lab_dir"/?*) return 0 ;;
      esac
      ;;
  esac
  state_dir_marked "$dir"
}

# Removes the disks and the firmware state of the machines. It refuses while
# the fleet runs, and a directory that may not be the lab's.
state_wipe() {
  local root=$1 lab_dir=$2 fleet=$3
  local state_dir
  fleet_running "$lab_dir" \
    && die "the fleet is running and has the disks open. Take the lab down first: mise run lab:down"
  state_dir=$(fleet_state_dir "$root" "$fleet")
  if [[ ! -e $state_dir ]]; then
    echo "nothing to wipe: $state_dir does not exist" >&2
    return 0
  fi
  state_dir_removable "$state_dir" "$root" "$lab_dir" \
    || die "stateDir in $fleet resolves to $state_dir. That is not inside $lab_dir and has no
  $STATE_MARK file, so it may not be the lab's (or it holds the repository). Nothing was removed.
  Remove the directory by hand if it really holds the lab's disks."
  rm -rf "$state_dir"
  echo "wiped $state_dir. The next lab:up installs every machine from scratch." >&2
}
