# lab

lab is the virtual lab of [platform-kit](https://platform-kit.org/). It runs
three virtual machines with simulated management controllers on one
workstation. The operator of
[pk-metal](https://github.com/platform-kit-org/metal) takes them from an
inventory entry to a three-node Kubernetes cluster. The machines are real
UEFI machines under QEMU, the install is a real Talos install, and the
operator runs from the same image and manifests that a real site uses. Only
the hardware is simulated.

The documentation is on <https://lab.platform-kit.org/>. Start with the
tutorial
[Your first cluster in the lab](https://metal.platform-kit.org/learn/lab-first-cluster/).
New to Kubernetes, or coming from PXE, kickstart, Foreman or xCAT? Read
[pk-metal for system administrators](https://metal.platform-kit.org/start/for-sysadmins/)
first. It maps the objects here to the tools you know, says where each piece
of state lives, and lists what is destructive.

## Status

Experimental. There is no release.

- The lab has no copy of the operator. The file `metal.ref` names one commit
  of [platform-kit-org/metal](https://github.com/platform-kit-org/metal). The
  lab gets that commit and builds the operator image and `pk-metal` from it.
  To use your work tree of metal, set `PK_METAL_DIR`.
- The lab proves the operator on simulated hardware. It does not prove that a
  given server model works.
- The code is under the Apache License 2.0. See [LICENSE](LICENSE).

## What the repository holds

| Part | Folder | What it is |
| --- | --- | --- |
| Tasks and scripts | [`mise.toml`](mise.toml), [`scripts/`](scripts) | `mise run lab:up` and the other tasks. They call `scripts/lab.sh`, which runs the scenario of metal. `scripts/tool.sh` and `scripts/net.sh` are the shell part of the lab tool. `pk-lab` has them inside. |
| Lab file | [`lab.yaml`](lab.yaml) | The size of the lab and the shape of the machines. The Go package at the root has the same file for the tests of other repositories. |
| `pk-lab` | [`cmd/pk-lab/`](cmd/pk-lab) | The lab tool. It makes a lab from a lab file (`doctor`, `render`, `up`, `status`, `collect`, `down`, `reset`), and it serves the simulated BMCs (`sim`). A scenario uses only this program and the inventory that it writes. |
| Lab tool packages | [`spec/`](spec), [`reach/`](reach) | The machines of a lab and their identities, the fleet file, the inventory, and the checks of the network. They know no operator. |
| Example scenario | [`scenarios/example/`](scenarios/example) | A lab with no operator: two machines and a kind cluster. `mise run lab:example` runs it. It shows how a scenario uses `pk-lab`. |
| Metal scenario | [`scenarios/metal/`](scenarios/metal) | What is only for the operator of metal: the lab file type, the manifests, the ledger, the list of the endpoints that Talos needs, and the script `lab.sh` with the operator and its rounds. |
| Simulator | [`sim/`](sim), [`sim/fleet/`](sim/fleet) | A Redfish service for each machine, with the behavior of three BMC models. |
| Machine drivers | [`machine/`](machine) | The QEMU machine or the Talos container behind a simulated BMC. |
| Conformance checks | [`bmctest/`](bmctest) | The checks that a BMC client must pass on each simulated model. |
| Workflow | [`.github/workflows/lab-e2e.yml`](.github/workflows/lab-e2e.yml) | The lab on a hosted runner. Other repositories can call it. |
| Site | [`docs/`](docs) | The documentation of the lab. |

The Go module is `github.com/platform-kit-org/lab`. The common parts (Go
packages, the docs system, the harness) come from
[kit](https://github.com/platform-kit-org/kit) at the commit in `kit.ref`.

## Before you start: what changes a machine

- **A HostClaim with `spec.os` is an install order.** The operator proposes
  to boot that machine into the Talos installer. Once a person approves, the
  install disk is repartitioned and overwritten. The lab's
  `.lab/generated/manifests/30-claims.yaml` has one such claim per machine.
- **Nothing happens to a machine before somebody approves.** The approval is
  `pk-metal approve` (the key `a` in `mise run lab:top`). To say no, remove
  `spec.os` from the claim, or hold it: `pk-metal hold default/node-1`.
- **Deleting a HostClaim removes its node and resets its machine**: the node
  is drained and leaves the cluster, Talos wipes its system disk, and the
  machine is powered off. For a machine that runs its node, that waits for an
  approval too. `kubectl delete -f .lab/generated/manifests/` does this to
  every lab machine. It is not "remove from the inventory". Adding, removing
  and replacing nodes: [Node lifecycle](https://metal.platform-kit.org/concepts/node-lifecycle/).

## The round

```sh
git clone https://github.com/platform-kit-org/lab
cd lab
mise trust            # once per clone: let mise read mise.toml
mise install
mise run lab:doctor   # checks the workstation and prints the fix for each miss
mise run lab:up
mise run lab:top      # a shows the plan of an install, y approves it
mise run lab:kubeconfig
mise run lab:down && mise run lab:reset
```

## Reference

- [Virtual lab](https://lab.platform-kit.org/reference/): what runs where
- [Lab prerequisites](https://lab.platform-kit.org/reference/prerequisites/)
- [lab.yaml](https://lab.platform-kit.org/reference/lab-yaml/): the size and the spec of the lab
- [Lab tasks](https://lab.platform-kit.org/reference/tasks/): each `mise run lab:*` task
- [The operator in the lab](https://lab.platform-kit.org/reference/operator/): the commit of metal, or your work tree
- [Simulated BMC](https://lab.platform-kit.org/reference/simulated-bmc/)
- [pk-lab](https://lab.platform-kit.org/reference/pk-lab/): the command
- [Lab network](https://lab.platform-kit.org/reference/network/), also behind a proxy
- [What runs as root](https://lab.platform-kit.org/reference/what-runs-as-root/)
- [lab-e2e workflow](https://lab.platform-kit.org/reference/lab-e2e/)
- [Lab troubleshooting](https://lab.platform-kit.org/reference/troubleshooting/)

## Tutorials

The tutorials are on the site of pk-metal.

- [Your first cluster in the lab](https://metal.platform-kit.org/learn/lab-first-cluster/)
- [Day 2 in the lab](https://metal.platform-kit.org/learn/lab-day-2/)
- [Scaling in the lab](https://metal.platform-kit.org/learn/lab-scaling/)
- [Disaster recovery in the lab](https://metal.platform-kit.org/learn/lab-disaster-recovery/)
- [Pivot in the lab](https://metal.platform-kit.org/learn/lab-pivot/)

## Work on the lab

1. Install [mise](https://mise.jdx.dev/).
2. Run `mise trust` and then `mise install` in the repository root.
3. Run `mise tasks` to see every task.

[CONTRIBUTING.md](CONTRIBUTING.md) has the rules.
