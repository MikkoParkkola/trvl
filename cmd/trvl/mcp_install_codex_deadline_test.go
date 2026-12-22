package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// 5. A failed add and a hanging add both leave a distinguishable partial result in
// the temporary home; the live bytes stay unchanged, no backup, and the failure text
// carries the failed argv and the fake's stdout and stderr unchanged (item 11).
func TestCodexTight_FailedAndHangingAddLeaveTheLiveConfigAlone(t *testing.T) {
	for name, mode := range map[string]string{"add fails": "add-fail", "add hangs": "add-hang"} {
		t.Run(name, func(t *testing.T) {
			calls := installFakeCodex(t)
			t.Setenv("FAKE_CODEX_MODE", mode)
			if mode == "add-hang" {
				orig := codexDeadline
				codexDeadline = 2 * time.Second // slow, race-instrumented starts need room
				t.Cleanup(func() { codexDeadline = orig })
			}
			_, cfg := codexLive(t, codexFixtureCfg)
			err := runInstall("codex", false, false)
			if err == nil {
				t.Fatal("the install must fail")
			}
			sawAdd := false
			for _, c := range codexCalls(t, calls) {
				if strings.HasPrefix(c[1], "mcp add") {
					sawAdd = true
				}
			}
			if !sawAdd {
				t.Fatal("add never started")
			}
			if mode == "add-fail" {
				for _, want := range []string{`["mcp" "add" "trvl" "--"`, "stdout:\n  add stdout line  \n\n\nstderr:\nError: add exploded\n\n"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the failure text lacks %q:\n%v", want, err)
					}
				}
			} else if !strings.Contains(err.Error(), "timed out") {
				t.Errorf("want a timeout, got %v", err)
			}
			if got := mustRead(t, cfg); got != codexFixtureCfg {
				t.Errorf("the live config shows the partial result: %q", got)
			}
			if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
				t.Errorf("a backup was published (%v)", statErr)
			}
		})
	}
}

// 6. One shared deadline: every Codex command of one install is run under the
// same context, so each carries the same deadline instant. The runner is wrapped
// to record the deadline of each command it is given; the install runs end to end
// against the fake. A command given a budget of its own would carry a different
// instant, so this fails for it without measuring any time.
func TestCodexTight_ListAndAddShareOneDeadline(t *testing.T) {
	type seen struct {
		argv     string
		deadline time.Time
		set      bool
	}
	var got []seen
	installFakeCodex(t)
	prev := codexRunner
	t.Cleanup(func() { codexRunner = prev })
	codexRunner = func(ctx context.Context, codexPath, home string, args ...string) ([]byte, error) {
		d, ok := ctx.Deadline()
		got = append(got, seen{strings.Join(args, " "), d, ok})
		return prev(ctx, codexPath, home, args...)
	}
	codexLive(t, codexFixtureCfg)
	if err := runInstall("codex", false, false); err != nil {
		t.Fatalf("the install failed: %v", err)
	}
	var lists, adds int
	for _, s := range got {
		switch {
		case strings.HasPrefix(s.argv, "mcp list"):
			lists++
		case strings.HasPrefix(s.argv, "mcp add"):
			adds++
		}
		if !s.set {
			t.Errorf("%q ran with no deadline", s.argv)
		}
	}
	if lists < 2 || adds != 1 {
		t.Fatalf("the install ran %d listings and %d adds (%v), want the listings around one add", lists, adds, got)
	}
	for _, s := range got[1:] {
		if !s.deadline.Equal(got[0].deadline) {
			t.Errorf("%q has deadline %v, but %q has %v: the commands do not share one deadline", s.argv, s.deadline, got[0].argv, got[0].deadline)
		}
	}
}
