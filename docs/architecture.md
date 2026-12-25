# Architecture

Technical details for curious users and contributors. If you just want to install and use the stack, the top-level [README](../README.md) is enough.

## Traffic routing

Egress is a property of the upstream, not of the stack. Torrent sites are widely
ISP-blocked and expose your address to peers, so torrent traffic goes through the
tunnel. Usenet does not: only your paid news server sees your address, over TLS.

| Upstream | Route | Mechanism |
|---|---|---|
| Usenet indexers | Direct | no tag |
| Torrent indexers | Tunnel | `vpn` tag → `Http` indexer proxy → `gluetun:8888` |
| Cloudflare-gated torrent indexers | Tunnel | `byparr` tag → FlareSolverr proxy → `gluetun:8191` |
| Prowlarr → SABnzbd / qBittorrent API | Compose bridge | service name |
| SABnzbd | Direct | — |
| qBittorrent | Direct, or tunnel | `QBITTORRENT_USE_VPN` |
| subliminal → subtitle providers | Direct | only under the `subtitles` profile |

Prowlarr runs on the compose bridge and publishes its own port. gluetun exposes
the tunnel as an HTTP proxy on 8888, reachable by sibling containers and never
published to the host. Prowlarr applies an indexer proxy only to indexers that
share a tag with it, which is what makes routing per-indexer rather than
per-container.

`COMPOSE_PROFILES` is derived by `./setup`, never set by hand: `vpn` is listed
when `VPN_SERVICE_PROVIDER` is set, `subtitles` when `SUBTITLE_LANGUAGES` is set.

With no VPN configured, `vpn` is absent from `COMPOSE_PROFILES`: gluetun and byparr are
absent from the project, nothing backs the `vpn` tag, and torrent indexers are
unusable. Usenet is unaffected. `./setup` accepts a blank VPN provider for this.

**Kill-switch.** gluetun's firewall drops egress that is not through the tunnel.
Prowlarr itself no longer loses connectivity when the tunnel drops, since it is
not in the namespace — but `vpn`-tagged indexers do, because the proxy listens
only inside it. A dropped tunnel gives them connection-refused, never a
fallthrough to the ISP. qBittorrent is covered only when `QBITTORRENT_USE_VPN=1`.

**Leak surface.** Per-indexer routing is fail-open where namespace membership was
fail-closed: a torrent indexer added without the `vpn` tag would query over the
ISP path. `./setup` tags every torrent-protocol indexer through
`scripts/tag-vpn-indexers`, and `./check` fails when an enabled torrent indexer
lacks the tag — so drift fails the upgrade gate instead of leaking quietly. The
residual gap is an indexer added between runs of `setup` and `check`.

## Container topology

