# Subtitle fetching — design

## Glossary

- **Subtitle fetching** — the stack feature: downloading subtitle files for
  videos in `COMPLETED_DIR` and saving them next to each video.
- **subliminal** — the upstream tool and the compose service that runs it
  (`ghcr.io/diaoul/subliminal`). The feature is "subtitle fetching"; the
  service is "subliminal". The two names are never used for each other.
- **Sidecar** — a subtitle file saved beside its video, named
  `<video-stem>.<lang>.srt`.
- **Sweep** — one pass of `subliminal download` over `COMPLETED_DIR`,
  restricted to videos newer than the retry window.
- **Retry window** — the age limit on a sweep (`2w`, measured with
  `--use-ctime`). A video without a sidecar is retried on every sweep until it
  gets one or ages out of the window.
- **Sweep interval** — the sleep between sweeps (1 hour).
- **Backfill** — a fetch over the whole library with no age limit, started by
  the operator.
- **Compose profile** — the existing Docker Compose mechanism that includes a
  service in the project only when its profile is listed in
  `COMPOSE_PROFILES`. The stack has `vpn`; this design adds `subtitles`.

## Problem

Downloads arrive without subtitles. Bazarr solves this in the *arr ecosystem,
but it requires Sonarr/Radarr, which this stack does not run. The operator
wants subtitles fetched automatically, with no new host dependencies, and with
an upgrade that existing installs take without action or risk.

## Decisions

1. **Tool: subliminal, using the upstream image** `ghcr.io/diaoul/subliminal`,
   pinned to an exact tag (`2.8.0`). Its tags are not strictly release-only:
   `2.8.0` (same digest as `2.8` and `latest`) reports itself as
   `2.8.1.dev0+g7fb41f89d`, built 2026-10-13. It is published for amd64, arm64 and armv7,
   is about 41 MB compressed, and bundles Python, subliminal's 29 Python
   dependencies and libmediainfo. Nothing is installed on the host. We do not
   build our own image.
2. **Off by default.** Upgrading installs gain nothing running until the
   operator enables the feature.
3. **One operator setting: `SUBTITLE_LANGUAGES`**, a comma-separated list of
   IETF codes (e.g. `en,nl`). Empty or absent means off. There is no separate
   enable flag.
4. **Activation through the existing compose profile mechanism.** `./setup`
   derives `COMPOSE_PROFILES` from operator settings: `vpn` when a VPN provider
   is set, `subtitles` when `SUBTITLE_LANGUAGES` is set.
