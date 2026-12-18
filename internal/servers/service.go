package servers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/singleflight"

	"warden/internal/audit"
	"warden/internal/config"
	"warden/internal/docker"
	"warden/internal/imagelog"
	"warden/internal/mcversions"
	"warden/internal/modrinth"
	"warden/internal/mojang"
)

const (
	containerPort = 25565
	stopTimeout   = 70 * time.Second // itzg waits STOP_DURATION=60s for a clean save
	playersTTL    = 10 * time.Second
	maxNameLen    = 40
	minMemoryMB   = 512
	maxMemoryMB   = 65536
)

var (
	ErrNotFound   = errors.New("servers: not found")
	ErrNotRunning = errors.New("servers: server not running")
	// ErrBusy: the server is starting or stopping; the action has to wait.
	ErrBusy = errors.New("servers: server is starting or stopping")
)

// FieldError is a validation error tied to a form field.
type FieldError struct{ Field, Code string }

func (e FieldError) Error() string { return e.Field + ": " + e.Code }

// Server is a persisted server definition.
type Server struct {
	ID, Name, Type, MCVersion string
	Port, MemoryMB            int
	CreatedAt                 time.Time
	LastError                 string
	// DesiredState is what the admin asked for last: "running", "stopped" or
	// "" (unknown, servers created before J3 until the first reconciliation).
	DesiredState string
	// Autostart: start the server when Warden (or the machine) starts.
	Autostart bool
	// CrashAttempts counts automatic restarts since the server was last stable.
	CrashAttempts  int
	BackupSchedule string // cron spec, "" = disabled
	BackupKeep     int
	// LogAlert: errors were flagged in the logs since the admin last opened them.
	LogAlert bool
	// Pack: the modpack a "modpack" server runs (nil otherwise).
	Pack *PackInfo
}

// View is a server plus its live state.
type View struct {
	Server
	State string
	Crash string // stable code when State is crashed
	// NeedsRestart is true when the configuration changed after the running server started.
	NeedsRestart bool
	// PendingChanges names what changed since the running server started,
	// oldest first: "props.<key>", "paper.<key>" or "file.<path>".
	PendingChanges []string
	Players        *Players
	Since          time.Time
	// LastCrash is the crash the admin has not acknowledged yet (nil: none).
	LastCrash *CrashNotice
	// ImageFailure: the image could not get a mod (State is crashed, Crash "image:<code>").
	ImageFailure *imagelog.Failure
	// VersionChange: the last version change, while it can be undone (nil otherwise).
	VersionChange *VersionChange
	// Mods: loader and mod count for the cards (nil for vanilla).
	Mods *ModsSummary
	// Memory in use, filled by List for running servers (nil: unknown).
	Memory *MemoryUsage
}

// MemoryUsage is the memory a running server uses, in MB.
type MemoryUsage struct{ UsedMB, LimitMB int }

// CrashNotice is a crash shown on the server page until the admin marks it seen.
type CrashNotice struct {
	EventID int64
	At      time.Time
	Cause   string
}

// CreateInput is what the create form sends.
type CreateInput struct {
	Name, Version string
	Type          string // vanilla (default), paper, fabric, neoforge
	MemoryMB      int
	Port          int // 0 picks the first free port
	EULA          bool
	// BackupSchedule: nil keeps the default (every night at 4:00), "" disables.
	BackupSchedule *string
	// BackupKeep: automatic backups kept (0: defaults.backup_retention).
	BackupKeep int
	// World: options of the world generated at the first start
	// (keys of WorldOptions → server.properties values).
	World map[string]string
	// Pack: the modpack of a "modpack" server (its Minecraft version comes from it).
	Pack *PackInput
}

