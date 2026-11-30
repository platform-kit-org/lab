# Notes for coding agents

Read [CONTRIBUTING.md](CONTRIBUTING.md) and the page
[Overview](docs/src/content/docs/start/overview.mdx) first. This file adds
the rules that a change most often breaks without a failing test.

## Commands

The Go module is at the repository root. Run tasks from there.
`mise tasks` lists all tasks.

| Task | When |
| --- | --- |
| `mise run test` | Each change to Go code. |
| `go test -run <Name> ./<pkg>/` | While you work on one test. |
| `go test ./scenarios/metal -update`, `go test ./spec -update` | After a change to `lab.yaml` or to the render code. It writes the golden files in `testdata` of the package again. Read the diff. |
| `mise run lint` | Before each commit: the common files, golangci-lint, shellcheck, govulncheck. |
| `mise run build` | Before `mise run lab:render` or `mise run sim:demo`. It builds `bin/pk-lab`, and `bin/pk-metal` from the metal tree. |
| `mise run lab:render` | After a change to `lab.yaml`, `spec/`, `scenarios/metal/` or `scripts/tool.sh`. It writes `.lab/generated` and starts nothing. |
| `mise run lab:example` | After a change to `cmd/pk-lab`, `scripts/tool.sh`, `scripts/net.sh` or `scenarios/example`. It runs the lab tool with no operator: it needs QEMU, Docker and root for the network. The job `tool` of the workflow `lab-e2e` runs it too. |
| `mise run sim:demo` | After a change to the simulator or to `pk-lab sim`. |
| `mise run docs:check` | After a change to a page. It also runs `docs:lint`. |

The lab itself (`mise run lab:up`) needs Docker, QEMU and root for the
network. If the workstation has none of these, push the branch: the workflow
`lab-e2e` runs the lab on a hosted runner.

## Rules of this repository

Add a row for each defect that a review finds, with the check that now
catches it.

| Rule | What went wrong without it | The check |
| --- | --- | --- |
| BMC behavior lives in the simulator (`sim`) and in the conformance checks (`bmctest`), for each fixture. Model a vendor quirk only from a record of real hardware. | A client works on the simulator only. | `bmctest.Run` and `bmctest.RunTree` in `sim/sim_test.go`. The Redfish client of metal runs them too. |
| The lab imports no Go package of metal. It uses metal as a tree at the commit in `metal.ref` (`scripts/metal.sh`). | Each module needs the other at a commit, because metal imports the simulator for its tests. Then one change needs pull requests in a circle. | `go build ./...`: `go.mod` has no line for metal. |
| A script uses the metal tree only through `scripts/metal.sh dir`, and runs Go there with `go -C <tree>`. | A fixed path works only on one workstation. A `cd` into the tree makes mise refuse its `mise.toml`. | `mise run build` and `mise run lab:render` in CI. |
| The files that the render of the metal scenario writes (`scenarios/metal`) are valid for the metal commit in `metal.ref`. Change `metal.ref` and the render code together when an API type of metal changes. | The operator refuses the manifests of the lab. | The workflow `lab-e2e`. |
| The lab tool does not know a scenario. A package outside `scenarios/` imports no package below it. What is only for the operator of metal (a manifest, a Talos value, a word of pk-metal) goes into `scenarios/metal`. For shell code, that is `scenarios/metal/lab.sh`, not `scripts/tool.sh`. | The tool cannot run a scenario of a different component. | `TestTheToolImportsNoScenario` (`go test .`). |
| A scenario uses the lab tool only through the program `pk-lab` and the files of the lab directory (`generated/inventory.yaml`). The shell part of the lab tool (`scripts/tool.sh`, `scripts/net.sh`, `scripts/distro.sh`) is inside the program. A new file of the shell part gets a name in `scripts/embed.go`. | A scenario of a different repository has no `scripts/` folder of the lab. It has only the program. | `TestAScenarioRunsNoScriptOfTheTool` (`go test .`), and the job `tool` of the workflow `lab-e2e`. |
| All state of one lab is in its lab directory (`--dir`, `PK_LAB_DIR`). A path in a rendered file comes from the lab directory, not from the folder where the command runs. | Two labs with two directories used the same disks. | `TestRenderWritesTheLabDirectory` (`go test ./cmd/pk-lab`). |

<!-- kit:begin agents -->
## The common files

Some files of this repository come from
[platform-kit-org/kit](https://github.com/platform-kit-org/kit): the agent
hooks, the lint settings, the common tasks and this section.
`.claude/kit-files` lists them. Do not change them here: the hook in
`.claude/settings.json` refuses such an edit, and `mise run kit:check` fails
in CI. Change the file in kit (`harness/`). Then run
`mise run kit:update <commit>` here.

| Task | When |
| --- | --- |
| `mise run kit:check` | Before each commit. It checks the common files and the structure of the repository. |
| `mise run kit:sync` | After a change of `kit.ref`. It copies the common files again. |
| `mise run kit:update <commit>` | To take a newer commit of kit. It changes `kit.ref`, `go.mod`, the docs package and the workflows together. |

Each repository has the same structure. A Go module is at the repository
root. A documentation site is in `docs/`. Each other part has one folder at
the root.

## How to prove a fix

1. Write the test first. It must fail on the code without the fix, for the
   reason that the fix removes. Revert the fix once, run the test, and see it
   fail; then restore the fix.
2. A test that passes either way proves nothing. A check that waits for a
   later read-back can hide an error of an earlier step.

## Writing

- Pages and commit bodies use ASD-STE100 rules: short sentences, one
  instruction for each step, the words of the STE style of the docs system.
  Vale checks the pages (`mise run docs:lint`); an error fails CI.
- Commits: Conventional Commits, one logical change for each commit, a body
  of short bullets that says what was wrong and what changed.
- A commit message has no temporary or local context: no link to a chat, a
  session or a work folder.
<!-- kit:end agents -->
