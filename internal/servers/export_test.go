package servers

import "context"

// Event exposes event to the external tests.
func (s *Service) Event(ctx context.Context, serverID, kind string, details map[string]any) int64 {
	return s.event(ctx, serverID, kind, details)
}