// Service runs Minecraft servers.
type Service struct {
	DB      *sql.DB
	Engine  docker.Engine
	Catalog *mcversions.Catalog
	Config  *config.Live
	DataDir string
	// HostDataDir is DataDir as the Docker host sees it, for bind mounts ("": the same).
	HostDataDir string
	Audit       *audit.Recorder
	Now         func() time.Time
	// PullTimeout bounds an image pull (default 15 minutes).
	PullTimeout time.Duration
	// Mojang resolves player names for list edits on stopped servers (nil: public API).
	Mojang *mojang.Client
	// Modrinth searches mods and reads modpack versions (nil: public API).
	Modrinth *modrinth.Client
	// CurseForgeURL is CurseForge's API ("" → https://api.curseforge.com).
	CurseForgeURL string
	// Delay waits before an automatic restart (default time.After). Tests make it instant.
	Delay func(time.Duration) <-chan time.Time
	// SweepEvery is how often the supervisor checks every server (default 30 s).
	SweepEvery time.Duration
	// VitalsEvery is how often a watched server is measured (default 2 s).
	VitalsEvery time.Duration
	// LogFlushAfter: a log quiet this long ends the entry in progress (default 2 s).
	LogFlushAfter time.Duration
	// Location is the time zone of backup schedules (default time.Local).
	Location *time.Location
	// DiskUsage reports free and total bytes of a path (default: statfs).
	DiskUsage func(path string) (free, total uint64, err error)

	mu          sync.Mutex
	modsMu      sync.Mutex // one change of a mod list at a time
	transitions map[string]string
	players     map[string]cachedPlayers
	online      map[string]cachedOnline
	// onlineFlight shares one in-progress reading of who is online per server.
	onlineFlight singleflight.Group
	packFlight   singleflight.Group // reads of a modpack's content
	packFailed   sync.Map           // server id → packFailure: not retried at once
	patternGen   map[string]int     // bumped when a server's alert patterns change
	taskRuns     map[string]bool    // scheduled task slots being run (task id @ slot)
	ops          map[string]*job
	jobs         sync.WaitGroup
	watches      map[string]*watch    // crash policy memory, per server
	expected     map[string]time.Time // stop asked for, until this time
	vitals       map[string]*vitalsHub
	logWatchers  map[string]*logWatcher
	backupBusy   map[string]bool
	// schedBusy: when the scheduler first found a due server busy. Only the
	// scheduler goroutine touches it.
	schedBusy map[string]time.Time
}

// job is the one background operation (provision, start, stop, restart) a
// server may have at a time. A new operation cancels and waits for the
// previous one, so a Delete or Stop can never be overtaken by a slow pull.
type job struct {
	cancel context.CancelFunc
	done   chan struct{}
}

const defaultPullTimeout = 15 * time.Minute

type cachedPlayers struct {
	p  Players
	at time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Wait blocks until background operations (pull, start, stop) finish. Tests use it.
func (s *Service) Wait() { s.jobs.Wait() }

// ContainerName is the Docker container name of a server.
func ContainerName(id string) string { return "warden-" + id }

func containerName(id string) string { return ContainerName(id) }

func (s *Service) serverDir(id string) string { return filepath.Join(s.DataDir, "servers", id) }

// hostPath turns a path under DataDir into the one the Docker host mounts.
// shortcut: assumes one mount covers all of DataDir; resolve each path through
// docker.HostPath if someone mounts servers/ from another folder.
func (s *Service) hostPath(p string) string {
	if s.HostDataDir == "" || p == "" {
		return p
	}
	rel, _ := filepath.Rel(s.DataDir, p)
	return filepath.Join(s.HostDataDir, rel)
}

func (s *Service) setTransition(id, t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.transitions == nil {
		s.transitions = map[string]string{}
	}
	if t == "" {
		delete(s.transitions, id)
	} else {
		s.transitions[id] = t
	}
}

func (s *Service) transition(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.transitions[id]
}

func (s *Service) record(ctx context.Context, action, target string, details map[string]any) {
	_ = s.Audit.Record(ctx, audit.ActorFrom(ctx), action, target, details)
}

// cancelJob cancels the server's running operation, if any, and waits for it.
func (s *Service) cancelJob(id string) {
	s.mu.Lock()
	j := s.ops[id]
	s.mu.Unlock()
	if j != nil {
		j.cancel()
		<-j.done
	}
}

// runJob replaces the server's operation with f, shown meanwhile as transition.
// f runs detached from the request (tracked by Wait) and is cancelled if
// another operation for the same server starts.
func (s *Service) runJob(id, transition string, f func(ctx context.Context)) {
	s.cancelJob(id)
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if s.ops == nil {
		s.ops = map[string]*job{}
	}
	s.ops[id] = j
	s.mu.Unlock()
	s.setTransition(id, transition)
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer close(j.done)
		defer cancel()
		f(ctx)
		s.mu.Lock()
		if s.ops[id] == j {
			delete(s.ops, id)
			delete(s.transitions, id)
		}
		s.mu.Unlock()
	}()
}

