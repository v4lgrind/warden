//go:build integration

package servers_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/servers"
)

// TestWorldOptionsShapeTheGeneratedWorld: options chosen at creation reach the
// world Minecraft generates, and are fixed afterwards.
func TestWorldOptionsShapeTheGeneratedWorld(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	svc, eng, port, version := realEnv(t)
	off := ""
	v, err := svc.Create(ctx, servers.CreateInput{Name: "J3 Hardcore", Version: version, MemoryMB: 1536, Port: port, EULA: true,
		BackupSchedule: &off, World: map[string]string{"hardcore": "true", "level-seed": "20261203"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = eng.Remove(context.Background(), servers.ContainerName(v.ID)) })
	waitState(t, svc, v.ID, servers.StateOnline, 6*time.Minute)

	c, err := svc.GetConfig(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !c.WorldExists || c.Values["hardcore"] != "true" || c.Values["level-seed"] != "20261203" {
		t.Fatalf("worldExists=%v hardcore=%q seed=%q", c.WorldExists, c.Values["hardcore"], c.Values["level-seed"])
	}
	if !levelDatHardcore(t, filepath.Join(svc.DataDir, "servers", v.ID, "data", "world", "level.dat")) {
		t.Fatal("level.dat: the generated world is not hardcore")
	}
	if out, err := svc.Command(ctx, v.ID, "seed"); err != nil || !bytes.Contains([]byte(out), []byte("20261203")) {
		t.Fatalf("seed: %q %v", out, err)
	}
	_, err = svc.UpdateConfig(ctx, v.ID, map[string]string{"hardcore": "false"})
	var fe servers.FieldError
	if !errors.As(err, &fe) || fe.Code != "config.world_fixed" {
		t.Fatalf("changing hardcore on the existing world: %v", err)
	}
}

// levelDatHardcore reads the byte tag "hardcore" of an uncompressed NBT level.dat.
func levelDatHardcore(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	// TAG_Byte (1), name length 8, "hardcore", value.
	tag := append([]byte{1, 0, 8}, "hardcore"...)
	i := bytes.Index(b, tag)
	if i < 0 || i+len(tag) >= len(b) {
		t.Fatal("level.dat has no hardcore tag")
	}
	return b[i+len(tag)] == 1
}
