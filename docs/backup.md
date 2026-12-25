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
| SABnzbd categories and tuning | Ports, and your network's address range |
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

This stops the stack, keeps your existing `.env` and `config/` as
`.env.pre-restore-<UTC>` and `config.pre-restore-<UTC>/` (so you can go back),
extracts the backup, and runs `./setup --non-interactive`, which works out this
machine's own values, starts the stack and checks it.

**Restore as part of a clean install (one shot):**

```sh
curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh -s -- --restore /path/to/backup.tar.gz
```

This downloads the newest release and applies the backup without asking anything.

If the new machine keeps its media somewhere else, setup stops because the
drive isn't connected. Run `~/prowlarr-stack/setup folders` and choose the new
folders.
