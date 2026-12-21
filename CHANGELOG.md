# Changelog

All notable changes to this project are documented here.

## [Unreleased]

## [0.6.2] - 2026-12-21

### Fixed

- Integrated upstream `fikrilal/agy-auth` `v0.5.4` improvements while preserving all fork Desktop/IDE, vault, and `rotate` capabilities:
  - Fixed quota lookups returning `forbidden` (HTTP 403) on Free-tier consumer accounts by using the resolved `cloudaicompanionProject` returned by `loadCodeAssist` (such as `aicode-consumers`) for `retrieveUserQuotaSummary` and `retrieveUserQuota`.
  - Added unified OAuth credential (`"unified": true`) preservation (`TokenFile.NativeCredential`) and isolated native quota lookups via `agy usage --json` in a private temporary home with environment isolation, identity verification, bounded timeouts, and automatic cleanup.
  - Added lazy macOS Keychain slot detection (`antigravity-unified` when present, with `AGY_AUTH_UNIFIED=1|0` override and one-shot probe caching) and unified `Storage.KeyringAccount()` reporting across `path`, `status`, and keyring operations, plus `keyring.ErrNotFound` mapping in `readKeyring()`.
  - Preferred the live active credential across `list`, `usage`, `usage --all`, `rotate`, and `--live`, preserved stale `FullCache` fallback on `FetchFull` errors, added context cancellation for `--live` background refreshes, and surfaced actionable `AGY_AUTH_AGY_PATH` hints on `usage.ErrUnavailable`.

## [0.6.1] - 2026-12-08

### Fixed

- Disambiguated Antigravity Desktop (`Antigravity.app` 2.x Electron Hub) from `Antigravity IDE.app` (VS Code fork with `User/globalStorage/state.vscdb`) in `DefaultConfigDir()` and `DefaultBinaryPath()`, preventing stale `Antigravity IDE` Chromium artifacts from shadowing `Antigravity`.
- Scoped macOS `.app` process detection (`parseDarwinProcesses` and `matchDesktopProcessLine`) to the configured app bundle so lifecycle operations on `Antigravity.app` never terminate `Antigravity IDE.app` (or vice versa).
- Added support for Antigravity `2.14.0+` `jetski.onboarding.lastLoginUsername` and `jetski.onboarding.lastLoginIsGcpTos` keys alongside `agy.onboarding.*` in `LastLoginEmail`, `DetectAccountEmail`, and `SyncAppStorage`.

## [0.6.0] - 2026-12-06

### Added

- Integrated upstream `fikrilal/agy-auth` `v0.5.1`-`v0.5.3` unified CLI and Antigravity Desktop 2.x switching:
  - Mirrored active credentials to Desktop's standalone fallback token (`~/.gemini/jetski-standalone-oauth-token`, configurable via `AGY_AUTH_DESKTOP_TOKEN_FILE`) during unified switches and cleaned it up on `remove --logout`.
  - Synchronized Desktop `DataDir` (`~/.gemini/antigravity/installation_id`, `AGY_DESKTOP_DATA_DIR`), cleared stale `credential-user-scope`, and updated `app_storage.json` onboarding metadata (`agy.onboarding.lastLoginUsername` and `agy.onboarding.lastLoginIsGcpTos`) when switching or logging into accounts without a Desktop profile snapshot.
  - Added `--relaunch` and `--close-desktop` flags to `agy-auth login`, forwarded `--target`, `--relaunch`, and `--close-desktop` in `agy-auth switch --live`, and exposed Desktop paths and last-login email in `path` and `status`.
  - Added `AGY_AUTH_AGY_PATH` override and automatic unwrapping of `#!` wrapper scripts (e.g., Homebrew Cask wrappers), symlinks, and Windows `.cmd`/`.bat` shims during OAuth client discovery.
- Extended cross-platform Desktop process lifecycle with main-ahead-of-child ordering (`language_server` + helpers), macOS `.app` LaunchServices relaunch (`open -a`), and Windows `Antigravity.exe` / `Antigravity IDE.exe` detection.

### Fixed

- Deduplicated accounts in `Store.Upsert` and `Registry.Match` using unique email + scope fallback when `agy` rotates a refresh token without `id_token` (preserving distinct Google subjects and Consumer/GCP scopes).
- Propagated `oauth.ErrClientDiscovery` through `usage` token refresh errors (`%w`) so `agy-auth usage` surfaces actionable `AGY_AUTH_AGY_PATH` hints.
- Fixed Windows anonymous pipe readiness polling in `internal/cli/poll_windows.go` via `PeekNamedPipe` so `readKeyEvents` exits promptly when stopped instead of blocking on empty pipes.
- Fixed `InstallationOwner` and `desktopUUIDOwner` on Windows so non-directory blocker files fail explicitly instead of being masked by `os.ErrNotExist`.
- Preserved large integers in `SyncAppStorage` via `json.NewDecoder.UseNumber()` and guarded Unix-only `0600` mode assertions in cross-platform tests.

