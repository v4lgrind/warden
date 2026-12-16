package main

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

// dockerSocket is the socket the compose file mounts.
// shortcut: ignores DOCKER_HOST, fine while the image is only run with that mount.
const dockerSocket = "/var/run/docker.sock"

// dropRoot lets the image start as root, join the group owning the Docker
// socket (its number differs per host, so the compose file cannot name it),
// then run as WARDEN_DATA_UID:WARDEN_DATA_GID (default 1000), the owner of the
// server files. Started as another user, Warden keeps it. 0 keeps root, for
// rootless Docker where root in the container is the host user.
func dropRoot(environ []string) error {
	if os.Getuid() != 0 {
		return nil
	}
	uid, err := idFrom(environ, "WARDEN_DATA_UID")
	if err != nil {
		return err
	}
	gid, err := idFrom(environ, "WARDEN_DATA_GID")
	if err != nil {
		return err
	}
	var groups []int
	if st, err := os.Stat(dockerSocket); err == nil {
		groups = append(groups, int(st.Sys().(*syscall.Stat_t).Gid))
		if groups[0] == 0 {
			fmt.Fprintln(os.Stderr, "the Docker socket belongs to group root: Warden joins it")
		}
	}
	// Order matters: groups and gid can only be changed while still root.
	if err := syscall.Setgroups(groups); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid: %w", err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid: %w", err)
	}
	return nil
}

func idFrom(environ []string, key string) (int, error) {
	v := lookup(environ, key)
	if v == "" {
		return 1000, nil
	}
	id, err := strconv.Atoi(v)
	if err != nil || id < 0 {
		return 0, fmt.Errorf("%s must be a user or group number, got %q", key, v)
	}
	return id, nil
}
