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

If you want torrents, sign in to your VPN provider's website now and download a **WireGuard file**. The **[VPN guide](docs/providers.md)** shows where to find it for each provider. Treat the file like a password.

## Install

Open a terminal and paste this:

```sh
curl -fsSL https://raw.githubusercontent.com/media-centaur/prowlarr-stack/main/install.sh | sh
```

If it says that `curl` isn't found, install it first: `sudo apt install curl` on Ubuntu or Debian.

It asks a few questions, one at a time. **When there is a suggestion in [brackets], press Enter to accept it.**

| Question | What to answer |
|---|---|
| Docker isn't installed | The stack runs in Docker. Press Enter to have it installed for you. Afterwards, restart the computer and run the command it shows. |
| How do you want to download? | Torrents, Usenet or both. |
| Your VPN | Drag the WireGuard file into the terminal window and press Enter. You can paste a key instead. |
| Should the downloads go through the VPN too? | **No** is faster, but the people you share files with, and your internet provider, can see that your address is using torrents. **Yes** hides your address, and is usually slower. Your searches always use the VPN. |
| Your Usenet account | The server address, username and password from your Usenet provider. They are tried right away. |
| Where should downloads go? | Your Videos folder, one of your drives, or a folder you type. |
| Subtitles | Such as `en`, or `en,nl` for two languages. Press Enter for none. |

You then see your answers together, and can change any of them before anything is installed. The first install downloads several programs, so give it a few minutes. It has worked when you see **Ready**.

If you stop halfway, paste the same command again. It continues where you were.

## After installing

### 1. Add sites to search

1. Open the **Search** page that the installer showed, usually <http://localhost:9696>. This is Prowlarr, where you search. If it asks you to create a username and password, choose them now.
2. Go to **Indexers → Add Indexer**. An *indexer* is a site Prowlarr can search.
3. Pick a site, press **Test**, then **Save**. Sites marked **Public** need no account.
4. If you added torrent sites, run this so that their searches use your VPN:

   ```sh
   ~/prowlarr-stack/scripts/tag-vpn-indexers
   ```

   Run it again whenever you add a torrent site.

A few good sites work better than many. The [indexer guide](docs/indexers.md) helps you choose, and explains what to do when a site is slow or blocked.

### 2. Download something

Search in Prowlarr and press the download button next to a result. Watch it arrive on these pages. If another program was already using a number, the installer chose the next one and told you.

| Page | Shows |
|---|---|
| <http://localhost:8080> | Torrents, in qBittorrent |
| <http://localhost:8085> | Usenet, in SABnzbd |

qBittorrent's username is `admin`. This shows its password:

```sh
grep QBITTORRENT_PASSWORD ~/prowlarr-stack/.env
```

When a download finishes, it is in your `completed` folder.

### 3. Connect Media Centaur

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
| Change your answers from the install | `~/prowlarr-stack/setup` |
| Fetch missing subtitles now | `~/prowlarr-stack/subtitles` |
| Save a backup | `~/prowlarr-stack/backup` |
| Stop it | `~/prowlarr-stack/scripts/stop` |
| Start it | `~/prowlarr-stack/scripts/start` |
| Remove it, keeping your downloads | `~/prowlarr-stack/uninstall` |

A backup contains your VPN key and passwords, so keep it somewhere safe.

## If something goes wrong

Run `~/prowlarr-stack/setup` and press Enter. It tries every part, says what doesn't work, and lets you change the answer that causes it.

| You see | Do this |
|---|---|
| `The VPN didn't connect` | The key is usually wrong or has expired. Download a new WireGuard file from your provider and choose **Change your answers about the VPN**. |
| `These torrent sites don't use your VPN yet` | Run `~/prowlarr-stack/scripts/tag-vpn-indexers`. |
| `The drive … isn't connected` | Connect the drive, then try again. |
| `This account isn't allowed to use Docker`, also after restarting | Run `sudo usermod -aG docker $USER` and restart the computer again. |
| A page doesn't open | Run `~/prowlarr-stack/scripts/restart`, wait a minute, then run `~/prowlarr-stack/check`. |

Still stuck? [Open an issue](https://github.com/media-centaur/prowlarr-stack/issues) and include the message you see. More detail is in `~/.local/state/prowlarr-stack/setup.log`. Leave out your keys and passwords.

## More detail

| Guide | Covers |
|---|---|
| [VPN providers](docs/providers.md) | Getting your key, provider by provider |
| [Indexers](docs/indexers.md) | Choosing sites, speeding up searches, fixing blocked sites |
| [Subtitles](docs/subtitles.md) | Languages, accounts, what gets fetched and when |
| [Configuration](docs/configuration.md) | Changing answers, folders, torrent downloads and the VPN, installing without questions |
| [Backup & restore](docs/backup.md) | Moving to another computer |
| [Upgrading](docs/upgrading.md) | Choosing a version, automatic updates, going back |
| [Architecture](docs/architecture.md) | How it works, for contributors |

The stack is built from [Prowlarr](https://prowlarr.com), [qBittorrent](https://www.qbittorrent.org), [SABnzbd](https://sabnzbd.org), [gluetun](https://github.com/qdm12/gluetun), [Byparr](https://github.com/ThePhaseless/Byparr) and [subliminal](https://github.com/Diaoul/subliminal).
