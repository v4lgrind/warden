package notify

import (
	"fmt"
	"strings"
)

type texts struct {
	title map[string]string // by event kind; %s is the server name
	cause map[string]string
	// other sentences
	attempt, whileAway, gaveUp, unknownCause, reason, pattern, more, restartTask, version, backupSize, image, taskFailed, test string
}

var fr = texts{
	title: map[string]string{
		"crash":          "%s a planté",
		"gave_up":        "%s a planté trop de fois",
		"image_failed":   "%s n’a pas démarré",
		"backup_failed":  "La sauvegarde de %s a échoué",
		"backup_done":    "Sauvegarde de %s terminée",
		"restore_failed": "La restauration de %s a échoué",
		"version_failed": "Le changement de version de %s a échoué",
		"log_pattern":    "Alerte sur %s",
		"autostart":      "%s a été démarré avec Warden",
		"task_done":      "%s a été redémarré par une tâche planifiée",
		"stopped_ingame": "%s a été arrêté depuis le jeu",
		"lag":            "%s rame",
		"log_error":      "Erreur dans les logs de %s",
		"crash_report":   "%s a écrit un rapport de crash",
		"task_failed":    "Une tâche planifiée de %s a échoué",
		"test":           "Test de Warden",
	},
	cause: map[string]string{
		"oom":       "Le serveur a manqué de mémoire.",
		"unhealthy": "Le serveur ne répondait plus.",
		"exited":    "Le serveur s’est arrêté avec le code %s.",
	},
	attempt:      "Relance %d sur %d.",
	whileAway:    "C’est arrivé pendant que Warden était arrêté.",
	gaveUp:       "Warden a arrêté de le relancer après %d essais.",
	unknownCause: "La cause est dans les logs.",
	reason:       "Raison : %s.",
	pattern:      "Motif « %s » : %s",
	more:         "(et %d autres fois)",
	restartTask:  "Le redémarrage planifié s’est bien passé.",
	version:      "Passage en %s annulé : %s.",
	backupSize:   "Taille : %s.",
	image:        "L’image Docker n’a pas pu préparer le serveur : %s.",
	taskFailed:   "Erreur : %s.",
	test:         "Si tu lis ce message, Warden peut te prévenir ici.",
}

var en = texts{
	title: map[string]string{
		"crash":          "%s crashed",
		"gave_up":        "%s crashed too many times",
		"image_failed":   "%s did not start",
		"backup_failed":  "Backup of %s failed",
		"backup_done":    "Backup of %s finished",
		"restore_failed": "Restore of %s failed",
		"version_failed": "Version change of %s failed",
		"log_pattern":    "Alert on %s",
		"autostart":      "%s was started with Warden",
		"task_done":      "%s was restarted by a scheduled task",
		"stopped_ingame": "%s was stopped from the game",
		"lag":            "%s is lagging",
		"log_error":      "Error in the logs of %s",
		"crash_report":   "%s wrote a crash report",
		"task_failed":    "A scheduled task of %s failed",
		"test":           "Warden test",
	},
	cause: map[string]string{
		"oom":       "The server ran out of memory.",
		"unhealthy": "The server stopped responding.",
		"exited":    "The server exited with code %s.",
	},
	attempt:      "Restart %d of %d.",
	whileAway:    "It happened while Warden was stopped.",
	gaveUp:       "Warden stopped restarting it after %d attempts.",
	unknownCause: "The cause is in the logs.",
	reason:       "Reason: %s.",
	pattern:      "Pattern “%s”: %s",
	more:         "(and %d more times)",
	restartTask:  "The scheduled restart went fine.",
	version:      "Move to %s cancelled: %s.",
	backupSize:   "Size: %s.",
	image:        "The Docker image could not prepare the server: %s.",
	taskFailed:   "Error: %s.",
	test:         "If you can read this, Warden can notify you here.",
}

func str(d map[string]any, k string) string {
	if v, ok := d[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func num(d map[string]any, k string) int {
	switch v := d[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return 0
}

func (t texts) causeText(cause string) string {
	switch {
	case cause == "":
		return t.unknownCause
	case strings.HasPrefix(cause, "exited:"):
		return fmt.Sprintf(t.cause["exited"], strings.TrimPrefix(cause, "exited:"))
	case t.cause[cause] != "":
		return t.cause[cause]
	}
	return t.unknownCause
}

func size(bytes int) string {
	const unit = 1024
	if bytes < unit*unit {
		return fmt.Sprintf("%d Kio", bytes/unit)
	}
	if bytes < unit*unit*unit {
		return fmt.Sprintf("%.1f Mio", float64(bytes)/(unit*unit))
	}
	return fmt.Sprintf("%.1f Gio", float64(bytes)/(unit*unit*unit))
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Render writes the message of an event in lang ("fr" or "en").
func Render(ev Event, lang, publicURL string) Message {
	t := fr
	if lang == "en" {
		t = en
	}
	cat, _ := CategoryOf(ev.Kind, ev.Details)
	if ev.Kind == "test" {
		cat = "test"
	}
	name := ev.ServerName
	if name == "" {
		name = ev.ServerID
	}
	title := t.title[ev.Kind]
	if title == "" {
		title = "%s"
	}
	if strings.Contains(title, "%s") {
		title = fmt.Sprintf(title, name)
	}
	d := ev.Details
	var body []string
	add := func(s string) {
		if s != "" {
			body = append(body, s)
		}
	}
	switch ev.Kind {
	case "crash":
		add(t.causeText(str(d, "cause")))
		if d["whileAway"] == true {
			add(t.whileAway)
		} else if a := num(d, "attempt"); a > 0 {
			add(fmt.Sprintf(t.attempt, a, max(num(d, "maxAttempts"), a)))
		}
	case "gave_up":
		add(t.causeText(str(d, "cause")))
		add(fmt.Sprintf(t.gaveUp, num(d, "attempts")))
	case "image_failed":
		if s := str(d, "subject"); s != "" {
			add(fmt.Sprintf(t.image, s))
		} else {
			add(fmt.Sprintf(t.image, str(d, "code")))
		}
	case "backup_failed", "restore_failed":
		if r := str(d, "reason"); r != "" {
			add(fmt.Sprintf(t.reason, r))
		}
	case "backup_done":
		if b := num(d, "sizeBytes"); b > 0 {
			add(fmt.Sprintf(t.backupSize, size(b)))
		}
	case "version_failed":
		add(fmt.Sprintf(t.version, str(d, "to"), str(d, "reason")))
	case "log_pattern":
		label := str(d, "name")
		if label == "" {
			label = str(d, "pattern")
		}
		add(fmt.Sprintf(t.pattern, label, clip(str(d, "line"), 300)))
		if n := num(d, "suppressed"); n > 0 {
			add(fmt.Sprintf(t.more, n))
		}
	case "task_done":
		add(t.restartTask)
	case "log_error":
		add(clip(str(d, "excerpt"), 500))
	case "crash_report":
		add(str(d, "file"))
	case "task_failed":
		add(fmt.Sprintf(t.taskFailed, str(d, "error")))
	case "test":
		add(t.test)
	}
	m := Message{Category: cat, Title: title, Body: strings.Join(body, "\n"), Severity: severityOf(cat), Event: ev}
	if publicURL != "" && ev.ServerID != "" {
		m.URL = strings.TrimRight(publicURL, "/") + "/servers/" + ev.ServerID
	}
	return m
}
