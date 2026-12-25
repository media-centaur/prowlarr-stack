# VPN providers

The installer needs a **WireGuard file** from your VPN provider, or the key from it. Drag the file into the terminal window when it asks, or paste the key. If you pasted a key, it asks for anything else that your provider needs.

| Provider | Where to get it | Lets others connect to you |
|---|---|---|
| [NordVPN](#nordvpn) | A command, see below | No |
| [ProtonVPN](#protonvpn) | `account.protonvpn.com` → Downloads → WireGuard configuration | Paid plans, if you turn it on |
| [Mullvad](#mullvad) | `mullvad.net` → Account → WireGuard | No |
| [Surfshark](#surfshark) | `my.surfshark.com` → VPN → Manual setup → WireGuard | No |
| [IVPN](#ivpn) | `ivpn.net` → Account → WireGuard key generation | No |
| [AirVPN](#airvpn) | `airvpn.org` → Client Area → Config Generator | Yes |
| [Windscribe](#windscribe) | `windscribe.com` → My Account → Config Generators → WireGuard | Paid plans, if you turn it on |
| [Another one](#another-provider) | Its WireGuard file for Linux or a router | Ask your provider |

The last column (*port forwarding*) matters only if you send torrent downloads through the VPN: without it you share less back. Providers change this, so check before you subscribe.

### NordVPN

NordVPN doesn't display WireGuard keys in its web dashboard; you extract one from the Linux CLI.

**Install prerequisites:**

```sh
# wireguard-tools (provides the `wg` command)
pacman -S wireguard-tools          # Arch
apt install wireguard-tools        # Debian/Ubuntu

# NordVPN Linux CLI — install per https://nordvpn.com/download/linux/
```

**Extract your key (one-time per host):**

```sh
nordvpn login                           # browser login
nordvpn set technology NordLynx
nordvpn connect                         # brings up the wg interface
sudo wg show nordlynx private-key       # copy the 44-character base64 output
nordvpn disconnect                      # optional — takes your desktop off the VPN again
```

Paste that key when the installer asks for your file or key, then choose NordVPN.

More detail: [gluetun NordVPN docs](https://github.com/qdm12/gluetun-wiki/blob/main/setup/providers/nordvpn.md).

### ProtonVPN

1. Sign in at [account.protonvpn.com](https://account.protonvpn.com).
2. Go to **Downloads → WireGuard configuration**.
3. Choose Linux, and create and download the file.

### Mullvad

1. Sign in at [mullvad.net/en/account/wireguard](https://mullvad.net/en/account/wireguard).
2. Generate a key, and download the configuration file.

### Surfshark

1. Sign in at [my.surfshark.com](https://my.surfshark.com).
2. Go to **VPN → Manual setup → WireGuard**.
3. Generate a key pair, and download the file for a location.

### IVPN

1. Sign in at [ivpn.net/account](https://www.ivpn.net/account).
2. Go to **WireGuard key generation**, and download the configuration file.

### AirVPN

1. Sign in at [airvpn.org](https://airvpn.org).
2. Go to **Client Area → Config Generator**.
3. Select WireGuard and a server, and generate the file.

### Windscribe

1. Sign in at [windscribe.com](https://windscribe.com).
2. Go to **My Account → Config Generators → WireGuard**, and generate the file.

Windscribe groups its servers by region, so the installer asks for a region instead of a country.

### Another provider

Any VPN that gives you a WireGuard file works. Give the file to the installer and choose **Another one**. The connection then uses the one server in that file; to use another server, download its file and run `~/prowlarr-stack/setup vpn`.

## Use a new key

Get a new file from your provider, then run:

```sh
~/prowlarr-stack/setup vpn
```
