# prowlarr-stack

Search for films, series, music and books across many sites at once, and download them to your own computer. One command installs everything, already connected.

## What you can do with it

- **Search everywhere from one page.** Choose the sites you want, and one search covers all of them.
- **Download from torrents, Usenet or both.** Finished downloads land in the folder you choose.
- **Keep your torrent searches private.** They go through your VPN, so your internet provider can't see or block them.
- **Use sites that check your browser first.** Many sites protected by Cloudflare work too.
- **Get subtitles automatically,** in the languages you choose, saved next to each video.
- **Let [Media Centaur](https://media-centaur.net/) run it for you.** Pick a film or a season there, or have new episodes arrive as they air, and they show up in your library ready to play.
- **Update without worry.** If an update goes wrong, you get the version you had back.
- **Move to another computer.** One backup file carries your whole setup.

You choose the sites and what to download. There is plenty that is free to share: [Blender's open movies](https://studio.blender.org/films/), the [Internet Archive](https://archive.org) and [Academic Torrents](https://academictorrents.com).

## Before you install

You need a computer running Linux, and a way to download: torrents, Usenet or both.

| | Torrents | Usenet |
|---|---|---|
| What it is | People share files directly with each other | You download from a company's servers |
| What you need | A VPN subscription | A Usenet provider account, and usually an account with a search site |
| Good to know | Many sites are free | Often faster; both accounts usually cost money |

You can start with one and add the other later.

### 1. Install Docker

Docker is the program that runs the stack. Open a terminal and paste the commands for your system.

**Ubuntu or Debian**

```sh
sudo apt update && sudo apt install -y curl sqlite3 python3
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER
```

**Arch**

```sh
sudo pacman -S --needed docker docker-compose curl sqlite python
sudo systemctl enable --now docker
sudo usermod -aG docker $USER
```

For another system, follow [Docker's instructions](https://docs.docker.com/engine/install/), and install `curl`, `sqlite3` and `python3` as well.

**Restart the computer**, then check that Docker works:

```sh
docker run --rm hello-world
```

You should see "Hello from Docker!".

### 2. Make two folders

One is for downloads in progress, the other for finished ones:

```sh
mkdir -p ~/Videos/downloads ~/Videos/completed
realpath ~/Videos/downloads ~/Videos/completed
```

The second command prints the full name of each folder, such as `/home/alex/Videos/downloads`. Keep them handy; the installer asks for them.

To use another drive, make the two folders there instead.

### 3. Get your VPN key (torrents only)

The stack connects to your VPN with a **WireGuard private key**: a line of 44 letters, numbers and symbols that you get from your VPN provider. Treat it like a password.

Find your provider in the **[VPN guide](docs/providers.md)** and follow its steps. NordVPN, ProtonVPN, Mullvad, Surfshark, IVPN, AirVPN and Windscribe are covered, and many others work. Some providers also give you an address or a second key; keep those too.

## Install

Paste this into a terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh
```

It asks a few questions. **When a question shows an answer in [brackets], press Enter to accept it.** You won't be asked all of these:

| It asks for | What to answer |
|---|---|
| install dir | Press Enter. |
| VPN provider | Your provider's name in small letters without spaces, such as `protonvpn`. Press Enter to leave it blank if you only use Usenet. |
| WireGuard private key | Paste your key and press Enter. Nothing appears as you paste; that is normal. |
| WireGuard addresses, preshared key | Paste them from your VPN provider. |
| Exit country | The country your VPN connects through. One close to you is usually fastest. |
| Host LAN IP, LAN subnet | Press Enter. Both are found for you. |
| Downloads dir | The full name of your `downloads` folder. |
| Completed dir | The full name of your `completed` folder. |
| Route qBittorrent through the VPN tunnel? | See below. |
| Subtitle languages | Such as `en`, or `en,nl` for two. Press Enter for no subtitles. |
| Use this folder on the root fs? | `y`, if the folders are on your computer's main drive. |

**Should torrent downloads use the VPN?** Your searches always do. For the downloads themselves:

- **No** is faster, and is what happens if you press Enter. The people you share files with, and your internet provider, can see that your address is using torrents.
- **Yes** hides your address behind the VPN. Downloads are usually slower, and with many VPN providers you share less back.

The first install downloads several programs, so give it a few minutes. It has worked when you see **install complete**.

## After installing

### 1. Add sites to search

1. Open <http://localhost:9696>. This is Prowlarr, where you search. If it asks you to create a username and password, choose them now.
2. Go to **Indexers → Add Indexer**. An *indexer* is a site Prowlarr can search.
3. Pick a site, press **Test**, then **Save**. Sites marked **Public** need no account.
4. If you added torrent sites, run this so that their searches use your VPN:

   ```sh
   ~/prowlarr-stack/scripts/tag-vpn-indexers
   ```

   Run it again whenever you add a torrent site.

A few good sites work better than many. The [indexer guide](docs/indexers.md) helps you choose, and explains what to do when a site is slow or blocked.

### 2. Add your Usenet account (Usenet only)

1. Open the settings file:

   ```sh
   nano ~/prowlarr-stack/.env
   ```

2. Fill in the server address, username and password from your Usenet provider. If these lines aren't there, add them at the end:

   ```
   USENET_SERVER_HOST=
   USENET_SERVER_USERNAME=
   USENET_SERVER_PASSWORD=
   ```

3. Press **Ctrl+O**, **Enter**, then **Ctrl+X** to save and close.
4. Run `~/prowlarr-stack/setup`, and press Enter at any question it asks again.

### 3. Download something

Search in Prowlarr and press the download button next to a result. Watch it arrive:

| Page | Shows |
|---|---|
| <http://localhost:8080> | Torrents, in qBittorrent |
| <http://localhost:8085> | Usenet, in SABnzbd |

qBittorrent's username is `admin`. This shows its password:

```sh
grep QBITTORRENT_PASSWORD ~/prowlarr-stack/.env
```

When a download finishes, it is in your `completed` folder.

### 4. Connect Media Centaur

If Media Centaur runs on the same computer, under the same user:

1. Open **Settings → Acquisition**.
2. On the **prowlarr-stack** card, press **Accept and test**.
3. If the card says your `completed` folder isn't in your library, add the folder under **Settings → Library**.

On another computer, follow [these steps](https://github.com/media-centaur/media-centaur/wiki/Prowlarr-Integration#configure-media-centaur).

## Everyday commands

The stack starts by itself when you log in.

| To | Run |
|---|---|
| Check that everything works | `~/prowlarr-stack/check` |
| Update to the newest version | `~/prowlarr-stack/update` |
| Update by itself every week | `~/prowlarr-stack/update --enable-auto` |
| Change your answers from the install | `~/prowlarr-stack/setup --reconfigure` |
| Fetch missing subtitles now | `~/prowlarr-stack/subtitles` |
| Save a backup | `~/prowlarr-stack/backup` |
| Stop it | `~/prowlarr-stack/scripts/stop` |
| Start it | `~/prowlarr-stack/scripts/start` |
| Remove it, keeping your downloads | `~/prowlarr-stack/uninstall` |

A backup contains your VPN key and passwords, so keep it somewhere safe.

## If something goes wrong

If the install stopped partway, fix the problem and run `~/prowlarr-stack/install --reconfigure`. It offers your earlier answers again, except the VPN key, which you paste in again. If that file doesn't exist yet, use the original install command.

| You see | Do this |
|---|---|
| `docker is required but not installed` | Go back to [Install Docker](#1-install-docker). |
| `permission denied` and `docker` | Restart the computer. If it still happens, run `sudo usermod -aG docker $USER` and restart again. |
| `… does not exist — mount your storage there first` | The folder isn't there. [Make it](#2-make-two-folders), and check that you typed its full name. |
| `VPN tunnel failed to establish` | The VPN key is usually wrong or has expired. Get a new one, run `~/prowlarr-stack/install --reconfigure` and paste it in. |
| `torrent indexers missing the vpn tag` | Run `~/prowlarr-stack/scripts/tag-vpn-indexers`. |
| A page doesn't open | Run `~/prowlarr-stack/scripts/restart`, wait a minute, then run `~/prowlarr-stack/check`. |

Still stuck? [Open an issue](https://github.com/media-centaur/prowlarr-stack/issues) and include the message you see. Leave out your keys and passwords.

## More detail

| Guide | Covers |
|---|---|
| [VPN providers](docs/providers.md) | Getting your key, provider by provider |
| [Indexers](docs/indexers.md) | Choosing sites, speeding up searches, fixing blocked sites |
| [Subtitles](docs/subtitles.md) | Languages, accounts, what gets fetched and when |
| [Configuration](docs/configuration.md) | Storage folders, torrent downloads and the VPN, installing by hand |
| [Backup & restore](docs/backup.md) | Moving to another computer |
| [Upgrading](docs/upgrading.md) | Choosing a version, automatic updates, going back |
| [Architecture](docs/architecture.md) | How it works, for contributors |

The stack is built from [Prowlarr](https://prowlarr.com), [qBittorrent](https://www.qbittorrent.org), [SABnzbd](https://sabnzbd.org), [gluetun](https://github.com/qdm12/gluetun), [Byparr](https://github.com/ThePhaseless/Byparr) and [subliminal](https://github.com/Diaoul/subliminal).
