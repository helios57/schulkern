// Command releasecheck runs the release binary once, the way an installation
// runs it, and judges what it does (gate "release-binary" in ci/gates-inner.sh).
// The other gates read the sources and the link list; the journeys run the
// test build. This is the one place where the binary that ships is started:
//
//   - it starts with nothing but the environment an installation gives it
//     (its SCHULKERN_ variables, a field key among them, and the mail server), on a clone of the
//     fixture template, and answers /healthz and /readyz with 200;
//   - it has exactly one listening socket, the TCP port it was told to use: no
//     debug port, no control listener, no second way in (read from /proc);
//   - ready and without a request, it takes less memory than the limit
//     (REQ-TECH-SYS-001; idleRssBytes in ci/budgets.json);
//   - on SIGTERM it exits with status 0.
//
// It runs with every feature on (e2e/features.txt), as the footprint is meant.
//
// Usage: go run ./tools/releasecheck <path of the schulkern binary> <limit of the idle memory in bytes> <list of the features>
// Exit codes: 0 fine, 1 a finding, 2 nothing was measured.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// notMeasured marks a failure of the check itself, not of the binary.
type notMeasured struct{ error }

func main() {
	limit, features := 0, ""
	if len(os.Args) == 4 {
		limit, _ = strconv.Atoi(os.Args[2])
		list, err := os.ReadFile(os.Args[3])
		if err == nil {
			features = featureList(string(list))
		}
	}
	if limit <= 0 || features == "" {
		fmt.Fprintln(os.Stderr, "usage: releasecheck <path of the schulkern binary> <limit of the idle memory in bytes> <list of the features>")
		os.Exit(2)
	}
	summary, err := check(os.Args[1], limit, features)
	if err != nil {
		var skipped notMeasured
		if errors.As(err, &skipped) {
			fmt.Fprintln(os.Stderr, "releasecheck: not measured:", err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "releasecheck:", err)
		os.Exit(1)
	}
	fmt.Println("releasecheck: ok (" + summary + ")")
}

func check(binary string, idleLimit int, features string) (summary string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	admin, err := testfx.AdminConfig()
	if err != nil {
		return "", notMeasured{err}
	}
	database, _, err := testfx.CreateClone(ctx, admin)
	if err != nil {
		return "", notMeasured{err}
	}
	defer func() {
		if dropErr := testfx.DropDatabase(context.Background(), admin, database); dropErr != nil && err == nil {
			err = notMeasured{dropErr}
		}
	}()

	// The blob directory of the installation, removed afterwards.
	blobDir, err := os.MkdirTemp("", "schulkern-blobs-")
	if err != nil {
		return "", notMeasured{err}
	}
	defer os.RemoveAll(blobDir)

	// A free port: taken and given back; the binary opens it itself.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", notMeasured{err}
	}
	addr := probe.Addr().String()
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()

	dsn := url.URL{Scheme: "postgres", Host: net.JoinHostPort(admin.Host, strconv.Itoa(int(admin.Port))), Path: "/" + database}
	if admin.Password != "" {
		dsn.User = url.UserPassword(admin.User, admin.Password)
	} else {
		dsn.User = url.User(admin.User)
	}
	if admin.TLSConfig == nil {
		dsn.RawQuery = "sslmode=disable"
	}

	fieldKey := make([]byte, 32)
	_, _ = rand.Read(fieldKey) // never fails
	var log bytes.Buffer
	cmd := exec.Command(binary, "serve")
	// Nothing inherited: the binary gets exactly what an installation gives it.
	cmd.Env = []string{
		"SCHULKERN_ENV=development",
		"SCHULKERN_BASE_URL=http://" + addr,
		"SCHULKERN_LISTEN_ADDR=" + addr,
		"SCHULKERN_DB_URL=" + dsn.String(),
		// The mail server is named, not contacted: nothing asks for a mail here.
		"SMTP_HOST=127.0.0.1",
		"SMTP_PORT=1",
		"SMTP_FROM=schule@demo.schulkern.test",
		"SCHULKERN_BLOB_DIR=" + blobDir,
		"SCHULKERN_FEATURES=" + features,
		"SCHULKERN_FIELD_KEYS=v1:" + hex.EncodeToString(fieldKey),
	}
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		return "", notMeasured{fmt.Errorf("starting %s: %w", binary, err)}
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	running := true
	defer func() {
		if running {
			_ = cmd.Process.Kill()
			<-exited
		}
	}()
	fail := func(format string, args ...any) (string, error) {
		return "", fmt.Errorf(format+"\noutput of the binary:\n%s", append(args, log.String())...)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	status := func(path string) int {
		res, err := client.Get("http://" + addr + path)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	for status("/readyz") != http.StatusOK {
		select {
		case err := <-exited:
			running = false
			return fail("the binary ended before it was ready: %v", err)
		case <-ctx.Done():
			return fail("/readyz did not answer 200 in time (last status %d)", status("/readyz"))
		default:
			// Asks again after a short pause in real time; it does not spin while the binary starts.
			_ = clock.Wait(ctx, 10*time.Millisecond)
		}
	}
	if code := status("/healthz"); code != http.StatusOK {
		return fail("/healthz answered %d", code)
	}
	client.CloseIdleConnections()

	proc, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "status"))
	if err != nil {
		return "", notMeasured{fmt.Errorf("reading the memory of the binary: %w", err)}
	}
	idle, err := residentBytes(string(proc))
	if err != nil {
		return "", notMeasured{err}
	}
	if idle >= idleLimit {
		return fail("the idle binary takes %.1f MB of memory, the limit is %.1f MB (idleRssBytes in ci/budgets.json)", mb(idle), mb(idleLimit))
	}

	sockets, err := listeningSockets(cmd.Process.Pid)
	if err != nil {
		return "", notMeasured{err}
	}
	want := fmt.Sprintf("tcp port %d", port)
	if len(sockets) != 1 || sockets[0] != want {
		return fail("the binary must have exactly one listening socket, %s; it has %d: %s", want, len(sockets), strings.Join(sockets, ", "))
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return "", notMeasured{err}
	}
	select {
	case err := <-exited:
		running = false
		if err != nil {
			return fail("the binary did not exit cleanly on SIGTERM: %v", err)
		}
	case <-ctx.Done():
		return fail("the binary did not exit on SIGTERM in time")
	}
	return fmt.Sprintf("ran with the environment of an installation and the features %s on %s: /healthz and /readyz 200, one listening socket (%s), %.1f MB of memory idle, exit 0 on SIGTERM", features, database, want, mb(idle)), nil
}

