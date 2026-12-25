package host

import "testing"

var sample = parseMounts(`22 1 259:2 / / rw,relatime shared:1 - ext4 /dev/nvme0n1p2 rw
23 22 0:5 / /proc rw shared:2 - proc proc rw
24 22 259:1 / /boot rw shared:3 - vfat /dev/nvme0n1p1 rw
30 22 8:1 / /mnt/videos rw shared:4 - ext4 /dev/sda1 rw
31 22 8:1 /sub /srv/again rw shared:4 - ext4 /dev/sda1 rw
32 22 8:17 / /run/media/alex/My\040Drive rw shared:5 - ntfs3 /dev/sdb1 rw
33 22 0:40 / /mnt/later rw shared:6 - autofs systemd-1 rw
34 22 0:50 / /run/user/1000 rw shared:7 - tmpfs tmpfs rw`)

func TestDriveIsTheClosestMount(t *testing.T) {
	for path, want := range map[string]string{
		"/mnt/videos/completed":         "/mnt/videos",
		"/mnt/videos-old/completed":     "/",
		"/home/alex/Videos":             "/",
		"/run/media/alex/My Drive/film": "/run/media/alex/My Drive",
		"/mnt/later/completed":          "/",
	} {
		if got := driveOf(path, sample); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}

func TestDriveMissing(t *testing.T) {
	for _, c := range []struct {
		recorded, current string
		want              bool
	}{
		{"/mnt/videos", "/mnt/videos", false},
		{"/mnt/videos", "/", true},
		{"/", "/", false},
		{"/", "/mnt/videos", false}, // a drive was added since
		{"/mnt/old", "/mnt/new", false},
		{"", "/", false},
	} {
		if got := DriveMissing(c.recorded, c.current); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestDrivesOffersEachRealDriveOnce(t *testing.T) {
	got := drivesIn(sample, "/home/alex", func(p string) (uint64, bool) {
		return map[string]uint64{"/mnt/videos": 9 << 40, "/run/media/alex/My Drive": 1 << 40}[p], true
	})
	if len(got) != 2 || got[0].Path != "/mnt/videos" || got[1].Path != "/run/media/alex/My Drive" {
		t.Errorf("got %+v", got)
	}
}
