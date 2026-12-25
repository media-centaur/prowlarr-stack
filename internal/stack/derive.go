package stack

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
	"github.com/media-centaur/prowlarr-stack/internal/host"
)

// The derived values: facts the stack works out itself. They live in .env
// because Docker Compose and the remaining scripts read them there.
const (
	profiles       = "COMPOSE_PROFILES"
	files          = "COMPOSE_FILE"
	userID         = "PUID"
	groupID        = "PGID"
	timeZone       = "TZ"
	lanSubnet      = "LAN_SUBNET"
	qbtPassword    = "QBITTORRENT_PASSWORD"
	sabKey         = "SABNZBD_API_KEY"
	downloadsDrive = "DOWNLOADS_DRIVE"
	completedDrive = "COMPLETED_DRIVE"
	searchPort     = "PROWLARR_PORT"
	torrentsPort   = "QBITTORRENT_PORT"
	usenetPort     = "SABNZBD_PORT"
	peerPort       = "TORRENT_PORT"
)

type port struct {
	key, program string
	usual        int
}

var ports = []port{
	{searchPort, "Prowlarr", 9696},
	{torrentsPort, "qBittorrent", 8080},
	{usenetPort, "SABnzbd", 8085},
	{peerPort, "torrent sharing", 6881},
}

func portOf(env *envfile.File, key string) int {
	if n, err := strconv.Atoi(env.Get(key)); err == nil {
		return n
	}
	for _, p := range ports {
		if p.key == key {
			return p.usual
		}
	}
	return 0
}

// facts are what the derived values depend on.
type facts struct {
	uid, gid int
	zone     string
	address  netip.Addr
	subnet   netip.Prefix
	drive    func(path string) string
	portFree func(int) bool
	running  bool
}

func (s *Stack) facts() facts {
	address, subnet := host.LAN()
	return facts{os.Getuid(), os.Getgid(), host.TimeZone(), address, subnet, host.Drive, host.PortFree, s.Running()}
}

// derive fills in every derived value, and returns what the user should know
// about them.
func derive(env *envfile.File, f facts) (notes []string) {
	var active []string
	if env.Get(answers.Provider) != "" {
		active = append(active, "vpn")
	}
	if env.Get(answers.Languages) != "" {
		active = append(active, "subtitles")
	}
	env.Set(profiles, strings.Join(active, ","))
	if env.Get(answers.DownloadsVPN) == "1" {
		env.Set(files, composeFile+":docker-compose.qbt-vpn.yml")
	} else {
		env.Set(files, composeFile)
	}

	env.Set(userID, strconv.Itoa(f.uid))
	env.Set(groupID, strconv.Itoa(f.gid))
	env.Set(timeZone, f.zone)
	setSubnet(env, f)

	if env.Get(qbtPassword) == "" {
		env.Set(qbtPassword, random(12))
	}
	if env.Get(sabKey) == "" {
		env.Set(sabKey, random(16))
	}
	if env.Get(answers.UsenetPort) == "" {
		env.Set(answers.UsenetPort, "563")
	}
	if env.Get(answers.UsenetConns) == "" {
		env.Set(answers.UsenetConns, "20")
	}

	env.Set(downloadsDrive, f.drive(env.Get(answers.DownloadsDir)))
	env.Set(completedDrive, f.drive(env.Get(answers.CompletedDir)))
	env.Unset(oldDriveSwitch)
	env.Unset("HOST_LAN_IP")

	return setPorts(env, f)
}

// setSubnet keeps a network that was written by hand as long as this computer
// is still on it. The tunnel lets this network through.
func setSubnet(env *envfile.File, f facts) {
	for _, known := range strings.Split(env.Get(lanSubnet), ",") {
		if p, err := netip.ParsePrefix(strings.TrimSpace(known)); err == nil && p.Contains(f.address) {
			return
		}
	}
	if f.subnet.IsValid() {
		env.Set(lanSubnet, f.subnet.String())
	} else {
		env.Set(lanSubnet, "")
	}
}

// setPorts keeps the ports of a running stack, which are in use by itself.
// Otherwise a port that another program holds is replaced by the next one.
func setPorts(env *envfile.File, f facts) (notes []string) {
	taken := map[int]bool{}
	for _, p := range ports {
		taken[portOf(env, p.key)] = true
	}
	for _, p := range ports {
		want := portOf(env, p.key)
		n := want
		if !f.running && !f.portFree(want) {
			for n = want + 1; n < 65536 && (taken[n] || !f.portFree(n)); n++ {
			}
			taken[n] = true
			notes = append(notes, fmt.Sprintf("Port %d is used by another program, so %s uses %d.", want, p.program, n))
		}
		env.Set(p.key, strconv.Itoa(n))
	}
	return notes
}

func random(bytes int) string {
	b := make([]byte, bytes)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// oldDriveSwitch is how releases before the installer became one program
// recorded that a folder on the computer's main drive was meant to be there.
const oldDriveSwitch = "ALLOW_NON_MOUNTPOINT"

// missingDrive names the first folder whose drive is not attached.
func missingDrive(env *envfile.File, drive func(string) string) (folder, attached string) {
	for _, f := range [][2]string{{answers.DownloadsDir, downloadsDrive}, {answers.CompletedDir, completedDrive}} {
		path := env.Get(f[0])
		recorded := env.Get(f[1])
		current := drive(path)
		if recorded == "" {
			if env.Get(oldDriveSwitch) == "0" && current == "/" {
				return path, ""
			}
			continue
		}
		// The record is about another folder when the folder has been changed.
		if host.Within(path, recorded) && host.DriveMissing(recorded, current) {
			return path, recorded
		}
	}
	return "", ""
}
