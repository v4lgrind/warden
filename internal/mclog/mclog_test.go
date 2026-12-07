package mclog_test

import (
	"os"
	"strings"
	"testing"

	"warden/internal/mclog"
)

func scanFile(t *testing.T, name string) []mclog.Entry {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sc := mclog.NewScanner(f)
	var out []mclog.Entry
	for {
		e, ok := sc.Next()
		if !ok {
			break
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestScannerAttachesContinuation(t *testing.T) {
	es := scanFile(t, "paper.log")
	if len(es) != 7 {
		t.Fatalf("entries = %d", len(es))
	}
	e := es[4]
	if e.N != 5 || e.Time != "14:02:01" || e.Thread != "Server thread" || e.Level != "ERROR" {
		t.Fatalf("%+v", e)
	}
	if !strings.HasPrefix(e.Text, "Encountered an unexpected exception\njava.lang.IllegalStateException") || strings.Count(e.Text, "\n") != 5 {
		t.Fatalf("text = %q", e.Text)
	}
	if es[5].N != 11 {
		t.Fatalf("next entry line = %d", es[5].N)
	}
}

func TestScannerNeoForgeFormat(t *testing.T) {
	es := scanFile(t, "neoforge.log")
	if len(es) != 3 || es[1].Level != "ERROR" || es[1].Time != "03Dec2026 14:00:05.456" || es[1].Thread != "main" ||
		es[1].Text != "Failed to load mod file broken.jar" {
		t.Fatalf("%+v", es)
	}
}

func TestScannerLeadingLinesAndLongLines(t *testing.T) {
	long := strings.Repeat("x", 10<<20)
	sc := mclog.NewScanner(strings.NewReader("no header here\n[14:00:01] [main/INFO]: " + long + "\n[14:00:02] [main/INFO]: after\n"))
	first, _ := sc.Next()
	second, _ := sc.Next()
	third, ok := sc.Next()
	if first.Level != "INFO" || first.Text != "no header here" || len(second.Text) > 64<<10 || !ok || third.Text != "after" || third.N != 3 {
		t.Fatalf("first=%+v len(second)=%d third=%+v err=%v", first, len(second.Text), third, sc.Err())
	}
}

func TestIsError(t *testing.T) {
	es := scanFile(t, "paper.log")
	want := []bool{false, false, false, false, true, false, false}
	for i, w := range want {
		if got := mclog.IsError(es[i]); got != w {
			t.Errorf("entry %d (%s): IsError = %v", i, es[i].Text, got)
		}
	}
	trace := mclog.Entry{Level: "INFO", Text: "Something odd\njava.lang.RuntimeException: boom\n\tat a.b.C(C.java:1)"}
	if !mclog.IsError(trace) {
		t.Error("stack trace under INFO not an error")
	}
	if !mclog.IsCantKeepUp(es[5]) || mclog.IsCantKeepUp(es[6]) {
		t.Error("IsCantKeepUp")
	}
}

func TestSignatureIgnoresNumbers(t *testing.T) {
	es := scanFile(t, "paper.log")
	a := es[4]
	b := a
	b.Text = strings.ReplaceAll(a.Text, "4512 at 120, 64, -33", "77 at 5, 70, 1200")
	if mclog.Signature(a) != mclog.Signature(b) {
		t.Fatalf("%q != %q", mclog.Signature(a), mclog.Signature(b))
	}
	if !strings.Contains(mclog.Signature(a), "IllegalStateException") {
		t.Fatalf("signature = %q", mclog.Signature(a))
	}
	if mclog.Signature(a) == mclog.Signature(es[5]) {
		t.Fatal("different errors share a signature")
	}
}

func TestLevelClass(t *testing.T) {
	for lvl, want := range map[string]string{"INFO": "info", "DEBUG": "info", "WARN": "warn", "ERROR": "error", "FATAL": "error"} {
		if got := mclog.LevelClass(lvl); got != want {
			t.Errorf("%s → %s", lvl, got)
		}
	}
}

func TestMessageDropsTheHeader(t *testing.T) {
	cases := map[string]string{
		"[20:34:26] [Server thread/INFO]: [Not Secure] [Rcon] Alex joined the game":   "[Not Secure] [Rcon] Alex joined the game",
		"[12:00:01] [Server thread/WARN] [minecraft/MinecraftServer]: Can't keep up!": "Can't keep up!",
		"\tat net.minecraft.Foo.bar(Foo.java:12)":                                     "\tat net.minecraft.Foo.bar(Foo.java:12)",
	}
	for in, want := range cases {
		if got := mclog.Message(in); got != want {
			t.Errorf("Message(%q) = %q, want %q", in, got, want)
		}
	}
}
