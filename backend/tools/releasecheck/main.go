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
//   - ready, with the jobs of its start done and without a request, it takes less memory than the limit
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
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// notMeasured marks a failure of the check itself, not of the binary.
type notMeasured struct{ error }

// starts of the binary, one after the other: the memory of one start differs from the next by up to 1 MB, and the median is judged.
const starts = 5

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
	idle, summary := make([]int, starts), ""
	var err error
	for i := range idle {
		if idle[i], summary, err = check(os.Args[1], features); err != nil {
			break
		}
	}
	slices.Sort(idle)
	if median := idle[starts/2]; err == nil && median >= limit {
		err = fmt.Errorf("the idle binary takes %.1f MB of memory, the limit is %.1f MB (idleRssBytes in ci/budgets.json)", mb(median), mb(limit))
	}
	if err != nil {
		var skipped notMeasured
		if errors.As(err, &skipped) {
			fmt.Fprintln(os.Stderr, "releasecheck: not measured:", err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "releasecheck:", err)
		os.Exit(1)
	}
	fmt.Printf("releasecheck: ok (%s, %.1f MB of memory idle, the median of %d starts from %.1f to %.1f)\n", summary, mb(idle[starts/2]), starts, mb(idle[0]), mb(idle[starts-1]))
}

// check starts the binary once and returns what it takes idle.
func check(binary, features string) (idle int, summary string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	admin, err := testfx.AdminConfig()
	if err != nil {
		return 0, "", notMeasured{err}
	}
	database, _, err := testfx.CreateClone(ctx, admin)
	if err != nil {
		return 0, "", notMeasured{err}
	}
	defer func() {
		if dropErr := testfx.DropDatabase(context.Background(), admin, database); dropErr != nil && err == nil {
			err = notMeasured{dropErr}
		}
	}()

	// The blob directory of the installation, removed afterwards.
	blobDir, err := os.MkdirTemp("", "schulkern-blobs-")
	if err != nil {
		return 0, "", notMeasured{err}
	}
	defer os.RemoveAll(blobDir)

	// A copy on the disk of the container, whole in the page cache. The kernel maps the cached pages around each one that is read, so the memory of a
	// server depends on what of its file is cached: on the mounted working copy of a developer it was 5 MB less than in CI. This way it is the same
	// everywhere, and the most it can be with the small pages of an unpacked image.
	copied := filepath.Join(blobDir, "schulkern")
	raw, err := os.ReadFile(binary)
	if err != nil {
		return 0, "", notMeasured{err}
	}
	if err := writeInPieces(copied, raw); err != nil {
		return 0, "", notMeasured{err}
	}
	binary = copied

	// A free port: taken and given back; the binary opens it itself.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, "", notMeasured{err}
	}
	addr := probe.Addr().String()
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()

	dsn := admin.Copy()
	dsn.Database = database

	fieldKey := make([]byte, 32)
	_, _ = rand.Read(fieldKey) // never fails
	var log bytes.Buffer
	cmd := exec.Command(binary, "serve")
	// Nothing inherited: the binary gets exactly what an installation gives it.
	cmd.Env = []string{
		"SCHULKERN_ENV=development",
		"SCHULKERN_BASE_URL=http://" + addr,
		"SCHULKERN_LISTEN_ADDR=" + addr,
		"SCHULKERN_DB_URL=" + testfx.DSN(dsn),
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
		return 0, "", notMeasured{fmt.Errorf("starting %s: %w", binary, err)}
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
	fail := func(format string, args ...any) (int, string, error) {
		return 0, "", fmt.Errorf(format+"\noutput of the binary:\n%s", append(args, log.String())...)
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
	if err := settled(ctx, dsn); err != nil {
		return 0, "", notMeasured{err}
	}

	proc, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(cmd.Process.Pid), "status"))
	if err != nil {
		return 0, "", notMeasured{fmt.Errorf("reading the memory of the binary: %w", err)}
	}
	idle, err = residentBytes(string(proc))
	if err != nil {
		return 0, "", notMeasured{err}
	}
	sockets, err := listeningSockets(cmd.Process.Pid)
	if err != nil {
		return 0, "", notMeasured{err}
	}
	want := fmt.Sprintf("tcp port %d", port)
	if len(sockets) != 1 || sockets[0] != want {
		return fail("the binary must have exactly one listening socket, %s; it has %d: %s", want, len(sockets), strings.Join(sockets, ", "))
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return 0, "", notMeasured{err}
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
	return idle, fmt.Sprintf("ran with the environment of an installation and the features %s on %s: /healthz and /readyz 200, one listening socket (%s), exit 0 on SIGTERM", features, database, want), nil
}

// writeInPieces writes the program in the pieces of io.Copy, as a container runtime unpacks it from an image. One write of the whole file lets some file
// systems keep it in pages of 2 MB, and the first read in such a page counts all of it: the same server seemed to take half as much again on the runner of CI.
func writeInPieces(path string, program []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	for piece := range slices.Chunk(program, 32<<10) {
		if _, err := file.Write(piece); err != nil {
			file.Close()
			return err
		}
	}
	return file.Close()
}

// settled waits until no job is due or running: the maintenance of the last night runs right after a start, and whether it had ended decided the measured
// memory.
func settled(ctx context.Context, db *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, db)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	for {
		var open bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM background_jobs WHERE status = 'RUNNING' OR status = 'QUEUED' AND run_at <= $1)`,
			clock.SystemClock{}.Now()).Scan(&open); err != nil || !open {
			return err
		}
		if err := clock.Wait(ctx, 10*time.Millisecond); err != nil {
			return err
		}
	}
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