5. **Sidecars are written in place in `COMPLETED_DIR`.** This assumes videos
   stay there after import, which is true when `COMPLETED_DIR` is the library
   (as on the maintainer's host). The README states this.
6. **Retry by periodic sweep with a retry window.** There are no
   download-client hooks, so SABnzbd and qBittorrent configuration does not
   change.
7. **One fetch operation, three callers.** The sweep loop, operator backfill
   and a future Media Centaur per-release trigger all run the same in-container
   fetch step. The host entry point is `./subtitles [path…]`.
8. **Optional OpenSubtitles.com account.** Subliminal ships its own
   OpenSubtitles app key, so searching works without an account, but its
   `download_subtitle` is `@requires_auth`: with no login the first download
   raises `AuthenticationError` and the provider is dropped for the run (seen on
   the first live backfill). `OPENSUBTITLES_USERNAME` / `OPENSUBTITLES_PASSWORD`
   in `.env`, blank by default, are passed to subliminal's native
   `SUBLIMINAL_PROVIDER_OPENSUBTITLESCOM_*` variables. `./setup` warns when only
   one is set. Both are secrets, so neither goes into the settings bundle.

## Components

### `docker-compose.yml` — service `subliminal`

```yaml
  subliminal:
    # Subtitle fetching. Only part of the project when COMPOSE_PROFILES lists
    # `subtitles` (./setup adds it when SUBTITLE_LANGUAGES is set). The upstream
    # image runs as root and has no PUID/PGID handling, so `user` is set here —
    # otherwise every sidecar written into the library would be root-owned.
    image: ghcr.io/diaoul/subliminal:2.8.0
    container_name: subliminal
    profiles: ["subtitles"]
    user: "1000:1000"
    entrypoint: ["/stack/subtitle-fetch", "sweep"]
    environment:
      - HOME=/cache
      - SUBTITLE_LANGUAGES=${SUBTITLE_LANGUAGES:-}
      - TZ=Europe/Amsterdam
    volumes:
      - ./config/subliminal:/cache
      - ./scripts/subtitle-fetch:/stack/subtitle-fetch:ro
      - ${COMPLETED_DIR:-/mnt/videos/completed}:/downloads/completed
    restart: "no"
```

The service is on the default bridge network and needs only outbound HTTPS to
subtitle providers. It publishes no ports.

### `scripts/subtitle-fetch` — runs inside the container

A POSIX `sh` script (the image is Alpine and has no bash). It is mounted
read-only from the install dir, not seeded into `config/`, so every release
replaces it.

- `subtitle-fetch sweep` — loops forever: run
  `fetch --age 2w /downloads/completed`, then sleep for the sweep interval. A
  failed fetch is logged and the loop continues; provider outages must not
  stop the container.
- `subtitle-fetch fetch [--age AGE] PATH…` — turns `SUBTITLE_LANGUAGES` into
  `-l` flags and runs
  `subliminal --cache-dir /cache download --use-ctime [--age AGE] -l … PATH`
  **once per PATH**, continuing past a failed path and exiting non-zero if any
  failed. It exits non-zero when `SUBTITLE_LANGUAGES` is empty.
- `subtitle-fetch backfill` — runs `fetch` with each visible top-level entry of
  the library as its own PATH, with no age limit.

One run per path matters because the subliminal CLI downloads for every video
in a run before saving any (`cli/commands/download_best.py`). The first live
backfill, a single 742-video run, was interrupted after 35 minutes and saved
nothing, while its downloads still counted against OpenSubtitles' daily limit.
Per-entry runs save each release as it finishes. The OpenSubtitles login token
is cached in `/cache` (`region.set('oscom_token', …)`), so separate runs do not
log in again.

Subliminal skips hidden directories when scanning (`core.py`, "Skipping hidden
dirname"), so SABnzbd's `completed/.staging/` is never fetched for. Subliminal
also skips videos that already have a subtitle in each requested language,
whether external or embedded, so repeated sweeps cost one provider query per
video that is still missing a language.

### `./subtitles` — host entry point

```
./subtitles                # backfill: whole library, no age limit
./subtitles <host-path>…   # only these files or release folders
```

- Fails with a clear message when the `subtitles` profile is not active or the
  container is not running.
- Converts each host path to its container path. It resolves both the argument
  and `COMPLETED_DIR` with `realpath` first, so symlinked libraries map
  correctly (on the maintainer's host `/mnt/videos/completed` is a symlink to
  `/mnt/videos/Videos`). A path outside `COMPLETED_DIR` is rejected.
- With no arguments, runs `docker exec subliminal /stack/subtitle-fetch
  backfill`; with paths, `… fetch <container-paths>`. Neither passes `--age`.

This is the interface a later Media Centaur integration calls. That needs no
change on the stack side, provided Media Centaur's user can run `docker`.

### `./setup`

- Reads `SUBTITLE_LANGUAGES` from `.env`.
- Interactive runs prompt when the value is blank or `--reconfigure` is given,
  following the VPN provider pattern: "Subtitle languages (comma-separated, e.g.
  en,nl; blank to disable)". Non-interactive runs never prompt; absent means off.
- Validates each code against `^[a-z]{2,3}(-[A-Za-z]{2,4})?$`.
- Writes `SUBTITLE_LANGUAGES` back to `.env`.
- Creates `config/subliminal/` with mode 755, owned by the invoking user.
- **Refactor:** calls `write_compose_profiles` (below) instead of the
  `vpn`-or-empty if/else.

### `scripts/lib/common`

- **Refactor:** `write_compose_profiles <env_file>` is the single derivation
  of `COMPOSE_PROFILES`, used by `./setup` and by migration 0004.
- **Refactor:** `profile_active <name>` matches exact elements of the
  comma-separated `COMPOSE_PROFILES`. `vpn_profile_active` and all its callers
  switch to `profile_active vpn`, and the substring match is removed.
- `verify_services` adds, only under `profile_active subtitles`:
  `docker exec subliminal subliminal --version` must succeed within the service
  timeout. This proves the image starts and its whole Python dependency stack
  imports, so a bad image bump fails the upgrade gate and rolls back.

### Other files touched

- `.env.example` — `SUBTITLE_LANGUAGES=` with a comment: optional, blank means
  off, sidecars are written in place.
- `scripts/settings-bundle` — add `SUBTITLE_LANGUAGES` to `ENV_KEYS`, because
  it is the operator's decision. `COMPOSE_PROFILES` stays out, because it is
  derived.
- `scripts/bump-images` — add `ghcr.io/diaoul/subliminal` to the service list.
- `uninstall` — add the container and the image to its lists.
- `docs/upgrading.md` — add a row to "What state each image owns" (subliminal
  owns `config/subliminal/`, which is only a cache and can be discarded) and a
  pre-bump step: `subliminal --version` runs, and `subliminal download --help`
  still accepts `--use-ctime`, `--age` and `-l`.
- `docs/architecture.md` — add the service to the traffic table (subtitle
  providers, direct).
- `README.md` — a "Subtitles" section: how to enable, the in-place assumption,
  the retry window, `./subtitles` for backfill.

## Migration 0004

`0004-per-indexer-egress` wrote `COMPOSE_PROFILES` itself (`vpn` or empty). A
fresh `./install` never runs migrations, so its first `./update` runs 0004
after `./setup` — which would drop `subtitles` from the list for one update
cycle, removing the container without the gate noticing. 0004 now calls
`write_compose_profiles`. This edits a shipped migration, so the release needs
`--allow-migration-change`: for every install that exists today the outcome is
identical, because none has `SUBTITLE_LANGUAGES` set. (Decided with the
maintainer, 2026-10-22, over adding a compensating migration 0005.)

## Upgrade path for existing installs

1. `./update` swaps in the new release. `.env` and `config/` are preserved.
2. `./setup --non-interactive` runs. `SUBTITLE_LANGUAGES` is absent, so
   `COMPOSE_PROFILES` comes out exactly as before (`vpn` or empty). The
   `profile_active` refactor gives the same result for those values.
3. The `subtitles` profile is inactive, so no image is pulled, no container
   starts and `./check` skips the new probe. The upgrade gate is unchanged.
4. No migration is needed: no existing state changes.
5. `scripts/ship check` flags the new `.env.example` variable and the 0004
   edit. Release with `--allow-env-change` (the variable is optional; absent
   means off) and `--allow-migration-change` (see "Migration 0004").
6. The changelog's `### Added` entry tells operators how to enable the feature:
   set `SUBTITLE_LANGUAGES` in `.env` and re-run `./setup`, or run `./setup`
   interactively. Optionally follow with `./subtitles` to backfill.

**Rollback.** If an operator enables subtitles and later rolls back to a
release without the feature, the old `setup` rewrites `COMPOSE_PROFILES`
without `subtitles`. `docker compose up --remove-orphans` then removes the
container. Sidecars and `config/subliminal/` remain; both are harmless.

## Testing

- `tests/compose_profiles.test` — subliminal is absent without the profile and
  present with `COMPOSE_PROFILES=subtitles` and with `vpn,subtitles`; vpn
  services are absent under `subtitles` alone.
- `tests/lib_common.test` — `profile_active` matches exact elements only
  (`vpn,subtitles` contains `vpn`; a hypothetical `vpnx` does not).
- `tests/lib_common.test` — `write_compose_profiles` leaves the list unchanged
  without `SUBTITLE_LANGUAGES` (VPN and no-VPN), adds `subtitles` when set and
  drops it when cleared; `validate_subtitle_languages` accepts and rejects codes.
- `tests/migration_0004.test` — 0004 keeps `subtitles` listed.
- `tests/subtitle_fetch.test` — runs `scripts/subtitle-fetch fetch` against a
  stub `subliminal` on `PATH`, asserting the flags passed: one `-l` per
  language, `--use-ctime`, `--age` only when given, and a non-zero exit with
  empty languages.
- `tests/subtitles_cmd.test` — host-to-container path mapping, including a
  symlinked `COMPLETED_DIR`, and rejection of paths outside it.
- `tests/verify_services.test` — the subliminal probe runs only under the
  profile, and a failing probe fails the gate.
- `tests/settings_bundle_*.test` — `SUBTITLE_LANGUAGES` round-trips.
- Manual, on the live install: enable `en`, confirm sidecars appear and are
  owned by 1000:1000, run `./subtitles <one release>`, then `./update` to the
  candidate with the feature disabled and confirm the stack and gate are
  unchanged.

## Out of scope

- Credentials for providers other than OpenSubtitles.com.
- Download-client hooks and a request-file queue for Media Centaur. Both can
  be added later on top of `subtitle-fetch fetch` without changing it.
- Subtitle sync and translation.