// ---- reads ----

const selectServer = `SELECT id, name, type, mc_version, port, memory_mb, created_at, COALESCE(last_error, ''),
	COALESCE(desired_state, ''), autostart, crash_attempts, backup_schedule, backup_keep,
	logs_alert_at IS NOT NULL, COALESCE(pack, '') FROM servers`

func scanServer(row interface{ Scan(...any) error }) (Server, error) {
	var sv Server
	var created, pack string
	if err := row.Scan(&sv.ID, &sv.Name, &sv.Type, &sv.MCVersion, &sv.Port, &sv.MemoryMB, &created, &sv.LastError,
		&sv.DesiredState, &sv.Autostart, &sv.CrashAttempts, &sv.BackupSchedule, &sv.BackupKeep, &sv.LogAlert, &pack); err != nil {
		return Server{}, err
	}
	if pack != "" {
		sv.Pack = &PackInfo{}
		if err := json.Unmarshal([]byte(pack), sv.Pack); err != nil {
			sv.Pack = nil
		}
	}
	sv.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return sv, nil
}

func (s *Service) load(ctx context.Context, id string) (Server, error) {
	sv, err := scanServer(s.DB.QueryRowContext(ctx, selectServer+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, ErrNotFound
	}
	return sv, err
}

func (s *Service) view(ctx context.Context, sv Server) (View, error) {
	tr := s.transition(sv.ID)
	st, err := s.Engine.Inspect(ctx, containerName(sv.ID))
	if err != nil {
		return View{}, err
	}
	h := s.hints(ctx, sv, st, tr)
	v := View{Server: sv, State: DeriveState(st, h)}
	if v.State == StateCrashed {
		v.Crash = CrashReason(st, sv.LastError)
	}
	switch {
	case v.State == StateUnresponsive:
		v.Since = s.unhealthySince(sv.ID, st.StartedAt)
	case st.Running:
		v.Since = st.StartedAt
	case !st.FinishedAt.IsZero():
		v.Since = st.FinishedAt
	default:
		v.Since = sv.CreatedAt
	}
	if v.State == StateOnline {
		v.Players = s.playersOf(ctx, sv.ID)
	}
	v.LastCrash = s.lastCrash(ctx, sv.ID)
	v.ImageFailure = s.imageFailure(ctx, sv)
	v.VersionChange, _ = s.LastVersionChange(ctx, sv.ID)
	v.Mods = s.modsSummary(ctx, sv)
	if st.Running {
		if changed := s.configChangedAt(ctx, sv.ID); !changed.IsZero() && changed.After(st.StartedAt) {
			v.NeedsRestart = true
			v.PendingChanges = s.pendingSince(ctx, sv.ID, st.StartedAt)
		}
	}
	return v, nil
}

func (s *Service) playersOf(ctx context.Context, id string) *Players {
	s.mu.Lock()
	c, ok := s.players[id]
	s.mu.Unlock()
	if ok && s.now().Sub(c.at) < playersTTL {
		return &c.p
	}
	out, err := s.Engine.Exec(ctx, containerName(id), "rcon-cli", "--", "list")
	if err != nil {
		return nil
	}
	p, ok := ParseList(out)
	if !ok {
		return nil
	}
	s.mu.Lock()
	if s.players == nil {
		s.players = map[string]cachedPlayers{}
	}
	s.players[id] = cachedPlayers{p: p, at: s.now()}
	s.mu.Unlock()
	return &p
}

// List returns every server with its live state, by name.
func (s *Service) List(ctx context.Context) ([]View, error) {
	rows, err := s.DB.QueryContext(ctx, selectServer+` ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var all []Server
	for rows.Next() {
		sv, err := scanServer(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		all = append(all, sv)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	views := make([]View, 0, len(all))
	for _, sv := range all {
		v, err := s.view(ctx, sv)
		if err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	s.fillMemory(ctx, views)
	return views, nil
}

// fillMemory reads the memory of running servers in parallel, 2 s at most.
func (s *Service) fillMemory(ctx context.Context, views []View) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range views {
		switch views[i].State {
		case StateOnline, StateStarting, StateUnresponsive:
		default:
			continue
		}
		wg.Add(1)
		go func(v *View) {
			defer wg.Done()
			if used, limit, err := s.Engine.MemoryUsage(ctx, containerName(v.ID)); err == nil {
				v.Memory = &MemoryUsage{UsedMB: used, LimitMB: limit}
			}
		}(&views[i])
	}
	wg.Wait()
}

// Get returns one server with its live state.
func (s *Service) Get(ctx context.Context, id string) (View, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, sv)
}

// Defaults returns the memory defaults per type and the first free port.
func (s *Service) Defaults(ctx context.Context) (map[string]int, int, error) {
	port, err := s.freePort(ctx)
	return s.Config.Get().Defaults.MemoryMB, port, err
}

// heldPorts returns the host ports published by containers that are not this
// Warden's servers, warden.managed ones included: a label says nothing about
// which database a container belongs to.
func (s *Service) heldPorts(ctx context.Context) (map[int]bool, error) {
	published, err := s.Engine.PublishedPorts(ctx)
	if err != nil {
		return nil, err
	}
	own := map[string]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM servers`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		own[containerName(id)] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	held := map[int]bool{}
	for p, name := range published {
		if !own[name] {
			held[p] = true
		}
	}
	return held, nil
}

func (s *Service) freePort(ctx context.Context) (int, error) {
	used := map[int]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT port FROM servers`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var p int
		_ = rows.Scan(&p)
		used[p] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}
	held, err := s.heldPorts(ctx)
	if err != nil {
		return 0, err
	}
	for p := range held {
		used[p] = true
	}
	for p := s.Config.Get().Ports.Min; p <= s.Config.Get().Ports.Max; p++ {
		if !used[p] {
			return p, nil
		}
	}
	return 0, FieldError{"port", "no_free_port"}
}

// ---- lifecycle ----

// Create validates the input, records the server and starts it in the
// background (image pull, container creation, start). Failures in the
// background show up as a crashed state with a cause.
func (s *Service) Create(ctx context.Context, in CreateInput) (View, error) {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "":
		return View{}, FieldError{"name", "name_required"}
	case utf8.RuneCountInString(in.Name) > maxNameLen:
		return View{}, FieldError{"name", "name_too_long"}
	}
	if in.Type == "" {
		in.Type = "vanilla"
	}
	var pack PackInfo
	var stagedPack string
	if in.Type == "modpack" {
		var err error
		if pack, in.Version, stagedPack, err = s.resolvePack(ctx, in.Pack); err != nil {
			return View{}, err
		}
	} else if !slices.Contains(mcversions.ServerTypes, in.Type) {
		return View{}, FieldError{"type", "type_invalid"}
	}
	versionField := "version"
	if in.Type == "modpack" {
		versionField = "pack.mcVersion"
	}
	if in.MemoryMB == 0 {
		in.MemoryMB = s.Config.Get().Defaults.MemoryMB[in.Type]
	}
	if in.Type != "vanilla" && in.Type != "modpack" {
		// The loader must support this Minecraft version (stable builds only).
		_, supported, err := s.Catalog.ListFor(ctx, in.Type, false)
		if err != nil {
			return View{}, fmt.Errorf("version catalog: %w", err)
		}
		if !slices.ContainsFunc(supported, func(v mcversions.Version) bool { return v.ID == in.Version }) {
			return View{}, FieldError{"version", "version_unknown"}
		}
	}
	javaMajor, err := s.Catalog.JavaMajor(ctx, in.Version)
	if errors.Is(err, mcversions.ErrUnknownVersion) {
		return View{}, FieldError{versionField, "version_unknown"}
	}
	if err != nil {
		return View{}, fmt.Errorf("version catalog: %w", err)
	}
	if in.MemoryMB < minMemoryMB || in.MemoryMB > maxMemoryMB {
		return View{}, FieldError{"memoryMb", "memory_invalid"}
	}
	if in.Port == 0 {
		if in.Port, err = s.freePort(ctx); err != nil {
			return View{}, err
		}
	}
	if in.Port < s.Config.Get().Ports.Min || in.Port > s.Config.Get().Ports.Max {
		return View{}, FieldError{"port", "port_out_of_range"}
	}
	// Another container (another program, another Warden) holds this port.
	held, err := s.heldPorts(ctx)
	if err != nil {
		return View{}, err
	}
	if held[in.Port] {
		return View{}, FieldError{"port", "port_taken"}
	}
	if !in.EULA {
		return View{}, FieldError{"eula", "eula_required"}
	}
	schedule, keep := DefaultBackupSchedule, in.BackupKeep
	if in.BackupSchedule != nil {
		schedule = *in.BackupSchedule
	}
	if keep == 0 {
		keep = s.Config.Get().Defaults.BackupRetention
	}
	if keep == 0 {
		keep = defaultBackupKeep
	}
	if err := ValidateSchedule(schedule, keep); err != nil {
		var fe FieldError
		if errors.As(err, &fe) {
			fe.Field = map[string]string{"spec": "backupSchedule", "keep": "backupKeep"}[fe.Field]
			return View{}, fe
		}
		return View{}, err
	}

	world, err := worldProperties(in.Version, in.World)
	if err != nil {
		return View{}, err
	}

	pw := make([]byte, 32)
	if _, err := rand.Read(pw); err != nil {
		return View{}, err
	}
	sv := Server{Name: in.Name, Type: in.Type, MCVersion: in.Version, Port: in.Port, MemoryMB: in.MemoryMB, CreatedAt: s.now().UTC(),
		BackupSchedule: schedule, BackupKeep: keep}
	rcon := hex.EncodeToString(pw)
	if sv.ID, err = s.insert(ctx, sv, rcon); err != nil {
		return View{}, err
	}
	if err := os.MkdirAll(filepath.Join(s.serverDir(sv.ID), "data"), 0o755); err != nil {
		return View{}, err
	}
	if world != nil {
		if err := s.writeWorldOptions(sv.ID, world); err != nil {
			return View{}, err
		}
	}
	if in.Type == "modpack" {
		if err := s.installPack(sv.ID, &pack, stagedPack); err != nil {
			return View{}, err
		}
		b, _ := json.Marshal(pack)
		if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET pack = ? WHERE id = ?`, string(b), sv.ID); err != nil {
			return View{}, err
		}
		sv.Pack = &pack
	}
	s.record(ctx, "server.create", sv.ID, map[string]any{"name": sv.Name, "version": sv.MCVersion, "port": sv.Port, "memoryMb": sv.MemoryMB})

	// Never take over a container left by an earlier server with the same id.
	if err := s.Engine.Remove(ctx, containerName(sv.ID)); err != nil {
		return View{}, err
	}
	image := mcversions.ImageFor(javaMajor)
	if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET image = ? WHERE id = ?`, image, sv.ID); err != nil {
		return View{}, err
	}
	s.runJob(sv.ID, StateStarting, func(bg context.Context) { s.provisionAndStart(bg, sv, image, rcon) })
	return s.Get(ctx, sv.ID)
}

// insert stores the server under a unique slug derived from its name.
func (s *Service) insert(ctx context.Context, sv Server, rcon string) (string, error) {
	base := Slugify(sv.Name)
	for n := 1; n < 100; n++ {
		id := base
		if n > 1 {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		if s.idHasBackups(ctx, id) {
			continue // a deleted server's id: its archives must stay its own
		}
		_, err := s.DB.ExecContext(ctx,
			`INSERT INTO servers(id, name, type, mc_version, port, memory_mb, rcon_password, created_at, desired_state,
				backup_schedule, backup_keep, backup_last_slot, mods_pinned) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'running', ?, ?, ?, 1)`,
			id, sv.Name, sv.Type, sv.MCVersion, sv.Port, sv.MemoryMB, rcon, sv.CreatedAt.Format(time.RFC3339Nano),
			sv.BackupSchedule, sv.BackupKeep, sv.CreatedAt.Format(time.RFC3339Nano))
		if err == nil {
			return id, nil
		}
		msg := err.Error()
		switch {
		case strings.Contains(msg, "servers.name"):
			return "", FieldError{"name", "name_taken"}
		case strings.Contains(msg, "servers.port"):
			return "", FieldError{"port", "port_taken"}
		case strings.Contains(msg, "servers.id"):
			// Same slug from a different name ("Créatif" vs "Creatif"): try the next suffix.
			continue
		default:
			return "", err
		}
	}
	return "", FieldError{"name", "name_taken"}
}

// idHasBackups reports whether backups (rows or files) still carry this id,
// as a deleted server's do.
func (s *Service) idHasBackups(ctx context.Context, id string) bool {
	var one int
	if s.DB.QueryRowContext(ctx, `SELECT 1 FROM backups WHERE server_id = ? LIMIT 1`, id).Scan(&one) == nil {
		return true
	}
	_, err := os.Stat(filepath.Join(s.backupsDir(), id))
	return err == nil
}

// spec is the container Warden asks Docker for; extra adds image variables
// (the requested mods).
func (s *Service) spec(sv Server, image, rcon string, extra map[string]string) docker.ContainerSpec {
	env := map[string]string{
		"EULA": "TRUE", "TYPE": strings.ToUpper(sv.Type), "VERSION": sv.MCVersion,
		"MEMORY":      strconv.Itoa(sv.MemoryMB) + "M",
		"UID":         strconv.Itoa(s.Config.Get().Data.UID),
		"GID":         strconv.Itoa(s.Config.Get().Data.GID),
		"ENABLE_RCON": "true", "RCON_PASSWORD": rcon,
	}
	var downloads string
	if sv.Pack != nil {
		delete(env, "VERSION") // the pack decides
		maps.Copy(env, packEnv(*sv.Pack))
		downloads = s.downloadsDir(sv.ID)
	}
	if key := s.Config.Get().CurseForge.APIKey; key != "" {
		env["CF_API_KEY"] = key
	}
	maps.Copy(env, extra)
	return docker.ContainerSpec{
		DownloadsDir:  s.hostPath(downloads),
		Name:          containerName(sv.ID),
		Image:         image,
		Env:           env,
		Labels:        map[string]string{"warden.managed": "true", "warden.server": sv.ID},
		HostPort:      sv.Port,
		ContainerPort: containerPort,
		DataDir:       s.hostPath(filepath.Join(s.serverDir(sv.ID), "data")),
		MemoryLimitMB: sv.MemoryMB * 5 / 4,
		Health: &docker.HealthSpec{
			Cmd: []string{"CMD-SHELL", healthCmd}, Interval: 5 * time.Second,
			StartPeriod: 300 * time.Second, Retries: 3,
		},
	}
}

// healthCmd asks RCON when the settings make Minecraft ignore the status ping
// mc-health sends: the server would never be seen online.
const healthCmd = `mc-health || { grep -qE '^(enable-status=false|allowed-connection-ids=.)' /data/server.properties && rcon-cli list >/dev/null; }`

func (s *Service) setLastError(ctx context.Context, id, code string) {
	var v any
	if code != "" {
		v = code
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET last_error = ? WHERE id = ?`, v, id)
}

