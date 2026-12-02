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
| `go test ./spec -update` | After a change to the render code or to `spec/testdata/lab.yaml`. It writes the golden files in `spec/testdata/golden` again. Read the diff. |
| `mise run lint` | Before each commit: the common files, golangci-lint, shellcheck, govulncheck. |
| `mise run build` | Before `mise run sim:demo`. It builds `bin/pk-lab`. The tasks `lab:*` build it by themselves. |
| `mise run lab:render` | After a change to `spec/`, `scenarios/example/lab.yaml` or `scripts/tool.sh`. It writes `.lab/generated` and starts nothing. |
| `mise run lab:example` | After a change to `cmd/pk-lab`, `scripts/tool.sh`, `scripts/net.sh` or `scenarios/example`. It runs the lab tool from start to stop: it needs QEMU, Docker and root for the network. The workflow `lab-e2e` runs it too. |
| `mise run sim:demo` | After a change to the simulator or to `pk-lab sim`. |
| `mise run docs:check` | After a change to a page. It also runs `docs:lint`. |

The lab itself (`mise run lab:up`, `mise run lab:example`) needs Docker, QEMU
and root for the network. If the workstation has none of these, push the
branch and open a pull request: the workflow `lab-e2e` runs the example
scenario on a hosted runner.

## Rules of this repository

Add a row for each defect that a review finds, with the check that now
catches it.

| Rule | What went wrong without it | The check |
| --- | --- | --- |
| BMC behavior lives in the simulator (`sim`) and in the conformance checks (`bmctest`), for each fixture. Model a vendor quirk only from a record of real hardware. | A client works on the simulator only. | `bmctest.Run` and `bmctest.RunTree` in `sim/sim_test.go`. The Redfish client of metal runs them too. |
| The lab imports no Go package of a component, and it has no scenario of a component. A scenario with a component is in the repository of the component, which takes this module at a commit in its `go.mod`. | Each module needs the other at a commit. Then one change needs pull requests in a circle. | `go build ./...`: `go.mod` has no line for a component. |
| The lab tool does not know a scenario. A package outside `scenarios/` imports no package below it. No file of the lab tool has a word of one component: a manifest, a Talos value, a command of pk-metal. | The tool cannot run a scenario of a different component. | `TestTheToolImportsNoScenario` (`go test .`). |
| A scenario uses the lab tool only through the program `pk-lab` and the files of the lab directory (`generated/inventory.yaml`). The shell part of the lab tool (`scripts/tool.sh`, `scripts/net.sh`, `scripts/distro.sh`) is inside the program. A new file of the shell part gets a name in `scripts/embed.go`. | A scenario of a different repository has no `scripts/` folder of the lab. It has only the program. | `TestAScenarioRunsNoScriptOfTheTool` (`go test .`), and the workflow `lab-e2e`. |
| All state of one lab is in its lab directory (`--dir`, `PK_LAB_DIR`). A path in a rendered file comes from the lab directory, not from the folder where the command runs. | Two labs with two directories used the same disks. | `TestRenderWritesTheLabDirectory` (`go test ./cmd/pk-lab`). |
| The lab file, the inventory, the commands of `pk-lab` and the files of the lab directory are the contract with the scenarios of other repositories. A change of them has `!` in its commit type, and the page `start/write-a-scenario` and the page `reference/pk-lab` say the new contract. | A scenario of a different repository fails when it takes the next commit, and nobody knows why. | The rounds of the scenario in its repository, with the commit of the branch. |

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
| `mise run lint:actions` | After a change to `.github/`. It runs actionlint and zizmor. |
| `mise run pr:check -- --title '<title>' --body-file <file>` | Before you open a pull request. It checks the title and the text against the rules in `CONTRIBUTING.md`. |
| `mise run release:snapshot` | After a change to `.goreleaser.yaml`, `packaging.yaml` or the caller of the release workflow. It writes all files of a release into `dist/`, with no signature and no upload. |

A release starts with the skill `release` (`.claude/skills/release`). An
agent writes the notes and starts the workflow. A person merges the notes and
approves the publication.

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
