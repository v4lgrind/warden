package servers_test

import "testing"

func TestEventRecorded(t *testing.T) {
	e := newEnv(t)
	id := e.svc.Event(ctx(), "survie", "crash", map[string]any{"cause": "oom"})
	if id == 0 {
		t.Fatal("no id")
	}
	var server, kind, details string
	if err := e.svc.DB.QueryRow(`SELECT server_id, kind, details FROM events WHERE id = ?`, id).Scan(&server, &kind, &details); err != nil {
		t.Fatal(err)
	}
	if server != "survie" || kind != "crash" || details != `{"cause":"oom"}` {
		t.Fatalf("%s %s %s", server, kind, details)
	}
}
