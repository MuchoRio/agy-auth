# Architecture decision records

ADRs capture decisions that outlive a single change: architecture, security, public behavior, or a durable process. They explain **why**, not just what.

## When to add one

- The decision changes a baseline architecture or dependency direction.
- The decision changes credential handling, storage, public CLI behavior, CI, or release.
- A future maintainer would otherwise ask "why is it done this way?"
- An execution plan reveals a decision worth preserving.

Do not rewrite accepted ADRs. Add a new ADR and mark the old one superseded.

## Naming

```text
NNNN-short-title.md
```

Use the next number. Statuses: `Proposed`, `Accepted`, `Superseded`, `Deprecated`.

## Index

| ADR | Status | Decision |
|---|---|---|
| [0001](0001-repository-harness.md) | Accepted | Adopt a repository harness with mechanical guardrails, without loop engineering |
| [0002](0002-antigravity-desktop-support.md) | Accepted | Support Antigravity Desktop profiles alongside CLI with default dual-target switching and --relaunch |
| [0003](0003-vault-and-desktop-integrity-hardening.md) | Accepted | Harden vault key loading, encrypt Desktop snapshots at rest, and enforce safe executable-only process discovery |
| [0004](0004-antigravity-ide-hub-and-user-scope-sync.md) | Accepted | Support Antigravity IDE, user scope synchronization, and background hub daemon termination |
| [0005](0005-per-account-installation-id.md) | Accepted | Keep a CLI installation id per account next to its stored snapshot |
| [0006](0006-per-account-desktop-updater-id.md) | Accepted | Keep a Desktop updater id per account inside its stored profile |
| [0007](0007-gcp-paygo-accounts.md) | Accepted | Support Google Cloud Project (Pay As You Go) accounts alongside consumer accounts |
| [0008](0008-macos-keyring-selection.md) | Accepted | Detect the unified macOS Keychain item with an explicit override |

## Template

Use [_template.md](_template.md).

## Related

- [Engineering guides](../engineering/README.md)
- [Execution plans](../exec-plans/README.md)
- [Harness](../harness.md)