// setDesired records what the admin asked for. Asking to run also gives the
// automatic restarts a fresh count.
func (s *Service) setDesired(ctx context.Context, id, state string) {
	q := `UPDATE servers SET desired_state = ? WHERE id = ?`
	if state == "running" {
		q = `UPDATE servers SET desired_state = ?, crash_attempts = 0 WHERE id = ?`
	}
	_, _ = s.DB.ExecContext(ctx, q, state, id)
}

// stillWanted reports whether the operation should go on: not cancelled by a
// newer operation and the server not deleted meanwhile.
func (s *Service) stillWanted(ctx context.Context, id string) bool {
	if ctx.Err() != nil {
		return false
	}
	_, err := s.load(ctx, id)
	return err == nil
}

// provisionAndStart pulls the image, creates the container if needed and
// starts it. It stops quietly when cancelled (Stop, Restart or Delete won).
func (s *Service) provisionAndStart(ctx context.Context, sv Server, image, rcon string) {
	st, err := s.Engine.Inspect(ctx, containerName(sv.ID))
	if err != nil {
		if ctx.Err() == nil {
			s.setLastError(ctx, sv.ID, "docker_error")
		}
		return
	}
	if !st.Running {
		s.modsBackupBeforeStart(ctx, sv)
	}
	if st.Exists && !st.Running && (!st.Hardened || s.recreatePending(ctx, sv.ID)) {
		// The memory changed, or an older Warden made it without today's
		// restrictions: the container is rebuilt, the data folder stays.
		if err := s.Engine.Remove(ctx, containerName(sv.ID)); err != nil {
			s.setLastError(ctx, sv.ID, "docker_error")
			return
		}
		st.Exists = false
	}
	if !st.Exists {
		timeout := s.PullTimeout
		if timeout == 0 {
			timeout = defaultPullTimeout
		}
		pullCtx, cancel := context.WithTimeout(ctx, timeout)
		err := s.Engine.EnsureImage(pullCtx, image)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.setLastError(ctx, sv.ID, "image_pull_failed")
			return
		}
		if !s.stillWanted(ctx, sv.ID) {
			return
		}
		// The pack as the container is made from it: an exclusion made meanwhile is for the next start.
		var packNow sql.NullString
		_ = s.DB.QueryRowContext(ctx, `SELECT pack FROM servers WHERE id = ?`, sv.ID).Scan(&packNow)
		extra, err := s.modEnvFor(ctx, sv.ID)
		if err != nil {
			s.setLastError(ctx, sv.ID, "create_failed")
			return
		}
		spec := s.spec(sv, image, rcon, extra)
		// Made here, so Docker does not create it as root.
		if spec.DownloadsDir != "" { // spec holds the host path: make it through Warden's own
			if err := os.MkdirAll(s.downloadsDir(sv.ID), 0o755); err != nil {
				s.setLastError(ctx, sv.ID, "create_failed")
				return
			}
		}
		if err := s.Engine.Create(ctx, spec); err != nil {
			s.setLastError(ctx, sv.ID, "create_failed")
			return
		}
		if err := s.writeCompose(sv.ID, spec); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "compose.yaml %s: %v\n", sv.ID, err)
		}
		_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET recreate_pending = 0 WHERE id = ? AND pack IS ?`, sv.ID, packNow)
		if spec.Env["CF_FORCE_SYNCHRONIZE"] != "" || spec.Env["MODRINTH_FORCE_SYNCHRONIZE"] != "" {
			s.packSyncContainer(ctx, sv.ID, packNow)
		}
	}
	if !s.stillWanted(ctx, sv.ID) {
		return
	}
	switch err := s.Engine.Start(ctx, containerName(sv.ID)); {
	case errors.Is(err, docker.ErrPortInUse):
		s.setLastError(ctx, sv.ID, "port_in_use")
	case err != nil:
		s.setLastError(ctx, sv.ID, "start_failed")
	default:
		s.setLastError(ctx, sv.ID, "")
	}
}

// imageAndRcon returns the image recorded at creation (falling back to the
// catalog for servers created before it was recorded) and the RCON password.
func (s *Service) imageAndRcon(ctx context.Context, sv Server) (string, string, error) {
	var rcon string
	var image sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT rcon_password, image FROM servers WHERE id = ?`, sv.ID).Scan(&rcon, &image); err != nil {
		return "", "", err
	}
	if image.Valid && image.String != "" {
		return image.String, rcon, nil
	}
	major, err := s.Catalog.JavaMajor(ctx, sv.MCVersion)
	if err != nil {
		return "", "", err
	}
	return mcversions.ImageFor(major), rcon, nil
}