## [0.5.1] - 2026-11-14

### Changed

- Unified CLI settings path resolution behind `Storage.SettingsFile()` (`AGY_AUTH_AGY_SETTINGS_FILE` with fallback to `AGY_CLI_SETTINGS_FILE`) as single source of truth across status warnings, switch checks, and GCP settings synchronization.
- Optimized OAuth binary discovery (`internal/oauth`) with 4 MiB chunked scanning and targeted early exit once required Consumer/GCP client credentials are located.
- Switched `WithGCPOptions` and `SyncSettings` JSON decoding to `json.NewDecoder.UseNumber()` to preserve large numeric fields inside unknown `settings.json` / `TokenFile.Extra` properties without float64 precision loss.

### Fixed

- Added explicit `--target=desktop` guardrail in `agy-auth add` rejecting `--gcp`, `--project`, and `--region` flags so desktop-only adds cannot mutate CLI `settings.json`.
- Enforced strict `--auth-method` validation (`consumer` or `gcp`) across `login` and `add` flows.
- Hardened cross-platform test reliability with `runtime.GOOS == "windows"` permission guards and expanded fork regression tests across `internal/agy`, `internal/backup`, `internal/oauth`, `internal/registry`, `internal/usage`, and `internal/cli`.

## [0.5.0] - 2026-11-14

### Added

- Integrated upstream `fikrilal/agy-auth` `v0.5.0` Google Cloud Project (Pay As You Go, `auth_method: "gcp"`) account support across `agy-auth login`, `add`, and `import` via `--gcp`, `--project <id>`, and `--region <global|us|eu>` (plus interactive TTY prompts on `login --gcp`).
- Coexisting personal (`consumer`) and per-project (`gcp`) profiles for the same Google identity (`:gcp:<project_id>`), with GCP project/region metadata shown in `list`, `current`, `status`, and query matching by project ID.
- Automatic `~/.gemini/antigravity-cli/settings.json` synchronization for active GCP projects (`gcp.project` and `gcp.location`) while preserving existing settings and clearing the `gcp` block when switching CLI accounts to `consumer` or logging out.
- GCP OAuth scope selection, strict GCP client discovery from `agy` (or `AGY_AUTH_GCP_CLIENT_ID` / `AGY_AUTH_GCP_CLIENT_SECRET`), `id_token_email` fallback, and project-scoped Code Assist quota queries.

### Fixed

- Preserved all existing fork capabilities alongside PayGo support: Antigravity IDE/Desktop 2.0 integration, `credential-user-scope` sync, AES-256-GCM snapshot encryption, `cmd_rotate`, per-account CLI `installation_id` (ADR-0005), Desktop `.updaterId` (ADR-0006), and `OnTokenRefresh` persistence hooks.

## [0.4.2] - 2026-11-09

### Added

- Merged and integrated upstream `fikrilal/agy-auth` v0.4.0 and v0.4.1 feature set:
  - Per-account CLI `installation_id` snapshot & restore to preserve UUID continuity across account swaps (ADR-0005).
  - Per-account Antigravity Desktop `.updaterId` preservation inside stored profile directories (ADR-0006).
  - `agy-auth list --all`: Show all quota groups across all stored accounts directly from the list command.
  - Interactive quota groups tip when viewing limiting groups in terminal TTY.
  - Centralized terminal loading spinner (`startSpinner`) during network quota fetching.
  - Cyan table headers and horizontal table dividers for enhanced terminal contrast and readability.
  - Bold yellow active account marker (`*`) and human-readable relative reset timestamps (`15:04 (2h 15m)`, `Mon 15:04 (2d 5h)`).
  - Polished switch and rotate summary outputs with clear status checkmarks, bullet points, and friendly notices.

### Fixed

- Prevented interactive TUI key reader from leaking stdin goroutines on exit via `unix.Poll` and `windows.WaitForSingleObject` with cancellation lifecycle, resolving terminal hangs on subsequent input prompts (`Update now? [y/N]`).
- Preserved all enterprise security hardening: AES-256-GCM desktop encryption at rest, permission checks, mutex locking, Antigravity IDE Hub daemon termination, and user-scope sync.

## [0.3.2] - 2026-11-05

### Added

