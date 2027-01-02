# Changelog

## [1.1.0](https://github.com/Diaszano/bearm/compare/v1.0.2...v1.1.0) (2027-01-02)

### Features

* harden safety, recovery, and CLI compatibility with macOS Finder Put Back ([#30](https://github.com/Diaszano/bearm/issues/30)) ([ee9d50e](https://github.com/Diaszano/bearm/commit/ee9d50e26874ea85f58b9809bd40fbde50c5c65e))

## [1.0.2](https://github.com/Diaszano/bearm/compare/v1.0.1...v1.0.2) (2026-12-17)

### Bug Fixes

* **deps:** bump golang.org/x/sys from 0.35.0 to 0.51.0 in the dependencies group ([#25](https://github.com/Diaszano/bearm/issues/25)) ([a3b5716](https://github.com/Diaszano/bearm/commit/a3b57169b6af5c0ce5f0585909fecd7807b45bed))

## [1.0.1](https://github.com/Diaszano/bearm/compare/v1.0.0...v1.0.1) (2026-12-17)

### Bug Fixes

* **ci:** handle non-ancestor base ref gracefully in commit verification ([7d4059e](https://github.com/Diaszano/bearm/commit/7d4059ec7f3e8b801f39bc41f4f460612a32c487))

All notable changes to Bearm are documented in this file.

The format is based on Keep a Changelog, and the project follows Semantic
Versioning.

## [Unreleased]

### Added

- Native GNU/BSD-aware `rm` compatibility mode.
- Linux FreeDesktop and macOS system-visible Trash backends.
- Atomic collision-safe metadata reservation.
- Append-only operation journal.
- List, restore, purge, doctor, and config commands.
- Secure TOML configuration and protected path patterns.
- Brazilian Portuguese translations for user and security guides.
