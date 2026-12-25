// Package host answers questions about this computer: its drives, network,
// ports, time zone and Docker. What differs between systems belongs here.
package host

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

type mount struct {
	device, point, fstype string
}

func mounts() []mount {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	return parseMounts(string(data))
}

func parseMounts(text string) []mount {
	var out []mount
	for _, line := range strings.Split(text, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		left, right := strings.Fields(before), strings.Fields(after)
		if !ok || len(left) < 5 || len(right) < 1 {
			continue
		}
		out = append(out, mount{left[2], unescape(left[4]), right[0]})
	}
	return out
}

// unescape undoes the octal escapes the kernel uses for spaces and the like.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Within reports whether path is folder or lies inside it.
func Within(path, folder string) bool {
	return folder == "/" || path == folder || strings.HasPrefix(path, folder+"/")
}

// Drive returns where the drive that holds path is attached: the mount point
// closest to it. path need not exist yet.
func Drive(path string) string {
	// Looking at the path makes an automounted drive attach itself.
	_, _ = os.Stat(path)
	return driveOf(resolve(path), mounts())
}

func driveOf(path string, all []mount) string {
	best := "/"
	for _, m := range all {
		// An autofs entry marks where a drive will appear, not the drive.
		if m.fstype != "autofs" && Within(path, m.point) && len(m.point) > len(best) {
			best = m.point
		}
	}
	return best
}

// resolve follows the links in the part of path that exists.
func resolve(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolve(parent), filepath.Base(path))
}

// DriveMissing reports whether path has fallen back to a drive that contains
// the one it was on: the sign of a drive that is not attached. Writing then
// would fill the drive below it.
func DriveMissing(recorded, current string) bool {
	return recorded != "" && recorded != current && Within(recorded, current)
}

// Place is somewhere downloads could go.
type Place struct {
	Path string
	Free uint64
}

// Drives lists the attached drives worth offering, other than the one the
// home folder is on.
func Drives(home string) []Place {
	return drivesIn(mounts(), home, freeSpace)
}

var systemFolders = []string{"/boot", "/efi", "/proc", "/sys", "/dev", "/usr", "/var", "/etc", "/snap", "/nix", "/tmp", "/opt", "/home", "/root", "/gnu", "/ostree", "/sysroot"}

var driveTypes = []string{"ext2", "ext3", "ext4", "btrfs", "xfs", "zfs", "f2fs", "bcachefs", "ntfs", "ntfs3", "fuseblk", "exfat", "nfs", "nfs4", "cifs", "smb3", "fuse.mergerfs", "fuse.sshfs"}

func drivesIn(all []mount, home string, free func(string) (uint64, bool)) []Place {
	homeDevice := ""
	homeDrive := driveOf(resolve(home), all)
	for _, m := range all {
		if m.point == homeDrive {
			homeDevice = m.device
		}
	}
	seen := map[string]bool{homeDevice: true}
	var out []Place
	for _, m := range all {
		inSystem := slices.ContainsFunc(systemFolders, func(f string) bool { return Within(m.point, f) })
		if m.point == "/" || seen[m.device] || inSystem || !slices.Contains(driveTypes, m.fstype) {
			continue
		}
		if strings.HasPrefix(m.point, "/run/") && !strings.HasPrefix(m.point, "/run/media/") {
			continue
		}
		if n, ok := free(m.point); ok && n > 5<<30 {
			seen[m.device] = true
			out = append(out, Place{m.point, n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Free > out[j].Free })
	return out
}

// Free returns the space available to this user around path.
func Free(path string) uint64 {
	for {
		if n, ok := freeSpace(path); ok {
			return n
		}
		parent := filepath.Dir(path)
		if parent == path {
			return 0
		}
		path = parent
	}
}

// freeSpace counts a drive that can only be read as having none.
func freeSpace(path string) (uint64, bool) {
	var s unix.Statfs_t
	if err := unix.Statfs(path, &s); err != nil {
		return 0, false
	}
	return s.Bavail * uint64(s.Bsize), s.Flags&unix.ST_RDONLY == 0
}