// Start starts a stopped or crashed server, recreating its container if needed.
func (s *Service) Start(ctx context.Context, id string) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	if err := s.checkNotBackingUp(id); err != nil {
		return err
	}
	s.setDesired(ctx, id, "running")
	s.record(ctx, "server.start", id, nil)
	return s.launch(ctx, id)
}

// Stop stops a server gracefully in the background.
func (s *Service) Stop(ctx context.Context, id string) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	if err := s.checkNotBackingUp(id); err != nil {
		return err
	}
	s.setDesired(ctx, id, "stopped")
	s.record(ctx, "server.stop", id, nil)
	s.runJob(id, StateStopping, func(bg context.Context) {
		// Stopping must complete even if another operation is queued behind it.
		s.expectStop(id)
		_ = s.Engine.Stop(context.WithoutCancel(bg), containerName(id), stopTimeout)
	})
	return nil
}

// Restart stops then starts a server in the background.
func (s *Service) Restart(ctx context.Context, id string) error { return s.restart(ctx, id, true) }

// restart is Restart; audited is false when Warden restarts on its own
// (a scheduled task), which is not an admin action.
func (s *Service) restart(ctx context.Context, id string, audited bool) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkNotBackingUp(id); err != nil {
		return err
	}
	image, rcon, err := s.imageAndRcon(ctx, sv)
	if err != nil {
		return err
	}
	s.setDesired(ctx, id, "running")
	if audited {
		s.record(ctx, "server.restart", id, nil)
	}
	s.runJob(id, StateStopping, func(bg context.Context) {
		s.expectStop(id)
		_ = s.Engine.Stop(context.WithoutCancel(bg), containerName(id), stopTimeout)
		if bg.Err() != nil {
			return
		}
		s.setLastError(bg, id, "")
		s.setTransition(id, StateStarting)
		s.provisionAndStart(bg, sv, image, rcon)
	})
	return nil
}

