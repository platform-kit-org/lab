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
  repository, and where the operator comes from.
- [The operator in the lab](https://lab.platform-kit.org/reference/operator/):
  how to run the lab with your work tree of metal.
- [lab-e2e workflow](https://lab.platform-kit.org/reference/lab-e2e/): the
  lab on a hosted runner.
- [AGENTS.md](AGENTS.md): the commands, and the rules of this repository.

## Changes that also need metal

The lab runs the operator of
[platform-kit-org/metal](https://github.com/platform-kit-org/metal) at the
commit in `metal.ref`. metal imports the Go packages of the lab for its
tests.

- A change of the simulator that the operator must follow: merge the change
  here first. Then take the new commit of lab in metal.
- A change of the operator that the lab must follow: merge the change in
  metal first. Then change `metal.ref` here, together with the scripts or
  the render code.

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