- Antigravity 2.0 / IDE (`Antigravity IDE.app`) support: auto-discovery for configuration directory, app executable, and process tracking.
- `credential-user-scope` synchronization (`"u" + sha256(sub)[:16]`) across `switch`, `add`, `login`, and `import --activate` to maintain IDE model entitlement parity.
- Cross-account desktop capture guard: prevents capturing or swapping desktop state when `credential-user-scope` mismatches the target account subject.
- Background `agy --hub` daemon termination on switch (`--relaunch` or `--close-desktop`) to ensure clean reload of credentials and user scope.
- CLI settings inspection: `agy-auth status` and `agy-auth switch` now detect and warn if `~/.gemini/antigravity-cli/settings.json` has a pinned `"model"` override.
- Mutex-guarded, early-exit OAuth client discovery with 4 MB buffer scanning.
- In-memory usage token refresh persistence callback to avoid redundant OAuth refreshes.
- Atomic write helpers consolidated across packages into `backup.WriteFileAtomic`.
- `internal/cli` inclusion in AST `file-permissions` lint checks.
- Recursive nested encrypted data verification in `hasExistingEncryptedData` for desktop profiles.

### Fixed

- Prevented stale OS Keychain entries from shadowing the file fallback when writeKeyring/deleteKeyring fail.
- Fixed `Store.HasDesktopProfile` to require non-empty profile directories.
- Added serialized `Store.Update` read-modify-write helper.
- Pointed default release download URL to `MuchoRio/agy-auth`.
- Improved TUI error message formatting during live switch.

## [0.3.1] - 2026-11-04

### Fixed

- Prevented `SnapshotVault` from generating a new random `encryption.key` when encrypted snapshots or active backups already exist on disk, and added stale-lock (`>10s`) recovery for `encryption.key.lock`.
- Replaced `pgrep -f antigravity` process fallback with exact executable matching (`ps -axo pid=,args=` on macOS/BSD and `tasklist`/`taskkill` on Windows), ignoring `os.Getpid()` and Electron `--type=` helpers.
- Encrypted Antigravity Desktop snapshots and backups at rest with AES-256-GCM via `SnapshotVault`, included `Cookies-wal` and `Cookies-shm`, cleaned stale companion files on restore, and made directory swaps atomic with automatic rollback.
- Guarded `agy-auth add` against capturing Desktop profiles while Antigravity Desktop is running or when `app_storage.json` email mismatches the CLI credential, and synced outgoing Desktop profiles before switching.
- Preserved `HasCli` and `HasDesktop` across `Store.Upsert`, `AccountFromRaw`, and `import --purge`, preserved unknown JSON fields on `TokenFile`/`Token`, and added `.registry.lock` concurrency protection.
- Expanded `internal/harness/lint` AST checks (`output-boundary`, `atomic-writes`, `file-permissions`) across `internal/desktop`, `internal/backup`, `internal/usage`, and `internal/cli`.

## [0.3.0] - 2026-10-25

### Added

- Antigravity Desktop app support: multi-account profile switching for Electron config (`~/.config/Antigravity/`), session snapshot/restore (`Cookies`, `Local Storage`, `app_storage.json`, `Preferences`), safe process termination, and background relaunch.
- `--target=all|cli|desktop` flag for `agy-auth switch`, `rotate`, and `add` to target the CLI credential, Desktop profile, or both (default `all`).
- `--relaunch` flag to gracefully terminate and restart Antigravity Desktop after account switching.
- `--close-desktop` flag to safely close Antigravity Desktop before switching without reopening.
- Standalone `agy-auth rotate` command: automatically query 5-hour quota across stored accounts, check active account exhaustion, and switch to the healthiest account with remaining quota.
- `--force` flag on `rotate` to rotate even when the current active account still has remaining quota.
- Shared `switchAccount` execution logic unifying CLI credential swapping and Desktop profile management across `switch` and `rotate`.
- Interactive account selection cursor prefix (`>`) and colored highlight styling.
- Bundled `assets/` in npm package distribution for self-contained documentation rendering.

### Changed

- Documentation and user guides updated for unified CLI + Desktop switching and the `rotate` command.

## [0.2.0] - 2026-10-23

### Added

