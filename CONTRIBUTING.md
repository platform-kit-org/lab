# Contributing to lab

Read the [project status](README.md#status) first, and open an issue before
you start a large change. The code is under the Apache License 2.0
([LICENSE](LICENSE)). A contribution is under the same license.

## Set up

1. Install [mise](https://mise.jdx.dev/).
2. Run `mise trust` and then `mise install` in the repository root.
3. Run `mise tasks` to see every task.

Development happens on the `main` branch. Start your branch from it.

## Where the rules are

- [Overview](https://lab.platform-kit.org/start/overview/): the parts of the
  repository, and who uses the lab tool.
- [Write a scenario](https://lab.platform-kit.org/start/write-a-scenario/):
  the contract between the lab tool and a scenario.
- [AGENTS.md](AGENTS.md): the commands, and the rules of this repository.

## Changes that a scenario must follow

A scenario is in the repository of its component, for example
[platform-kit-org/metal](https://github.com/platform-kit-org/metal). That
repository builds `pk-lab` from the commit of this module in its `go.mod`,
and it imports the simulator and the conformance checks for its tests. This
repository imports no package of a component.

- Merge the change here first. Then take the new commit in the repository of
  the component (`mise run lab:update <commit>` there).
- The workflow `lab-e2e` of this repository runs the lab tool with the
  example scenario only. For a change that can break a scenario, open a
  pull request in the repository of the component that takes the commit of
  your branch, before the merge here. Its rounds are the proof.
- A change of the lab file, of the inventory, of a command of `pk-lab` or of
  a file in the lab directory is a change of the contract. Say so in the
  pull request, and use `!` in the commit type.

<!-- kit:begin commits -->
## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/):
`type(scope): subject`.

- Types in use: `feat`, `fix`, `docs`, `test`, `ci`, `chore`, `build`,
  `refactor`, `perf`.
- The scope is the part you changed, for example a package, a command or
  `site` (for the documentation site).
- Write the subject in the imperative, in lower case, without a full stop.
- Write the body as short bullets that say what changed and why.
- Make one logical change in each commit. Include its tests and its generated
  files.
- A number of a pull request or an issue of another repository has the
  repository before it: `platform-kit-org/metal#44`.

A pull request merges with a merge commit, so each commit stays in the
history.
<!-- kit:end commits -->

## Before you open a pull request

Run `mise run test`, `mise run lint` and, for a change to a page,
`mise run docs:check`.

## Security

Do not open a public issue for a vulnerability. Read [SECURITY.md](SECURITY.md).
