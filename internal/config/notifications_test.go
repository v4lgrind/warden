package config_test

import (
	"slices"
	"strings"
	"testing"

	"warden/internal/config"
)

const goodDests = `notifications:
  language: en
  destinations:
    - id: amis
      name: Discord des amis
      type: discord
      url: https://discord.com/api/webhooks/1/abc
      events: [crash, gave_up]
    - id: phone
      name: Téléphone
      type: ntfy
      url: https://ntfy.sh
      topic: warden-alerts
    - id: home
      name: Gotify
      type: gotify
      url: https://gotify.example.org
      token: Axyz
    - id: n8n
      name: n8n
      type: webhook
      url: http://n8n.lan:5678/webhook/warden
      secret: s3cret
`

func TestNotificationDestinationsLoad(t *testing.T) {
	l, err := config.Load(writeFile(t, goodDests), nil)
	if err != nil {
		t.Fatal(err)
	}
	n := l.Config.Notifications
	if n.Language != "en" || len(n.Destinations) != 4 || n.Destinations[1].Topic != "warden-alerts" || n.Destinations[3].Secret != "s3cret" {
		t.Fatalf("notifications = %+v", n)
	}
}

func TestNotificationLanguageDefaultsToFrench(t *testing.T) {
	l, err := config.Load(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if l.Config.Notifications.Language != "fr" || len(l.Config.Notifications.Destinations) != 0 {
		t.Fatalf("notifications = %+v", l.Config.Notifications)
	}
}

func TestNotificationDestinationsValidate(t *testing.T) {
	for _, c := range []struct{ from, to, path, code string }{
		{"type: ntfy", "type: pigeon", "notifications.destinations.1.type", "notify_type_invalid"},
		{"url: https://ntfy.sh", "url: ntfy.sh", "notifications.destinations.1.url", "notify_url_invalid"},
		{"url: https://ntfy.sh", "url: ftp://ntfy.sh", "notifications.destinations.1.url", "notify_url_invalid"},
		{"topic: warden-alerts", "topic: \"\"", "notifications.destinations.1.topic", "notify_topic_required"},
		{"token: Axyz", "token: \"\"", "notifications.destinations.2.token", "notify_token_required"},
		{"events: [crash, gave_up]", "events: [crash, coffee]", "notifications.destinations.0.events", "notify_event_invalid"},
		{"id: phone", "id: amis", "notifications.destinations.1.id", "notify_id_duplicate"},
		{"id: phone", "id: Pas Bon", "notifications.destinations.1.id", "notify_id_invalid"},
		{"language: en", "language: de", "notifications.language", "notify_language_invalid"},
	} {
		content := strings.Replace(goodDests, c.from, c.to, 1)
		_, err := config.Load(writeFile(t, content), nil)
		ve := asValidation(t, err)
		if ve.Code != c.code || ve.Path != c.path || ve.Line == 0 {
			t.Errorf("%s → got %+v, want %s at %s with a line", c.to, ve, c.code, c.path)
		}
	}
}

func TestDestinationWithoutEventsGetsDefaults(t *testing.T) {
	l, err := config.Load(writeFile(t, goodDests), nil)
	if err != nil {
		t.Fatal(err)
	}
	phone := l.Config.EffectiveDestinations()[1]
	if !slices.Equal(phone.Events, config.DefaultNotifyCategories) {
		t.Fatalf("events = %v", phone.Events)
	}
}

func TestLegacyDiscordWebhookBecomesDestination(t *testing.T) {
	l, err := config.Load(writeFile(t, "discord:\n  webhook_url: https://discord.com/api/webhooks/9/old\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ds := l.Config.EffectiveDestinations()
	if len(ds) != 1 || ds[0].ID != "discord" || ds[0].Name != "Discord" || ds[0].Type != "discord" ||
		ds[0].URL != "https://discord.com/api/webhooks/9/old" || !slices.Equal(ds[0].Events, config.DefaultNotifyCategories) {
		t.Fatalf("destinations = %+v", ds)
	}
}

func TestEnvSkipsDestinationList(t *testing.T) {
	l, err := config.Load(writeFile(t, goodDests), []string{"WARDEN_NOTIFICATIONS_LANGUAGE=fr", "WARDEN_NOTIFICATIONS_DESTINATIONS=x"})
	if err != nil {
		t.Fatal(err)
	}
	if l.Config.Notifications.Language != "fr" || len(l.Config.Notifications.Destinations) != 4 || !l.Locked["notifications.language"] {
		t.Fatalf("got %+v locked=%v", l.Config.Notifications, l.Locked)
	}
}

func TestExampleYAMLHasNotifications(t *testing.T) {
	ex := string(config.ExampleYAML)
	if !strings.Contains(ex, "notifications:") || !strings.Contains(ex, "destinations: []") || strings.Contains(ex, "webhook_url") {
		t.Fatal("warden.example.yaml should describe notifications and drop discord.webhook_url")
	}
	if len(config.NotifyCategories) != 13 || len(config.DefaultNotifyCategories) != 7 {
		t.Fatalf("categories %d / defaults %d", len(config.NotifyCategories), len(config.DefaultNotifyCategories))
	}
}

func TestSaveDestinationList(t *testing.T) {
	live, _ := liveFrom(t, "", nil)
	d := []config.Destination{{ID: "amis", Name: "Amis", Type: "discord", URL: "https://discord.com/api/webhooks/1/a", Events: []string{"crash"}}}
	if err := live.Save(map[string]any{"notifications.destinations": d}); err != nil {
		t.Fatal(err)
	}
	if got := live.Get().Notifications.Destinations; len(got) != 1 || got[0].URL != d[0].URL {
		t.Fatalf("destinations = %+v", got)
	}
}
