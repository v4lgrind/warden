package docker

import (
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestHostPathFrom(t *testing.T) {
	mounts := []container.MountPoint{
		{Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock"},
		{Source: "/home/ana/warden/data", Destination: "/data"},
		{Source: "/srv", Destination: "/mnt/srv"},
	}
	cases := []struct{ dir, want string }{
		{"/data", "/home/ana/warden/data"},
		{"/data/", "/home/ana/warden/data"},
		{"/mnt/srv/warden", "/srv/warden"}, // a parent folder is mounted
	}
	for _, c := range cases {
		if got, ok := hostPathFrom(mounts, c.dir); !ok || got != c.want {
			t.Errorf("hostPathFrom(%q) = %q, %v; want %q", c.dir, got, ok, c.want)
		}
	}
	for _, dir := range []string{"/data2", "/srv/warden", "/"} {
		if got, ok := hostPathFrom(mounts, dir); ok {
			t.Errorf("hostPathFrom(%q) = %q; want no mount", dir, got)
		}
	}
}

func TestHostPathFromDeepestAndNamed(t *testing.T) {
	mounts := []container.MountPoint{
		{Source: "/home/ana/warden/data", Destination: "/data"},
		{Source: "/big/backups", Destination: "/data/backups"},
		{Source: "", Destination: "/scratch"}, // tmpfs: no host folder
	}
	if got, _ := hostPathFrom(mounts, "/data/backups/x"); got != "/big/backups/x" {
		t.Errorf("deepest mount: got %q", got)
	}
	if got, _ := hostPathFrom(mounts, "/data"); got != "/home/ana/warden/data" {
		t.Errorf("/data: got %q", got)
	}
	if got, ok := hostPathFrom(mounts, "/scratch"); ok {
		t.Errorf("tmpfs: got %q", got)
	}
}

func TestContainerID(t *testing.T) {
	id := "ed08481375838151332e94d8afdfdb5350558e9fab3e556352ace8a98d7c22d4"
	docker := "490 190 8:1 /var/lib/docker/containers/" + id + "/hostname /etc/hostname rw,relatime - ext4 /dev/sda1 rw\n"
	podman := "12 3 0:4 /containers/storage/overlay-containers/" + id + "/userdata/hostname /etc/hostname rw - tmpfs tmpfs rw\n"
	host := "22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n"
	for name, c := range map[string]struct{ in, want string }{
		"docker": {"1 0 0:1 / / rw - overlay overlay rw\n" + docker, id},
		"podman": {podman, id},
		"host":   {host, ""},
	} {
		if got := containerID(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
