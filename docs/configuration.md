# Configuration

## Change your answers

```sh
~/prowlarr-stack/setup
```

It shows your answers. Type a number to change one, or press Enter to apply and check everything. To go straight to one subject, use `setup vpn`, `setup usenet`, `setup folders` or `setup subtitles`.

The answers are kept in `.env` in the install directory. `.env.example` lists every one. After editing `.env` yourself, run `./setup --non-interactive`, which asks nothing.

## Folders

- `DOWNLOADS_DIR` holds downloads in progress.
- `COMPLETED_DIR` holds finished ones.

Setup creates them if needed, and remembers which drive each is on. When that drive isn't connected, the stack waits for it up to five minutes and then doesn't start, so that nothing is written to the drive below it. Setup reports the missing drive too.

**Changing them later.** Setup refuses while qBittorrent has any torrent (a seeding one counts) or SABnzbd has a queued job: both refer to files in the current folders and would not find them in new ones. Let them finish or remove them, then run setup again.

## Ports

| Page | Port | Key in `.env` |
|---|---|---|
| Prowlarr | 9696 | `PROWLARR_PORT` |
| qBittorrent | 8080 | `QBITTORRENT_PORT` |
| SABnzbd | 8085 | `SABNZBD_PORT` |
| Torrent connections | 6881 | `TORRENT_PORT` |

When another program uses one of these, setup picks the next free port, tells you, and keeps it from then on. To choose one yourself, change it in `.env` and run `./setup --non-interactive`.

## qBittorrent network routing

Setup asks whether qBittorrent should go direct via your ISP (default) or share gluetun's tunnel. `QBITTORRENT_USE_VPN` in `.env` holds the answer:

- `QBITTORRENT_USE_VPN=0` (default) — qBT runs on the docker bridge and gets full ISP speed.
- `QBITTORRENT_USE_VPN=1` — qBT joins gluetun's network namespace; its egress and inbound peer traffic both go through the VPN.

**Direct is recommended.** Three reasons:

1. **Speed.** VPN tunnels add latency and almost always cap bandwidth below your ISP line. qBT at full ISP speed is usually 5–10× faster than over a tunnel.
2. **Seeding.** Many VPN providers don't forward inbound ports (NordVPN, ProtonVPN free, Surfshark, IVPN, Mullvad since 2023). With qBT tunneled, you can still *connect* to peers but they can't connect back — seeding becomes outgoing-only and tracker stats stay near zero. AirVPN supports PF natively; ProtonVPN paid and Windscribe paid support it on opt-in. See [docs/providers.md](providers.md) for a per-provider table.
3. **Indexer cover is independent.** Your Prowlarr indexer browsing is hidden by gluetun *regardless* of qBT's routing. The thing your ISP can fingerprint — what trackers you're searching — is already covered.

**Choose the tunnel** if you need qBittorrent's address hidden from peers and accept the slower speed and seeding. Switch any time with `./setup vpn`.

`./check` tests the arrangement you chose: that searches leave from another address than your own, and that downloads do too when they should.

**When the tunnel drops.** With qBittorrent tunneled, a dropped tunnel cuts it off from every peer while its web UI still answers, so its torrents look stalled rather than disconnected. The stack therefore stops qBittorrent while the tunnel is unhealthy and starts it when the tunnel is healthy again (`prowlarr-stack-tunnel-watch.service`, installed by `./setup` only in this arrangement). Media Centaur then reports the download client as unreachable instead of replacing releases it takes for dead. A qBittorrent you stopped by hand is started again the next time the tunnel recovers. `journalctl --user -u prowlarr-stack-tunnel-watch` shows each stop and start.

## Installing without questions

Put your answers in a file, starting from [`.env.example`](../.env.example), then:

```sh
curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh -s -- --answers /path/to/answers.env
```

It ends with an error, and says why, when something doesn't work. Docker has to be installed already. Other options:

| Option | Effect |
|---|---|
| `--dir FOLDER` | Install there instead of `~/prowlarr-stack` |
| `--version vX.Y.Z` | Install that release instead of the newest |
| `--restore FILE` | Install from a [backup](backup.md) |

## Installing by hand

1. Download the latest `prowlarr-stack-vX.Y.Z.tar.gz` and `SHA256SUMS` from the [Releases page](https://github.com/media-centaur/prowlarr-stack/releases).
2. `sha256sum -c SHA256SUMS`
3. `tar xf prowlarr-stack-vX.Y.Z.tar.gz && cd prowlarr-stack-vX.Y.Z`
4. `./setup`

The stack runs from the directory you extract it to, so put it where it should stay.