| Service | Network | Published on the host |
|---|---|---|
| gluetun | bridge, and the tunnel | nothing (qBittorrent's ports when tunneled) |
| byparr | gluetun's (`network_mode: "service:gluetun"`) | nothing |
| prowlarr | bridge | `PROWLARR_PORT` |
| qbittorrent | bridge; gluetun's when `QBITTORRENT_USE_VPN=1` | `QBITTORRENT_PORT`, `TORRENT_PORT` |
| sabnzbd | bridge | `SABNZBD_PORT` |
| subliminal | bridge | nothing |

The containers reach each other by service name. A service in gluetun's network
is reached as `gluetun`, and gluetun publishes its ports, because a container
without a network of its own can't. `docker-compose.qbt-vpn.yml` is the overlay
that moves qBittorrent there. qBittorrent's port is the same number inside and
outside its container: it refuses a page address with another port than its own.

`LAN_SUBNET` opens gluetun's firewall for this computer's network, so that a
tunneled qBittorrent's page can be opened from other computers.

## File layout

```
prowlarr-stack/
├── install.sh                  # downloads a release and starts setup
├── setup, check                # launchers for the program
├── update, backup, restore, uninstall, subtitles   # bash
├── docker-compose.yml, docker-compose.qbt-vpn.yml
├── .env                        # answers and derived values (mode 600)
├── .env.example                # the answers, for an unattended installation
├── bin/                        # the program, built into each release
├── cmd/prowlarr-stack/         # its command line
├── internal/                   # its packages, see below
├── scripts/                    # launchers, bash tools, build and release
├── defaults/                   # copied into config/ on a first installation
├── migrations/                 # one-time changes to an existing config/
├── config/                     # the programs' own state (gitignored)
└── tests/                      # tests of the bash scripts
```

## The program

Setup and check are one Go program without runtime dependencies. In a source
checkout, build it with `scripts/build`.

| Term | Meaning |
|---|---|
| Answer | A value only the user can give. An unanswered one is absent from `.env`; a declined one is present and empty. |
| Derived value | A value the program works out: user and group ids, time zone, network, ports, drives, generated passwords, `COMPOSE_PROFILES`, `COMPOSE_FILE`. |
| Section | The answers about one subject: VPN, Usenet, folders, subtitles. |
| Apply | Make this computer match the answers. Applying twice changes nothing. |
| Verify | Prove that the result works by using it. |

| Package | Does |
|---|---|
| `answers` | What is asked, the rule for each answer, the VPN providers |
| `conversation`, `ui` | Asking, the summary, what to do about a failure |
| `stack` | Deriving, applying, verifying; the units, wiring and MANIFEST |
| `clients` | qBittorrent's and SABnzbd's settings files, the Usenet login test |
| `prowlarr` | Prowlarr's API: download clients, proxies, tags |
| `host` | This computer: Docker, drives, ports, network |
| `envfile`, `wireguard` | The two file formats |

`./setup` asks, applies and verifies. `./setup --non-interactive`, which
`./update` and `./restore` run, only applies and verifies. `./check` only
verifies.

### Applying

1. Check the answers, and that both folders are usable on the drive they were on
   before. Changed folders are refused while a client holds work.
2. Derive the other values and save `.env`.
3. Download missing images, then stop the stack: the programs rewrite their
   settings as they stop.
4. Copy missing files from `defaults/` to `config/`. Generate Prowlarr's API key
   and write it to `config.xml` before its first start.
5. Write qBittorrent's password and port, and SABnzbd's API key, Usenet account
   and folders. SABnzbd rejects any `Host` header it doesn't know, so its service
   name is added to `host_whitelist`.
6. Start gluetun alone and wait for the tunnel, so that a wrong key is known
   within seconds.
7. Install the systemd user units and start the stack through
   `prowlarr-stack.service`, which first waits for the folders' drives. With a
   tunneled qBittorrent, `prowlarr-stack-tunnel-watch.service` stops qBittorrent
   while the tunnel is down.
8. Through Prowlarr's API: connect the download clients, the `vpn` proxy and
   byparr, and put the `vpn` tag on every enabled torrent indexer.
9. Write the [wiring file](#wiring-file) and `MANIFEST`.

### Verifying

The tunnel is up; Prowlarr answers; byparr answers; Prowlarr can use both
download clients; the Usenet account logs in (a failure there is only a warning,
so that an outage doesn't undo an update); subliminal runs. Then privacy: every
enabled torrent indexer has the `vpn` tag, and the tunnel's address differs from
the direct one. Without a VPN, no enabled torrent indexer may exist.

Each run adds to `~/.local/state/prowlarr-stack/setup.log`, which holds no keys
or passwords.

## Wiring file

`./setup` writes `${XDG_STATE_HOME:-~/.local/state}/prowlarr-stack/wiring.json`
(`internal/stack`): what a program on this host needs in
order to use the stack. Media Centaur reads it and offers the values in its
Settings. Nothing is sent to Media Centaur, and the stack does not need it to be
installed or running.

```json
{
  "format": 1,
  "stack_version": "v1.5.0",
  "prowlarr": {"url": "http://127.0.0.1:9696", "api_key": "..."},
  "torrent": {"type": "qbittorrent", "url": "http://127.0.0.1:8080", "username": "admin", "password": "..."},
  "usenet": {"type": "sabnzbd", "url": "http://127.0.0.1:8085", "api_key": "..."},
  "completed_dir": "/mnt/videos/completed"
}
```

- **Path.** Fixed, outside the install directory: the install directory is the
  user's choice, so a reader could not find a file there.
- **Addresses.** Loopback with the ports the compose file publishes, in both
  qBittorrent modes. The reader is on the same host, and a LAN address would
  change with the network.
- **Permissions.** Directory `700`, file `600`, written to a temporary file and
  renamed. The file holds the same credentials as `.env`.
- **Lifecycle.** Rewritten on every `./setup` run, so it follows
  a changed answer, `./update` and `./restore`. `./backup` does not carry it.
  `./uninstall` removes it.
- **`format`.** Raised when a field is removed or changes meaning. A reader
  refuses a format it does not know.
- **Sample.** `internal/stack/testdata/wiring.json` is exactly what the program
  writes (`TestWiring`), and Media Centaur's tests read it from this repository's
  `main`. Changing the file's contents or its path affects them.

## Update phases

`./update` runs:

1. `git pull --ff-only`.
2. `./setup --non-interactive` — applies any config changes that arrived with the pull.
3. `docker compose pull` — fetch latest images.
4. `systemctl --user restart prowlarr-stack` — recreate containers.
5. `./check` — service health, Prowlarr's connection to each download client, VPN isolation.

Flags: `--code-only` (skips image pull), `--images-only` (skips git/setup), `--dry-run` (prints the plan without executing anything).

## Backup & restore

State surface (everything `./backup` captures):

- `.env` — VPN credentials, LAN config, qBittorrent password
- `config/prowlarr/` — `config.xml` + `prowlarr.db` (indexers, API key, app links, qBittorrent download-client row with host/port/password)
- `config/qbittorrent/qBittorrent/` — `qBittorrent.conf` (PBKDF2 password, all UI prefs) + `categories.json`

Excluded (regenerated by setup):

- `MANIFEST` — install inventory, rewritten by setup
- `.version` — pinned by the release on disk; restore keeps the receiving install's value

`./backup` flow: stop the stack → tar `.env` + `config/` + a small `BACKUP-MANIFEST` (schema/timestamp/source-host/stack-version) → restart. Output is `chmod 600`. Default location is `$HOME/prowlarr-stack-backup-<host>-<UTC>.tar.gz`; the script refuses to write into directories containing `.git/` or `.jj/` to prevent accidental commits to a public repo. The tarball contains your WireGuard private key — store it securely.

`./restore <tarball>` flow:

1. Validate the archive: no absolute paths, no parent-refs, only `.env` / `.envrc` / `config/` / `BACKUP-MANIFEST` entries (same safety walk as `install.sh` does on release tarballs).
2. Verify `BACKUP-MANIFEST` schema is `1`.
3. Stop the stack if running.
4. Snapshot existing state to `.env.pre-restore-<UTC>` and `config.pre-restore-<UTC>/` (rollback hatch).
5. Extract the backup over `.env` and `config/`.
6. Run `./setup --non-interactive`, which derives this machine's own values.

`install.sh --restore PATH` does the same in a fresh installation.

### Settings bundle

`./backup --settings-only` captures only **user-supplied** state — values you
decided or obtained from a third party, which no amount of re-running setup can
reproduce. `./restore --settings-only` merges them into an install that has
already been set up.

Three categories of state; only the third travels:

| Category | Examples | In a settings bundle |
|---|---|---|
| Stack-generated | Prowlarr `ApiKey`, `SABNZBD_API_KEY`, qBittorrent password, `COMPOSE_PROFILES`, download-client / indexer-proxy / tag rows | no |
| Machine-derived | `LAN_SUBNET`, `PUID`, ports | no — re-detected on the receiving host |
| User-supplied | storage paths, usenet account, Prowlarr `Indexers` rows, SABnzbd categories and tuning | yes |

Members:

| File | Contents |
|---|---|
| `SETTINGS-MANIFEST` | bundle format version, source stack version, indexer count |
| `env.subset` | `DOWNLOADS_DIR`, `COMPLETED_DIR`, `DOWNLOADS_DRIVE`, `COMPLETED_DRIVE`, `USENET_SERVER_HOST`, `USENET_SERVER_USERNAME`, `USENET_SERVER_PASSWORD` |
| `indexers.json` | `Indexers` rows, carrying tag **labels** |
| `sabnzbd.subset.ini` | `[categories]` plus operator-tuned `[misc]` keys |

Indexer tags travel as labels, not ids. Tag ids are per-database, so an id
carried from the source install would point at a different tag — or at nothing —
in the target. Import resolves each label against the receiving database and
creates any tag that is missing.

Import merges rather than replaces. It lands on a stack setup has just
configured, so every write is a targeted key-set or an upsert keyed on the
indexer's `Name`; running it twice changes nothing. Export opens `prowlarr.db`
read-only and so does not stop the stack; import opens it read-write and does.
A full restore of a settings bundle, or a settings-only restore of a full
backup, is refused with a message naming the other flag.

The WireGuard private key is excluded. A full backup contains it and must be
stored accordingly; a settings bundle does not, which makes it the safer
artifact to keep around. `tests/settings_bundle_export.test` asserts its absence,
so the bundle cannot quietly widen into a full backup.

## Testing

| Command | Covers |
|---|---|
| `go test ./...` | The program: every package, and whole conversations with typed answers |
| `./scripts/test` | The bash scripts and migrations (`tests/*.test`) |
| `./scripts/release-checks` | Both, plus shellcheck, `go vet` and the compose files |
| `./scripts/install-check` | A real installation, backup, update from the last release and rollback. CI only: it installs a real stack |

## VCS

The project is tracked with plain **git**. Standard workflow:

- `git log --oneline` — history
- `git add -A && git commit -m "…"` — stage + commit
- `git push origin main` — publish (a release goes through `scripts/ship`, which pushes and tags)

## Release pipeline

The stack is distributed as versioned GitHub Releases. Workflow:

1. Maintainer may collect notes under `[Unreleased]` in `CHANGELOG.md` as they go; the release itself takes its notes from a file.
2. At release time: `scripts/ship release <level> --notes <file>` inserts a `## [X.Y.Z] - YYYY-MM-DD` section below `[Unreleased]`, commits, pushes `main`, tags `vX.Y.Z` and pushes the tag. `scripts/ship check` gates it first (see `docs/upgrading.md`). Image pins are bumped beforehand with `./scripts/bump-images` when a release is meant to carry them.
3. GitHub Actions' `release.yml` runs `scripts/build-release` (`git archive`, the built program in `bin/`, `.version`, `SHA256SUMS`), parses the `[X.Y.Z]` block from `CHANGELOG.md`, and publishes a GitHub Release with all of it.
4. End users install from the release via `install.sh` (curl-pipe) or by manually downloading the tarball. Both paths verify SHA256 before extraction and continue with its `./setup`.

CI (`ci.yml`) runs the same `./scripts/release-checks` and `scripts/install-check` on every push, and `release.yml` runs it again before building the tarball.

## MANIFEST

Every install writes `MANIFEST` at the install root — a plain-text inventory of everything the stack owns on your system:

- Files created under the install dir (with modes and roles).
- The systemd user unit path.
- The wiring file path.
- The pinned upstream Docker images.
- Container names.
- Docker network name.
- External paths *referenced* by the stack but *not owned* (your `DOWNLOADS_DIR` and `COMPLETED_DIR`).

`./uninstall` reads MANIFEST and removes exactly what's listed. If MANIFEST is missing, it falls back to a best-effort removal based on hardcoded defaults and warns the user.

MANIFEST format (prefix-keyed plain text):

```
file:        <relative path>        mode:<octal>  role:<description>
dir:         <relative path>        mode:<octal>  role:<description>
systemd-unit: <absolute path>
wiring:      <absolute path>
image:       <image:tag>
container:   <name>
network:     <name>
external:    <absolute path>        role:<description>
```

## Update modes

`./update` detects mode from file markers:

- `.version` present → release mode (swap tarballs from GitHub Releases; preserves `.env`, `.envrc`, and `config/`).
- `.git/` present → git dev mode (`git pull --ff-only`).

Release mode also supports `--version vX.Y.Z` for pinning a specific release (any direction — newer or older) for upgrades and rollbacks.
