package docker_test

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"warden/internal/docker"
)

func TestComposeMatchesSpec(t *testing.T) {
	spec := docker.ContainerSpec{
		Name: "warden-survie", Image: "itzg/minecraft-server:java25",
		Env:      map[string]string{"VERSION": "26.3", "EULA": "TRUE", "ENABLE_RCON": "true", "MODRINTH_PROJECTS": "sodium,lithium", "MEMORY": "2048M"},
		Labels:   map[string]string{"warden.managed": "true", "warden.server": "survie"},
		HostPort: 25566, ContainerPort: 25565, DataDir: "/srv/warden/servers/survie/data", DownloadsDir: "/srv/warden/servers/survie/downloads",
		MemoryLimitMB: 2560,
		Health:        &docker.HealthSpec{Cmd: []string{"CMD-SHELL", "mc-health"}, Interval: 5 * time.Second, StartPeriod: 300 * time.Second, Retries: 3},
	}
	out := docker.ComposeYAML("survie", spec, time.Date(2026, 12, 4, 15, 2, 0, 0, time.UTC))
	if !strings.HasPrefix(string(out), "# ") || !strings.Contains(string(out), "docker compose up -d") {
		t.Fatalf("header missing:\n%s", out)
	}
	var doc struct {
		Services map[string]struct {
			Image         string            `yaml:"image"`
			Restart       string            `yaml:"restart"`
			ContainerName string            `yaml:"container_name"`
			Environment   map[string]string `yaml:"environment"`
			Ports         []string          `yaml:"ports"`
			Volumes       []string          `yaml:"volumes"`
			MemLimit      string            `yaml:"mem_limit"`
			PidsLimit     int               `yaml:"pids_limit"`
			SecurityOpt   []string          `yaml:"security_opt"`
			CapDrop       []string          `yaml:"cap_drop"`
			CapAdd        []string          `yaml:"cap_add"`
			Labels        map[string]string `yaml:"labels"`
			Healthcheck   struct {
				Test        []string `yaml:"test"`
				Interval    string   `yaml:"interval"`
				StartPeriod string   `yaml:"start_period"`
				Retries     int      `yaml:"retries"`
			} `yaml:"healthcheck"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, out)
	}
	s, ok := doc.Services["survie"]
	if !ok || len(doc.Services) != 1 {
		t.Fatalf("services = %v", doc.Services)
	}
	if s.Image != spec.Image || s.Restart != "no" || s.MemLimit != "2560m" || len(s.Environment) != len(spec.Env) ||
		s.Environment["ENABLE_RCON"] != "true" || s.Environment["MODRINTH_PROJECTS"] != "sodium,lithium" {
		t.Fatalf("service = %+v", s)
	}
	if len(s.Ports) != 1 || s.Ports[0] != "25566:25565" {
		t.Fatalf("ports = %v", s.Ports)
	}
	if len(s.Volumes) != 2 || s.Volumes[0] != "/srv/warden/servers/survie/data:/data" || s.Volumes[1] != "/srv/warden/servers/survie/downloads:/downloads" {
		t.Fatalf("volumes = %v", s.Volumes)
	}
	h := s.Healthcheck
	if strings.Join(h.Test, " ") != "CMD-SHELL mc-health" || h.Interval != "5s" || h.StartPeriod != "300s" || h.Retries != 3 {
		t.Fatalf("healthcheck = %+v", h)
	}
	if s.PidsLimit != 4096 || strings.Join(s.SecurityOpt, ",") != "no-new-privileges:true" || strings.Join(s.CapDrop, ",") != "ALL" || len(s.CapAdd) != 6 {
		t.Fatalf("restrictions = %+v", s)
	}
	// Run outside Warden: no Warden container name or labels to collide with.
	if s.ContainerName != "" || len(s.Labels) != 0 {
		t.Fatalf("name=%q labels=%v", s.ContainerName, s.Labels)
	}
	// Deterministic.
	if string(out) != string(docker.ComposeYAML("survie", spec, time.Date(2026, 12, 4, 15, 2, 0, 0, time.UTC))) {
		t.Fatal("not deterministic")
	}
}

func TestComposeMasksSecrets(t *testing.T) {
	spec := docker.ContainerSpec{Image: "i", Env: map[string]string{"RCON_PASSWORD": "s3cret", "CF_API_KEY": "k3y", "VERSION": "26.3"}, DataDir: "/d"}
	out := string(docker.MaskSecrets(docker.ComposeYAML("x", spec, time.Now())))
	if strings.Contains(out, "s3cret") || strings.Contains(out, "k3y") || !strings.Contains(out, "26.3") || strings.Count(out, "••••••••") != 2 {
		t.Fatalf("masked:\n%s", out)
	}
}
