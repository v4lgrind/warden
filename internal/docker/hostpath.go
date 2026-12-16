package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// HostPath returns where dir, as Warden sees it, lives on the Docker host.
// The daemon resolves the bind mounts of the server containers on the host,
// so when Warden runs in a container (./data mounted at /data) it must give
// host paths. Outside a container, dir already is one.
func HostPath(ctx context.Context, dir string) (string, error) {
	mountinfo, _ := os.ReadFile("/proc/self/mountinfo")
	self := containerID(string(mountinfo))
	if self == "" {
		if _, err := os.Stat("/.dockerenv"); errors.Is(err, os.ErrNotExist) {
			return dir, nil
		}
		// Docker sets the hostname to the container ID unless the compose overrides it.
		var err error
		if self, err = os.Hostname(); err != nil {
			return "", err
		}
	}
	c, err := client.New(client.FromEnv)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := c.ContainerInspect(ctx, self, client.ContainerInspectOptions{})
	if err != nil {
		return "", fmt.Errorf("cannot find Warden's own container %q: %w", self, err)
	}
	host, ok := hostPathFrom(res.Container.Mounts, dir)
	if !ok {
		return "", fmt.Errorf("%s is not mounted from a host folder: mount one there in compose", dir)
	}
	return host, nil
}

// The runtime bind-mounts /etc/hostname from a folder named after the container.
var hostnameMount = regexp.MustCompile(`containers/([0-9a-f]{64})/(?:userdata/)?hostname `)

// containerID reads this container's ID from /proc/self/mountinfo ("": not in a container).
func containerID(mountinfo string) string {
	if m := hostnameMount.FindStringSubmatch(mountinfo); m != nil {
		return m[1]
	}
	return ""
}

// hostPathFrom maps dir through the deepest host folder mounted over it.
func hostPathFrom(mounts []container.MountPoint, dir string) (string, bool) {
	dir = filepath.Clean(dir)
	best := -1
	var host string
	for _, m := range mounts {
		rel, err := filepath.Rel(m.Destination, dir)
		if m.Source == "" || err != nil || rel == ".." || strings.HasPrefix(rel, "../") || len(m.Destination) <= best {
			continue
		}
		best, host = len(m.Destination), filepath.Join(m.Source, rel)
	}
	return host, best >= 0
}