// Delete stops the server, removes its container, archives its folder into
// backups/<id>/ and only then deletes the folder and the record.
func (s *Service) Delete(ctx context.Context, id, confirmName string) error {
	// Finish what we start even if the browser goes away mid-request.
	ctx = context.WithoutCancel(ctx)
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if confirmName != sv.Name {
		return FieldError{"confirm", "confirm_mismatch"}
	}
	if err := s.lockBackup(id); err != nil {
		return err
	}
	defer s.unlockBackup(id)
	// Abort any provisioning first, so nothing recreates the container afterwards.
	s.cancelJob(id)
	name := containerName(id)
	s.expectStop(id)
	if err := s.Engine.Stop(ctx, name, stopTimeout); err != nil {
		return err
	}
	if err := s.Engine.Remove(ctx, name); err != nil {
		return err
	}
	stamp := s.now().UTC().Format("20060102-150405")
	archive := filepath.Join(s.DataDir, "backups", id, fmt.Sprintf("%s-deleted-%s.tar.zst", id, stamp))
	if err := Archive(s.serverDir(id), archive); err != nil {
		return err
	}
	if st, err := os.Stat(archive); err == nil {
		_, _ = s.DB.ExecContext(ctx, `INSERT INTO backups(server_id, server_name, kind, file, size_bytes, created_at) VALUES (?, ?, 'deleted', ?, ?, ?)`,
			id, sv.Name, id+"/"+filepath.Base(archive), st.Size(), s.now().UTC().Format(time.RFC3339Nano))
	}
	if err := os.RemoveAll(s.serverDir(id)); err != nil {
		return err
	}
	// Its mods and version history go with it: a new server with the same
	// name gets the same id and must start clean.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{`DELETE FROM mod_requires WHERE dependency_id IN (SELECT id FROM mod_entries WHERE server_id = ?)`,
		`DELETE FROM jar_ids WHERE server_id = ?`, `DELETE FROM pack_files WHERE server_id = ?`, `DELETE FROM mod_entries WHERE server_id = ?`, `DELETE FROM log_patterns WHERE server_id = ?`, `DELETE FROM scheduled_tasks WHERE server_id = ?`, `DELETE FROM version_changes WHERE server_id = ?`, `DELETE FROM servers WHERE id = ?`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.record(ctx, "server.delete", id, map[string]any{"archive": archive})
	return nil
}

var privateMessage = regexp.MustCompile(`(?is)^((?:.*\brun\s+)?(?:minecraft:)?(?:tell|msg|w)\s+\S+\s).+$`)

// withoutPrivateText hides what a private message says: the activity log
// keeps that one was sent, and to whom.
func withoutPrivateText(cmd string) string { return privateMessage.ReplaceAllString(cmd, "${1}…") }

// Command sends a console command through rcon-cli and returns its output.
// The command is passed as one argument so quotes and JSON survive verbatim.
func (s *Service) Command(ctx context.Context, id, cmd string) (string, error) {
	v, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if v.State != StateOnline {
		return "", ErrNotRunning
	}
	cmd = strings.TrimPrefix(strings.TrimSpace(cmd), "/")
	s.record(ctx, "server.command", id, map[string]any{"command": withoutPrivateText(cmd)})
	return s.Engine.Exec(ctx, containerName(id), "rcon-cli", "--", cmd)
}
