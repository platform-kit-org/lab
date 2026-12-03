# Security policy

## Report a vulnerability

Do not open a public issue, discussion or pull request for a vulnerability.

Use GitHub private vulnerability reporting for this repository:

1. Open <https://github.com/platform-kit-org/lab/security/advisories/new>.
   You can also go to the **Security** tab and select **Report a vulnerability**.
2. Describe the problem, the affected commit, and the steps to reproduce it.
3. Say what an attacker needs.

Only the maintainers can read the report. The discussion and the fix stay
private until an advisory is published.

Do not include real addresses, passwords, serial numbers or other site data.
Use example values.

## What to expect

This project is experimental and has no guaranteed response time. The
maintainers answer in the private report.

## Supported versions

Before v1.0.0, only the newest release gets fixes. A fix goes to the `main`
branch and comes in a new patch release. The notes of that release have a
Security section.

## Verify a release

Each release has checksums with an OpenPGP signature by the release subkey of
the platform-kit key, the SLSA provenance and SBOM attestations. The page
[Verify a release](https://platform-kit.org/docs/use/verify-a-release/) gives
the commands. The .deb and .rpm packages of pk-lab on platform-kit.org have
signatures by the package subkey of the same key.

Get the key from <https://platform-kit.org/packages/platform-kit.asc>. The
fingerprint of its primary key must be:

```text
3CB92C5CCBC97B6B6A2613D409723B587AF9A7E8
```
