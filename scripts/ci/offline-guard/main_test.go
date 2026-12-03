package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestReadExemptSkipsCommentsAndBlanks(t *testing.T) {
	in := "# header\n\ngithub.com/x/a  # MIK-1\n  github.com/x/b\n"
	got, err := readExempt(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["github.com/x/a"] || !got["github.com/x/b"] {
		t.Fatalf("readExempt = %v, want exactly github.com/x/a and github.com/x/b", got)
	}
}

// Lines as strace -yy writes them; one file per thread, so no interleaving.
func TestOutsideTargets(t *testing.T) {
	trace := strings.Join([]string{
		// Real outside TCP connects count, whatever the port and result.
		`connect(6<TCP:[640019132]>, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("142.251.156.119")}, 16) = -1 EINPROGRESS (Operation now in progress)`,
		`connect(7<TCPv6:[640019140]>, {sa_family=AF_INET6, sin6_port=htons(53), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "2001:4860:4802:32::78", &sin6_addr), sin6_scope_id=0}, 28) = -1 ECONNREFUSED (Connection refused)`,
		// A UDP connect sends nothing: Go's address-selection probe.
		`connect(4<UDP:[640032802]>, {sa_family=AF_INET, sin_port=htons(53), sin_addr=inet_addr("142.251.156.119")}, 16) = 0`,
		// A UDP send with an explicit outside destination counts.
		`sendto(6<UDPv6:[[::]:39832]>, "x", 1, 0, {sa_family=AF_INET6, sin6_port=htons(9), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "::ffff:192.0.2.2", &sin6_addr), sin6_scope_id=0}, 28) = 1`,
		// A batch counts every outside destination, even behind a loopback one.
		`sendmmsg(8<UDP:[6]>, [{msg_hdr={msg_name={sa_family=AF_INET, sin_port=htons(53), sin_addr=inet_addr("127.0.0.53")}, msg_namelen=16}, msg_len=1}, {msg_hdr={msg_name={sa_family=AF_INET, sin_port=htons(123), sin_addr=inet_addr("192.0.2.3")}, msg_namelen=16}, msg_len=1}], 2, 0) = 2`,
		// A write on a connected UDP socket counts by its peer (an outside DNS query).
		`write(9<UDP:[10.1.0.4:40000->192.0.2.4:53]>, "\x12\x34", 2) = 2`,
		`writev(9<UDPv6:[[2001:db8::5]:40000->[2001:db8::6]:53]>, [{iov_base="\x12", iov_len=1}], 1) = 1`,
		// Writes on loopback UDP and on TCP sockets are not sends to count here.
		`write(9<UDP:[127.0.0.1:40000->127.0.0.53:53]>, "\x12\x34", 2) = 2`,
		`write(1<TCP:[10.1.0.4:40000->192.0.2.5:443]>, "x", 1) = 1`,
		// Loopback in every spelling stays local.
		`connect(7<TCP:[640032810]>, {sa_family=AF_INET, sin_port=htons(35165), sin_addr=inet_addr("127.0.0.1")}, 16) = -1 EINPROGRESS (Operation now in progress)`,
		`connect(7<TCP:[1]>, {sa_family=AF_INET, sin_port=htons(80), sin_addr=inet_addr("127.1.2.3")}, 16) = 0`,
		`connect(7<TCPv6:[2]>, {sa_family=AF_INET6, sin6_port=htons(80), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "::1", &sin6_addr), sin6_scope_id=0}, 28) = 0`,
		`connect(7<TCPv6:[3]>, {sa_family=AF_INET6, sin6_port=htons(80), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "::ffff:127.0.0.1", &sin6_addr), sin6_scope_id=0}, 28) = 0`,
		`sendto(5<UDP:[4]>, "q", 1, 0, {sa_family=AF_INET, sin_port=htons(53), sin_addr=inet_addr("127.0.0.53")}, 16) = 1`,
		// Unix sockets and exit markers are not network traffic.
		`connect(3<UNIX:[5]>, {sa_family=AF_UNIX, sun_path="/var/run/nscd/socket"}, 110) = -1 ENOENT (No such file or directory)`,
		`+++ exited with 0 +++`,
	}, "\n")
	got := outsideTargets(trace)
	want := []string{"142.251.156.119:443", "[2001:4860:4802:32::78]:53", "[::ffff:192.0.2.2]:9", "192.0.2.3:123", "192.0.2.4:53", "[2001:db8::6]:53"}
	if !slices.Equal(got, want) {
		t.Fatalf("outsideTargets =\n  %v\nwant\n  %v", got, want)
	}
}

func requireStrace(t *testing.T) {
	t.Helper()
	if testing.Short() {
		// The guard itself runs go test -short under strace; a tracer cannot be
		// traced, and the leak fixture would flag the guard's own run.
		t.Skip("spawns strace; runs untraced in the offline-tests CI job")
	}
	if _, err := exec.LookPath("strace"); err != nil {
		t.Skip("strace not installed")
	}
}

// The run from #801: strace died with EIO before the test binary reported.
const tracerCrashLog = "strace: ptrace(PTRACE_LISTEN,pid:356283,sig:0): Input/output error\n"

func TestIsTracerError(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		want      bool
	}{
		{"strace died before any result", tracerCrashLog, true},
		{"a real test failure", "--- FAIL: TestX (0.00s)\n    x_test.go:9: boom\nFAIL\nFAIL\texample/pkg\t0.01s\n", false},
		{"a failure with a strace line too", tracerCrashLog + "FAIL\texample/pkg\t0.01s\n", false},
		{"a build failure", "# example/pkg\n./x.go:3:1: syntax error\nFAIL\texample/pkg [build failed]\n", false},
		{"a panic", "panic: boom\n\ngoroutine 1 [running]:\n", false},
		{"a data race", "WARNING: DATA RACE\n", false},
		// strace can also die after the binary reported; the trace is still
		// incomplete and no test failed.
		{"strace died after an ok", tracerCrashLog + "ok  \texample/pkg\t0.01s\n", true},
		{"strace died in a package with no tests", tracerCrashLog + "?   \texample/pkg\t[no test files]\n", true},
		{"no strace line and no result", "signal: killed\n", false},
	} {
		if got := isTracerError(tc.out); got != tc.want {
			t.Errorf("%s: isTracerError = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// stubStrace puts a fake strace first on PATH. Each call takes the next step
// of plan: "tracer" crashes like #801 (and leaves one outside connect in its
// trace), "ok" passes, "fail" is a real test failure. It returns the file
// counting the calls.
func stubStrace(t *testing.T, plan ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stub strace is a shell script")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := `#!/bin/sh
n=$(($(cat "` + calls + `" 2>/dev/null || echo 0) + 1))
echo "$n" > "` + calls + `"
out=""
while [ $# -gt 0 ]; do
  if [ "$1" = "-o" ]; then out="$2"; fi
  shift
done
set -- ` + strings.Join(plan, " ") + `
shift $((n - 1))
case "$1" in
tracer)
  echo 'connect(6<TCP:[1]>, {sa_family=AF_INET, sin_port=htons(443), sin_addr=inet_addr("192.0.2.9")}, 16) = 0' > "$out.$n"
  echo 'strace: ptrace(PTRACE_LISTEN,pid:1,sig:0): Input/output error' >&2
  exit 1 ;;
ok)
  echo '+++ exited with 0 +++' > "$out.$n"
  echo 'ok  	example/pkg	0.01s'
  exit 0 ;;
empty)
  echo 'ok  	example/pkg	0.01s'
  exit 0 ;;
*)
  echo '--- FAIL: TestX (0.00s)'
  echo 'FAIL	example/pkg	0.01s'
  exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "strace"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	saved := testOutput
	testOutput = io.Discard
	t.Cleanup(func() { testOutput = saved })
	return calls
}

func callCount(t *testing.T, calls string) string {
	t.Helper()
	b, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestCheckPackageRetriesATracerCrashOnce(t *testing.T) {
	calls := stubStrace(t, "tracer", "ok")
	hits, retried, err := checkPackage("example/pkg", t.TempDir())
	if err != nil {
		t.Fatalf("checkPackage: %v, want a pass after one retry", err)
	}
	if !retried {
		t.Error("retried = false, want true")
	}
	if got := callCount(t, calls); got != "2" {
		t.Errorf("strace ran %s times, want 2", got)
	}
	// A truncated trace still proves what it recorded.
	if !slices.Contains(hits, "192.0.2.9:443") {
		t.Errorf("hits = %v, want the crashed attempt's 192.0.2.9:443 kept", hits)
	}
}

func TestCheckPackageReportsARepeatedTracerCrash(t *testing.T) {
	calls := stubStrace(t, "tracer", "tracer")
	_, retried, err := checkPackage("example/pkg", t.TempDir())
	if !errors.Is(err, errTracer) {
		t.Fatalf("err = %v, want a tracer error", err)
	}
	if !retried {
		t.Error("retried = false, want true")
	}
	if got := callCount(t, calls); got != "2" {
		t.Errorf("strace ran %s times, want 2", got)
	}
}

func TestCheckPackageNeverRetriesATestFailure(t *testing.T) {
	calls := stubStrace(t, "fail", "ok")
	_, retried, err := checkPackage("example/pkg", t.TempDir())
	if err == nil || errors.Is(err, errTracer) {
		t.Fatalf("err = %v, want a test failure", err)
	}
	if retried {
		t.Error("retried = true, want false")
	}
	if got := callCount(t, calls); got != "1" {
		t.Errorf("strace ran %s times, want 1", got)
	}
}

func TestCheckPackageFailsClosedWithoutATrace(t *testing.T) {
	stubStrace(t, "empty")
	if _, _, err := checkPackage("example/pkg", t.TempDir()); err == nil {
		t.Fatal("checkPackage passed a run that left no trace to inspect")
	}
}

func TestCheckPackageFlagsALeak(t *testing.T) {
	requireStrace(t)
	hits, _, err := checkPackage("./testdata/leaky", t.TempDir())
	if err != nil {
		t.Fatalf("checkPackage: %v (the fixture test itself passes)", err)
	}
	for _, want := range []string{"192.0.2.1:443", "192.0.2.1:53", "192.0.2.3:123"} {
		if !slices.Contains(hits, want) {
			t.Errorf("hits = %v, want %s", hits, want)
		}
	}
}

func TestCheckPackagePassesLoopbackOnly(t *testing.T) {
	requireStrace(t)
	hits, _, err := checkPackage("./testdata/loopback", t.TempDir())
	if err != nil {
		t.Fatalf("checkPackage: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("hits = %v, want none: httptest on loopback must not count", hits)
	}
}
