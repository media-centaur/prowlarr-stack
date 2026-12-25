# Backup & restore

Capture your VPN credentials, indexer setup, qBittorrent prefs, and
download-client wiring into a single tarball, then drop it on any clean
machine to reproduce the exact same configured stack — no UI re-setup.

**Take a backup:**

```sh
~/prowlarr-stack/backup
# → $HOME/prowlarr-stack-backup-<host>-<UTC>.tar.gz  (mode 600)
```

The script briefly stops the stack so SQLite is consistent, tars `.env` +
`config/` + a small `BACKUP-MANIFEST`, then restarts. Use `--output PATH`
to write somewhere other than `$HOME`, or `--no-stop` to snapshot live
(faster, accepts a small risk of SQLite WAL inconsistency).

**The tarball contains your WireGuard private key and qBittorrent
password.** Treat it like a credential file: store it in a password
manager, encrypted volume, or another safe location. As a guard rail,
`./backup` refuses to write into a directory containing `.git/` or
`.jj/`.

## Settings only

A full backup reproduces *this* install, generated values and all. To rebuild
from scratch instead — a clean install, a new machine — a settings bundle
carries only what you supplied and would otherwise have to type in again.

```sh
~/prowlarr-stack/backup --settings-only
# → $HOME/prowlarr-stack-settings-<host>-<UTC>.tar.gz  (mode 600)
```

| Carried | Regenerated on the new install |
|---|---|
| Storage paths | Prowlarr and SABnzbd API keys |
| Usenet server host, username, password | qBittorrent password |
| Prowlarr indexers, with their tags | Download-client and indexer-proxy wiring |
| SABnzbd categories and tuning | `HOST_LAN_IP`, `LAN_SUBNET` |
| | VPN credentials, including your WireGuard key |

Your VPN details are not in a settings bundle; you enter them during install.
The bundle does still hold your usenet password and indexer API keys, so store
it the same way you would a full backup.

To rebuild:

1. `./backup --settings-only`, and keep the tarball somewhere safe.
2. Install as normal.
3. `./restore --settings-only /path/to/prowlarr-stack-settings-*.tar.gz`
4. `./check`

Step 3 merges your settings into the fresh install and leaves everything setup
generated in place. Running it twice changes nothing.

**Restore on the same install dir:**

```sh
~/prowlarr-stack/restore /path/to/prowlarr-stack-backup-*.tar.gz
```

This stops the stack, snapshots your existing `.env` and `config/` to
`.env.pre-restore-<UTC>` and `config.pre-restore-<UTC>/` (so you can
roll back), extracts the backup, scrubs the source machine's
`HOST_LAN_IP` / `LAN_SUBNET` so this machine's values are auto-detected,
re-runs `./setup --non-interactive` to re-patch the Prowlarr DB and
qBittorrent password against the new IP, and re-runs `./check`.

**Restore as part of a clean install (one shot):**

```sh
curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh -s -- --restore /path/to/backup.tar.gz
```

The bootstrap downloads the latest release, extracts it, and hands off
to `./install --restore`, which skips the interactive prompts and
applies the backup directly. Pass an absolute path; the script
validates the file is readable before downloading anything.

**Cross-machine LAN safety.** `HOST_LAN_IP` is baked into Prowlarr's
download-client row in `prowlarr.db`. Restore strips that key from the
restored `.env`, so the receiving machine's actual IP is detected and
re-patched into the DB — your restored stack points qBittorrent at the
right host, not the source machine's address.
