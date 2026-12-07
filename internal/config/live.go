package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"gopkg.in/yaml.v3"
)

// Live is the configuration Warden runs with. The Settings page writes it
// back to warden.yaml (comments, order and unknown keys kept) and a change
// made in a terminal is picked up without a restart.
type Live struct {
	mu      sync.RWMutex
	cfg     Config
	locked  map[string]bool
	path    string
	environ []string
	started Config   // values that only take effect at start (listen, uid, gid)
	written [32]byte // hash of the last file Warden wrote itself
	lastErr error
	// saveMu serialises Save: read, change, write.
	saveMu sync.Mutex
}

// NewLive wraps a loaded configuration. environ is applied again on every
// save and reload.
func NewLive(l *Loaded, environ []string) *Live {
	return &Live{cfg: l.Config, locked: l.Locked, path: l.Path, environ: environ, started: l.Config}
}

// Get returns the current configuration.
func (l *Live) Get() Config {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.cfg
}

// Locked maps each dotted path forced by an environment variable to its name.
func (l *Live) Locked() map[string]string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make(map[string]string, len(l.locked))
	for p := range l.locked {
		out[p] = envNameOf(p)
	}
	return out
}

// LastError is the reason the last hand edit was refused (nil when the file
// on disk is the configuration in use).
func (l *Live) LastError() error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.lastErr
}

// RestartRequired reports whether a value that only applies at start changed.
func (l *Live) RestartRequired() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.cfg.Server.Listen != l.started.Server.Listen || l.cfg.Data != l.started.Data
}

// Save changes values (dotted path → value) in warden.yaml and applies them.
// Nothing is written when a value is invalid or forced by the environment.
func (l *Live) Save(changes map[string]any) error {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.mu.RLock()
	locked := l.locked
	l.mu.RUnlock()
	for p := range changes {
		if locked[p] {
			return &ValidationError{Path: p, Code: "locked", Env: envNameOf(p)}
		}
	}
	raw, err := os.ReadFile(l.path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	for p, v := range changes {
		if err := setPath(&doc, p, v); err != nil {
			return err
		}
	}
	out, err := encode(&doc)
	if err != nil {
		return err
	}
	out = restoreBlankLines(raw, out)
	cfg, newLocked, err := parse(out, l.environ)
	if err != nil {
		return err
	}
	if err := writeAtomic(l.path, out); err != nil {
		return err
	}
	l.mu.Lock()
	l.cfg, l.locked, l.written, l.lastErr = cfg, newLocked, sha256.Sum256(out), nil
	l.mu.Unlock()
	return nil
}

// reload reads warden.yaml again after a change on disk.
func (l *Live) reload() {
	raw, err := os.ReadFile(l.path)
	if err != nil {
		return // gone for a moment (editor swap): the next event reloads
	}
	sum := sha256.Sum256(raw)
	l.mu.RLock()
	own := bytes.Equal(sum[:], l.written[:])
	l.mu.RUnlock()
	if own {
		return
	}
	cfg, locked, err := parse(raw, l.environ)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.lastErr = err
		return
	}
	l.cfg, l.locked, l.lastErr = cfg, locked, nil
}

// Watch reloads warden.yaml when it changes, until ctx ends. The folder is
// watched, not the file: editors replace it by a rename. onError (optional)
// hears about a watcher that could not start.
func (l *Live) Watch(ctx context.Context, onError func(error)) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		if onError != nil {
			onError(err)
		}
		return
	}
	defer func() { _ = w.Close() }()
	if err := w.Add(filepath.Dir(l.path)); err != nil {
		if onError != nil {
			onError(err)
		}
		return
	}
	const settle = 200 * time.Millisecond
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if filepath.Base(ev.Name) == fileName && ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) != 0 {
				timer.Reset(settle)
			}
		case err, ok := <-w.Errors:
			if !ok {
				return
			}
			if onError != nil {
				onError(err)
			}
		case <-timer.C:
			l.reload()
		}
	}
}