- Cached npm update checks after human-readable account commands, with an interactive `Update now?` prompt, npm/standalone updater paths, `agy-auth version --check`, and `AGY_AUTH_NO_UPDATE_CHECK=1` opt-out.
- Repository harness with custom Go AST lints, secret scanning, credential/registry contract fixtures, doctor, git hooks, and `fast`/`full`/`ci` verification profiles.
- Documentation index, engineering guides, execution-plan scaffold, and ADR process.
- Timestamped backups for the live credential and registry, keeping the newest 5 of each with `0600`/`0700` permissions.
- AES-256-GCM encryption for account snapshots and active-credential backups, with legacy plaintext migration and a separate `encryption.key`.
- Registry schema version 2 with ordered migrations, `config.snapshot_encryption`, and rejection of newer schema versions.
- `agy-auth clean [--dry-run]` to prune managed backups and orphan snapshots.
- Per-file import/export reports with `imported`/`updated`/`skipped` outcomes and a summary.
- `agy-auth import --purge` to rebuild `registry.json` from stored snapshots, carrying aliases and active/previous where possible.
- Shared active-first/email ordering and `01`-style row numbers across list, pickers, numeric queries, and JSON list output.
- Width-aware tables that truncate account names and drop lower-priority columns; same-email accounts are grouped under a header with indented, numbered children.
- Live views for `list`, `switch`, and `remove`: 1 Hz repaint, configurable background refresh, viewport paging, status/action lines, switch-on-Enter, and checkbox removal.
- Live input now handles arrows/SS3/CSI-u, modified keys, lone-Esc timeout, and `0-9` row jump type-ahead; frames repaint incrementally and reflow on resize.
- Plan and shared 5-hour/weekly quota columns in `list` and the live views, backed by the Antigravity Code Assist quota API with a 60-second cache (or the live interval) and stale-value fallback.
- `list --no-usage` to skip quota lookups.
- `switch --live` auto-switch now prefers fresh named quota groups (Gemini, Claude/GPT, and tier-specific groups), falling back to the shared summary/model detail only when groups are unavailable; stale data is ignored.
- List rows now include a `GROUP` column naming the limiting quota group; window JSON values may include `group`.
- Account tables now show quota reset times instead of expiry/auth-method/last-used columns; `usage --all` separates account blocks with a blank line.
- The `switch` picker now uses the same quota-enriched table as `list`, including plan, group, and reset columns.
- List JSON rows now include `plan`, `usage`, and `usage_error`.
- `agy-auth usage [<query>]` for Antigravity quota groups: Gemini Models, Claude and GPT models, and tier-specific groups such as Ultra.
- `agy-auth usage --all` to compare the same group rows across every stored account.
- A cached full quota fetch for live views, sharing the configured live interval.
- `agy-auth config live [--interval <seconds>]` with a 5–3600 second live refresh cadence stored in `registry.json`; `import --purge` preserves it.

### Changed

- CI and release now run the canonical `harness verify --profile ci` gate.
- Commit messages use Conventional Commits and reject bot co-author trailers.
- CLI help is generated from a single command specification.
- Usage errors print `error:`, `Usage:`, and a `hint:` and exit `2`.
- `--json` responses are versioned envelopes with `schema_version`, `command`, and `data` or `error`; warnings stay on stderr.
- Operation errors use stable codes and hints; raw Go errors and internal paths are no longer shown.
- Ambiguous query errors include candidate accounts.
- `switch --json` and `remove --json` reject interactive selection without a query or selector.
- Query resolution now prefers row number, exact account ID, exact alias, exact email, ID prefix, then substring.
- Ambiguous switches open a candidate picker in a terminal; non-interactive and JSON calls return `ambiguous_query` with candidates.
- Added `switch -` to return to the previously active account; `registry.json` now records `previous`.
- Ambiguous `alias`, `remove`, and `export` selectors now use the same candidate picker as `switch`.
- `remove` resolves and deduplicates all selectors before deleting; snapshot deletion failures return `state_uncertain` without saving registry changes.
- Alias messages distinguish set, already set, updated, and cleared.
- Credential and registry writes are write-if-changed and re-harden permissions.
- Expired access tokens are refreshed in memory for quota lookups through the discovered Antigravity OAuth client; snapshots are not rewritten.
- The live refresh interval and live usage-cache TTL are configurable instead of fixed at 60 seconds.
- `login --via-agy` now runs in an isolated temporary home and imports the credential only after successful sign-in; cancel/failure leaves the active account untouched.

## [0.1.0] - 2026-10-20

### Added

- Multi-account snapshots for Antigravity CLI (`agy`).
- `list`, `add`, `login`, `switch`, `remove`, `alias`, `current`, `status`, `import`, `export`, `path`.
- Interactive account picker and row/alias/email/ID queries.
- Google OAuth PKCE login with runtime discovery of the Antigravity client from the installed `agy` binary; `--via-agy` fallback.
- Keyring + file-mirror storage with atomic `0600` writes.
- JSON output for machine-readable commands.
- npm distribution with prebuilt Linux, macOS, and Windows binaries for x64 and arm64.
- GitHub Actions CI and release workflows.

[0.3.2]: https://github.com/MuchoRio/agy-auth/releases/tag/v0.3.2
[0.3.1]: https://github.com/MuchoRio/agy-auth/releases/tag/v0.3.1
[0.3.0]: https://github.com/fikrilal/agy-auth/releases/tag/v0.3.0
[0.2.0]: https://github.com/fikrilal/agy-auth/releases/tag/v0.2.0
[0.1.0]: https://github.com/fikrilal/agy-auth/releases/tag/v0.1.0
