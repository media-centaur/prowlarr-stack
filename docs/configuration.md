# Configuration

Settings live in `.env` in the install directory. `./setup` writes them; change them by running it again.

## Reconfigure

To rotate a key, switch VPN provider, move to a new LAN, etc.:

```sh
./setup --reconfigure
./scripts/restart
./check
```

Your existing values appear as defaults at each prompt — hit Enter to keep, or type over to change. The VPN private key has no default: paste it again.

## Storage paths

qBittorrent's host download paths are configured via two `.env` keys:

- `DOWNLOADS_DIR` — bind-mounted to `/downloads` inside qBittorrent. In-flight torrents and the `incomplete/` subdir live here.
- `COMPLETED_DIR` — bind-mounted to `/downloads/completed`. Completed downloads land here.

Defaults: `/mnt/videos/downloads` and `/mnt/videos/completed`. `./setup` prompts for both and verifies each path lives on a dedicated mount (using `findmnt --target`, so subdirectories of a mount count — your `/mnt/videos` mount covers `/mnt/videos/downloads` etc.). If the path is on the root filesystem, setup refuses to start the stack — that's the guard against silent writes to the root fs.

The generated systemd user unit also gets `RequiresMountsFor=…` for both paths, so a reboot won't start the stack until the underlying filesystems are mounted.

**Single-disk hosts.** If your storage is just a directory on the root filesystem (no dedicated mount), set `ALLOW_NON_MOUNTPOINT=1` in `.env`. Setup will skip the mountpoint check, `mkdir -p` the paths if needed, and emit the systemd unit without `RequiresMountsFor`. Setup also offers this as an interactive opt-in if it detects a non-mountpoint directory and you're not already opted in.

**Changing the paths later.** `./setup --reconfigure` refuses to change either path while qBittorrent has any torrent (a seeding one counts) or SABnzbd has a queued job: both refer to files under the current paths and would not find them under new ones. Let them finish or remove them, then run it again. If a client is not running, setup cannot ask it; it says so and makes the change.

**Backup/restore portability.** Both keys live in `.env`, so `./backup` captures them and `./restore` reapplies them on the destination machine. If the destination doesn't have those mounts, restore (which calls `setup --non-interactive`) hard-fails with a precise error rather than silently writing to the wrong location.

## qBittorrent network routing

`./setup` asks whether qBittorrent should go direct via your ISP (default) or share gluetun's tunnel. Two `.env` keys drive this:

- `QBITTORRENT_USE_VPN=0` (default) — qBT runs on the docker bridge and gets full ISP speed.
- `QBITTORRENT_USE_VPN=1` — qBT joins gluetun's network namespace; its egress and inbound peer traffic both go through the VPN.

**Direct is recommended.** Three reasons:

1. **Speed.** VPN tunnels add latency and almost always cap bandwidth below your ISP line. qBT at full ISP speed is usually 5–10× faster than over a tunnel.
2. **Seeding.** Many VPN providers don't forward inbound ports (NordVPN, ProtonVPN free, Surfshark, IVPN, Mullvad since 2023). With qBT tunneled, you can still *connect* to peers but they can't connect back — seeding becomes outgoing-only and tracker stats stay near zero. AirVPN supports PF natively; ProtonVPN paid and Windscribe paid support it on opt-in. See [docs/providers.md](providers.md) for a per-provider table.
3. **Indexer cover is independent.** Your Prowlarr indexer browsing is hidden by gluetun *regardless* of qBT's routing. The thing your ISP can fingerprint — what trackers you're searching — is already covered.

**Opt into tunneled mode** if you specifically need qBT's IP hidden from peers and you accept the speed/seeding hit. Setup writes the right `COMPOSE_FILE` overlay (`docker-compose.qbt-vpn.yml`) so docker compose picks it up automatically. Switch any time with `./setup --reconfigure`.

`./check` knows which mode you're in and inverts its assertion accordingly: in direct mode it requires the prowlarr and qbittorrent IPs to *differ*; in tunneled mode it requires them to *match*.

**When the tunnel drops.** With qBittorrent tunneled, a dropped tunnel cuts it off from every peer while its web UI still answers, so its torrents look stalled rather than disconnected. The stack therefore stops qBittorrent while the tunnel is unhealthy and starts it when the tunnel is healthy again (`prowlarr-stack-tunnel-watch.service`, installed by `./setup` only in this arrangement). Media Centaur then reports the download client as unreachable instead of replacing releases it takes for dead. A qBittorrent you stopped by hand is started again the next time the tunnel recovers. `journalctl --user -u prowlarr-stack-tunnel-watch` shows each stop and start.

## Installing by hand

1. Download the latest `prowlarr-stack-vX.Y.Z.tar.gz` and `SHA256SUMS` from the [Releases page](https://github.com/media-centaur/prowlarr-stack/releases).
2. `sha256sum -c SHA256SUMS`
3. `tar xf prowlarr-stack-vX.Y.Z.tar.gz && cd prowlarr-stack-vX.Y.Z`
4. `./install`

The stack runs from the directory you extract it to, so put it where it should stay.
