# lab

lab is the lab tool of [platform-kit](https://platform-kit.org/). Its program
`pk-lab` makes a small rack of machines on one workstation from one file: a
network, a kind cluster if you need one, and UEFI virtual machines under
QEMU. Each machine has a simulated management controller (BMC) that speaks
Redfish. Only the hardware is simulated: a component that installs and
operates machines through their BMCs does the same work as at a real site.

The lab tool knows no component. A scenario puts a component on the lab.
The scenario is in the repository of its component.

| Scenario | Repository | Start |
| --- | --- | --- |
| The operator of pk-metal installs Talos Linux on the machines | [platform-kit-org/metal](https://github.com/platform-kit-org/metal) | [Your first cluster in the lab](https://metal.platform-kit.org/learn/lab-first-cluster/) |
| The example: a lab with no component | This repository, [`scenarios/example/`](scenarios/example) | [Write a scenario](https://lab.platform-kit.org/start/write-a-scenario/) |

The documentation is on <https://lab.platform-kit.org/>.

## Status

Experimental. A release has packages for Debian, Ubuntu and Fedora, and archives
for Linux `amd64` and `arm64`. See [Install pk-lab](https://lab.platform-kit.org/start/install/).

- A lab proves a component on simulated hardware. It does not prove that a
  given server model works.
- One lab runs on a workstation at a time, and all machines are on one
  network.
- The code is under the Apache License 2.0. See [LICENSE](LICENSE).

## What the repository holds

| Part | Folder | What it is |
| --- | --- | --- |
| `pk-lab` | [`cmd/pk-lab/`](cmd/pk-lab), [`scripts/`](scripts) | The lab tool. It makes a lab from a lab file (`doctor`, `render`, `up`, `status`, `collect`, `down`, `reset`), and it serves the simulated BMCs (`sim`). `scripts/tool.sh` and `scripts/net.sh` are its shell part. The program has them inside. |
| Lab tool packages | [`spec/`](spec), [`reach/`](reach) | The machines of a lab and their identities, the fleet file, the inventory, and the checks of the network. |
| Example scenario | [`scenarios/example/`](scenarios/example) | A lab with no component: two machines and a kind cluster. The tasks `mise run lab:*` run it. It shows how a scenario uses `pk-lab`. |
| Simulator | [`sim/`](sim), [`sim/fleet/`](sim/fleet) | A Redfish service for each machine, with the behavior of three BMC models. |
| Machine drivers | [`machine/`](machine) | The QEMU machine or the Talos container behind a simulated BMC. |
| Conformance checks | [`bmctest/`](bmctest) | The checks that a BMC client must pass on each simulated model. |
| Workflow | [`.github/workflows/lab-e2e.yml`](.github/workflows/lab-e2e.yml) | The example scenario on a hosted runner, for each pull request. |
| Site | [`docs/`](docs) | The documentation of the lab tool. |

The Go module is `github.com/platform-kit-org/lab`. A repository with a
scenario builds `pk-lab` from this module at the commit in its `go.mod`. The
common parts (Go packages, the docs system, the harness) come from
[kit](https://github.com/platform-kit-org/kit) at the commit in `kit.ref`.

## The round

The example scenario has two machines and a kind cluster, and no component.

```sh
git clone https://github.com/platform-kit-org/lab
cd lab
mise trust            # once per clone: let mise read mise.toml
mise install
mise run lab:doctor   # checks the workstation and prints the fix for each miss
mise run lab:up       # the network, the kind cluster, the machines and their BMCs
mise run lab:status
cat .lab/generated/inventory.yaml   # what the lab has: addresses, BMCs, kubeconfig
mise run lab:down && mise run lab:reset
```

All machines are off after `lab:up`. A BMC client gives them power.
`mise run lab:example` runs the same lab as a test: it starts one machine
through its BMC and reads its console.

## Reference

- [Overview](https://lab.platform-kit.org/start/overview/): what the lab tool is
- [Write a scenario](https://lab.platform-kit.org/start/write-a-scenario/): the contract between the lab tool and a scenario
- [What runs where](https://lab.platform-kit.org/reference/)
- [Lab prerequisites](https://lab.platform-kit.org/reference/prerequisites/)
- [pk-lab](https://lab.platform-kit.org/reference/pk-lab/): the commands, the lab file and the inventory
- [Simulated BMC](https://lab.platform-kit.org/reference/simulated-bmc/)
- [Lab network](https://lab.platform-kit.org/reference/network/), also behind a proxy
- [What runs as root](https://lab.platform-kit.org/reference/what-runs-as-root/)
- [Troubleshooting](https://lab.platform-kit.org/reference/troubleshooting/)

## Work on the lab

1. Install [mise](https://mise.jdx.dev/).
2. Run `mise trust` and then `mise install` in the repository root.
3. Run `mise tasks` to see every task.

[CONTRIBUTING.md](CONTRIBUTING.md) has the rules.
