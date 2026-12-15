package servers

import "context"

// Event exposes event to the external tests.
func (s *Service) Event(ctx context.Context, serverID, kind string, details map[string]any) int64 {
	return s.event(ctx, serverID, kind, details)
}

// SetMaxLogBytes lowers the log size limit for a test.
func SetMaxLogBytes(n int64) (restore func()) {
	old := maxLogBytes
	maxLogBytes = n
	return func() { maxLogBytes = old }
}

// SchedulerTick runs one pass of the backup scheduler.
func (s *Service) SchedulerTick(ctx context.Context) { s.schedulerTick(ctx) }

// Observe runs one supervisor pass on a server.
func (s *Service) Observe(ctx context.Context, id string) { s.observe(ctx, id) }

// ModEnvFor exposes the image variables for a server's mods.
func (s *Service) ModEnvFor(ctx context.Context, id string) (map[string]string, error) {
	return s.modEnvFor(ctx, id)
}
