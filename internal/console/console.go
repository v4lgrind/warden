// Package console streams a server's output to the web console and cleans it
// for display.
package console

import (
	"bufio"
	"context"
	"regexp"
	"strings"
	"time"

	"warden/internal/docker"
)

var (
	ansi    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	section = regexp.MustCompile(`§.`)
	// Every RCON connection (each console command, each player count) logs two
	// "Thread RCON Client … started / shutting down" lines: pure noise for the admin.
	rconNoise = regexp.MustCompile(`Thread RCON Client .* (started|shutting down)$`)
)

// IsNoise reports whether a cleaned log line should be hidden from the console.
func IsNoise(line string) bool { return rconNoise.MatchString(line) }

// Clean removes ANSI escape sequences, Minecraft § colour codes and trailing
// carriage returns.
func Clean(line string) string {
	return strings.TrimRight(section.ReplaceAllString(ansi.ReplaceAllString(line, ""), ""), "\r")
}

// retryEvery is how often Stream checks for the container when it is missing
// or its log stream ended (stopped, restarting, recreated).
var retryEvery = 2 * time.Second

// Stream sends the last `tail` lines of the container's output, then follows
// it. When the stream ends it waits for the container and resumes with new
// lines only. It returns when ctx is done or emit fails.
func Stream(ctx context.Context, eng docker.Engine, name string, tail int, emit func(string) error) error {
	first := true
	for {
		st, err := eng.Inspect(ctx, name)
		if err == nil && st.Exists {
			n := 0
			if first {
				n = tail
			}
			if err := follow(ctx, eng, name, n, emit); err != nil {
				return err
			}
			first = false
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryEvery):
		}
	}
}

// follow copies one log stream; it returns nil when the stream simply ends.
func follow(ctx context.Context, eng docker.Engine, name string, tail int, emit func(string) error) error {
	rc, err := eng.Logs(ctx, name, tail, true)
	if err != nil {
		return nil // container vanished between Inspect and Logs: retry later
	}
	defer func() { _ = rc.Close() }()
	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := Clean(sc.Text())
		if IsNoise(line) {
			continue
		}
		if err := emit(line); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}
