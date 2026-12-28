# Changelog

## [0.3.15](https://github.com/minekube/vialite/compare/v0.3.14...v0.3.15) (2026-12-28)


### Bug Fixes

* **deps:** bump ViaProxy to v3.5.1 (ViaVersion 5.13.2, MC 26.4.1/779) ([#73](https://github.com/minekube/vialite/issues/73)) ([ea98959](https://github.com/minekube/vialite/commit/ea9895917f97eaeb965353aed929076fa4b9fe2c))

## [0.3.14](https://github.com/minekube/vialite/compare/v0.3.13...v0.3.14) (2026-12-20)


### Bug Fixes

* **go:** bound dynamic backend runtimes (cap + per-child memory flags) ([#71](https://github.com/minekube/vialite/issues/71)) ([0aad0f7](https://github.com/minekube/vialite/commit/0aad0f7b0ea6a20dcf219cea13e2490bf30acf4b))

## [0.3.13](https://github.com/minekube/vialite/compare/v0.3.12...v0.3.13) (2026-12-13)


### Bug Fixes

* **deps:** bump ViaProxy to v3.5.0 (ViaVersion 5.13.0, MC 26.4/778) and re-derive the overlay ([#66](https://github.com/minekube/vialite/issues/66)) ([83b3d3f](https://github.com/minekube/vialite/commit/83b3d3ffb42b0b9f708e1bc647bc562864744bf6))

## [0.3.12](https://github.com/minekube/vialite/compare/v0.3.11...v0.3.12) (2026-11-04)


### Bug Fixes

* **build:** build the arm64 native image for 64 KiB pages ([#64](https://github.com/minekube/vialite/issues/64)) ([a14e5b3](https://github.com/minekube/vialite/commit/a14e5b3383b28d9e562f35cc9bb5ed32ccce8909))

## [0.3.11](https://github.com/minekube/vialite/compare/v0.3.10...v0.3.11) (2026-10-21)


### Bug Fixes

* **overlay:** confine autoRead save/restore to the channel's event loop ([#62](https://github.com/minekube/vialite/issues/62)) ([dd1ff21](https://github.com/minekube/vialite/commit/dd1ff21c129c99bae84707e20fda8615e26163ba))

## [0.3.10](https://github.com/minekube/vialite/compare/v0.3.9...v0.3.10) (2026-10-21)


### Bug Fixes

* **bridge:** bound the CONFIGURATION stage and arm it after the LoginSuccess write's bytes ([#60](https://github.com/minekube/vialite/issues/60)) ([8bd891a](https://github.com/minekube/vialite/commit/8bd891ab5c6905da358f2cc6ded69bb75e3ae870))

## [0.3.9](https://github.com/minekube/vialite/compare/v0.3.8...v0.3.9) (2026-10-20)


### Bug Fixes

* **subprocess:** reserve dynamic backend ports outside the ephemeral range ([#54](https://github.com/minekube/vialite/issues/54)) ([006b0ba](https://github.com/minekube/vialite/commit/006b0ba539e518869b6446fe3e35a1a54a4b1f8c))

## [0.3.8](https://github.com/minekube/vialite/compare/v0.3.7...v0.3.8) (2026-09-27)


### Bug Fixes

* **bridge:** bound and name the hop's pre-connect stage ([#45](https://github.com/minekube/vialite/issues/45)) ([54df94e](https://github.com/minekube/vialite/commit/54df94e88c464363fbcbe47ab244e26ae08f3474))

## [0.3.7](https://github.com/minekube/vialite/compare/v0.3.6...v0.3.7) (2026-09-27)


### Bug Fixes

* **subprocess:** fail closed when the runtime cannot own its bind listener ([#40](https://github.com/minekube/vialite/issues/40)) ([bb00022](https://github.com/minekube/vialite/commit/bb00022463d9fdb65df39b2465328d831f3518da))

## [0.3.6](https://github.com/minekube/vialite/compare/v0.3.5...v0.3.6) (2026-09-26)


### Bug Fixes

* **version:** keep the mirror fallback constant current from the release PR ([#37](https://github.com/minekube/vialite/issues/37)) ([40469a5](https://github.com/minekube/vialite/commit/40469a58cd60fc512b10eac510a5098182b183b9))

## [0.3.5](https://github.com/minekube/vialite/compare/v0.3.4...v0.3.5) (2026-09-25)


### Bug Fixes

* **ci:** resolve the native artifact commit from main's first-parent line ([8058415](https://github.com/minekube/vialite/commit/8058415034c85779adde1e9619eaa4ee91c1e504))
* **ci:** resolve the native artifact commit from main's first-parent line ([349528b](https://github.com/minekube/vialite/commit/349528be24109f312636c9c857d4eea79f2e4c03))

## [0.3.4](https://github.com/minekube/vialite/compare/v0.3.3...v0.3.4) (2026-09-25)


### Bug Fixes

* decode Gate classic legacy-forwarding handshake addresses past 255 chars ([a650813](https://github.com/minekube/vialite/commit/a6508132148f20fb4249899d07a579fca5634f67))

## [0.3.3](https://github.com/minekube/vialite/compare/v0.3.2...v0.3.3) (2026-09-25)


### Bug Fixes

* **ci:** don't let a release note's apostrophe break the release auto-merge ([#31](https://github.com/minekube/vialite/issues/31)) ([9833d1a](https://github.com/minekube/vialite/commit/9833d1a9e15e28556e0d3467974e6918e19a82f7))

## [0.3.2](https://github.com/minekube/vialite/compare/v0.3.1...v0.3.2) (2026-09-25)


### Bug Fixes

* **runtime:** follow a mirror's latest release + log the resolved runtime ([#29](https://github.com/minekube/vialite/issues/29)) ([e1f8e7d](https://github.com/minekube/vialite/commit/e1f8e7d52405cbb9677951de432e8d41f9b7b721))

## [0.3.1](https://github.com/minekube/vialite/compare/v0.3.0...v0.3.1) (2026-09-19)


### Bug Fixes

* bundle ViaVersion 5.12.0 (ViaProxy 3.4.13) for MC 26.3 client support ([#26](https://github.com/minekube/vialite/issues/26)) ([a8915e3](https://github.com/minekube/vialite/commit/a8915e34ac30bcf6fdcd7573a4e0dea13e871692))
* honor subprocess readiness context ([#25](https://github.com/minekube/vialite/issues/25)) ([14af53c](https://github.com/minekube/vialite/commit/14af53c27567befe0aa00a635a7e348649eaf0e6))

## [0.3.0](https://github.com/minekube/vialite/compare/v0.2.8...v0.3.0) (2026-06-26)

### Features

* support embedded dynamic backends ([e1e3486](https://github.com/minekube/vialite/commit/e1e34867c982a0b704053c9efd1b98b5ad3e47d4))
