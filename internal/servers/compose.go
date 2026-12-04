package servers

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"warden/internal/docker"
)

func (s *Service) composePath(id string) string {
	return filepath.Join(s.serverDir(id), "compose.yaml")
}

// writeCompose keeps a readable copy of the container Warden just created
// (servers/<id>/compose.yaml, 0600: it holds the RCON password). Warden
// never reads it back.
func (s *Service) writeCompose(id string, spec docker.ContainerSpec) error {
	path := s.composePath(id)
	tmp, err := os.CreateTemp(filepath.Dir(path), ".compose-*.yaml")
	if err != nil {
		return err
	}
	_, err = tmp.Write(docker.ComposeYAML(id, spec, s.now()))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o600)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// Compose returns the server's compose.yaml, secrets hidden when masked.
// Servers created before it existed get one from their current settings.
func (s *Service) Compose(ctx context.Context, id string, masked bool) ([]byte, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(s.composePath(id))
	if errors.Is(err, fs.ErrNotExist) {
		image, rcon, err := s.imageAndRcon(ctx, sv)
		if err != nil {
			return nil, err
		}
		extra, err := s.modEnvFor(ctx, id)
		if err != nil {
			return nil, err
		}
		if err := s.writeCompose(id, s.spec(sv, image, rcon, extra)); err != nil {
			return nil, err
		}
		b, err = os.ReadFile(s.composePath(id))
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if masked {
		b = docker.MaskSecrets(b)
	}
	return b, nil
}