// featureList reads e2e/features.txt, one feature per line with comments, as SCHULKERN_FEATURES takes it.
func featureList(text string) string {
	var out []string
	for line := range strings.Lines(text) {
		name, _, _ := strings.Cut(line, "#")
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return strings.Join(out, ",")
}

func mb(bytes int) float64 { return float64(bytes) / (1 << 20) }

// residentBytes reads VmRSS of /proc/<pid>/status: the memory of the process that is in RAM, its own and the pages of the binary it read.
func residentBytes(status string) (int, error) {
	for _, line := range strings.Split(status, "\n") {
		if f := strings.Fields(line); len(f) == 3 && f[0] == "VmRSS:" && f[2] == "kB" {
			kb, err := strconv.Atoi(f[1])
			return kb << 10, err
		}
	}
	return 0, errors.New("/proc/<pid>/status names no VmRSS")
}

// listeningSockets lists the sockets of process pid that accept connections or
// datagrams: TCP sockets in the LISTEN state, bound UDP sockets and listening
// Unix sockets. It reads /proc (Linux): the socket inodes behind the process's
// file descriptors, looked up in the socket tables of its network namespace.
func listeningSockets(pid int) ([]string, error) {
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	entries, err := os.ReadDir(filepath.Join(proc, "fd"))
	if err != nil {
		return nil, fmt.Errorf("reading the file descriptors of the binary: %w", err)
	}
	inodes := map[string]bool{}
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(proc, "fd", entry.Name()))
		if err != nil {
			continue // closed since the listing
		}
		if inode, ok := strings.CutPrefix(target, "socket:["); ok {
			inodes[strings.TrimSuffix(inode, "]")] = true
		}
	}
	if len(inodes) == 0 {
		return nil, errors.New("the binary has no socket at all, although it answers HTTP")
	}

	var found []string
	// table: one socket per line after the header; column `inode` holds the socket's inode.
	table := func(name string, inode int, describe func(fields []string) string) error {
		raw, err := os.ReadFile(filepath.Join(proc, "net", name))
		if err != nil {
			return fmt.Errorf("reading the socket table: %w", err)
		}
		for _, line := range strings.Split(string(raw), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) <= inode || !inodes[fields[inode]] {
				continue
			}
			if what := describe(fields); what != "" {
				found = append(found, what)
			}
		}
		return nil
	}
	// local_address is "<hex address>:<hex port>".
	port := func(local string) string {
		_, hex, _ := strings.Cut(local, ":")
		n, err := strconv.ParseUint(hex, 16, 16)
		if err != nil {
			return "?"
		}
		return strconv.FormatUint(n, 10)
	}
	for _, name := range []string{"tcp", "tcp6"} {
		if err := table(name, 9, func(f []string) string {
			if f[3] != "0A" { // TCP_LISTEN
				return ""
			}
			return "tcp port " + port(f[1])
		}); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"udp", "udp6"} {
		if err := table(name, 9, func(f []string) string { return "udp port " + port(f[1]) }); err != nil {
			return nil, err
		}
	}
	if err := table("unix", 6, func(f []string) string {
		if f[3] != "00010000" { // __SO_ACCEPTCON: a listening socket
			return ""
		}
		return "unix socket " + strings.Join(f[7:], " ")
	}); err != nil {
		return nil, err
	}
	return found, nil
}
