// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package ipc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const pipeTestTimeout = 15 * time.Second
const fixtureAddressEnv = "GOPMGR_IPC_TEST_ADDRESS"
const fixtureIntruderEnv = "GOPMGR_IPC_TEST_INTRUDER"

func TestPipeEndpointAdmitsOnlyRegisteredProcessAndTransfersConnection(t *testing.T) {
	endpoint, accepted := openPipeFixture(t)
	var limit uint32
	if err := windows.GetNamedPipeInfo(endpoint.handle, nil, nil, nil, &limit); err != nil || limit != 1 {
		t.Fatalf("kernel pipe instance limit = %d, error %v", limit, err)
	}
	sd, err := windows.GetSecurityInfo(endpoint.handle, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	expectedTrustee, err := windows.SecurityDescriptorFromString("D:(A;;GR;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	_, wantTrustee, wantOK := strings.Cut(expectedTrustee.String(), ";;;")
	_, gotTrustee, gotOK := strings.Cut(sd.String(), ";;;")
	acl, _, err := sd.DACL()
	control, _, controlErr := sd.Control()
	if err != nil || controlErr != nil || acl == nil || acl.AceCount != 1 ||
		control&windows.SE_DACL_PROTECTED == 0 || !wantOK || !gotOK || gotTrustee != wantTrustee {
		t.Fatalf("worker pipe DACL is not the protected owner-only ACL: %s (%v, %v)", sd.String(), err, controlErr)
	}

	waitPipeRefusal(t, endpoint, 1)

	ctx, cancel := context.WithTimeout(context.Background(), pipeTestTimeout)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPipeWorkerFixture$")
	command.Env = append(os.Environ(), fixtureAddressEnv+"="+endpoint.Descriptor().Address)
	gate, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	command.Stdout, command.Stderr = &output, &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	const expectedReply = "host"
	if err := endpoint.Expect(command.Process.Pid); err != nil {
		cancel()
		_ = command.Wait()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	finished := false
	t.Cleanup(func() {
		cancel()
		if !finished {
			<-done
		}
	})
	waitPipeRefusal(t, endpoint, 2)
	if _, err := gate.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := gate.Close(); err != nil {
		t.Fatal(err)
	}

	result := awaitPipeAccept(t, accepted)
	if result.err != nil {
		t.Fatal(result.err)
	}
	conn := result.conn
	defer conn.Close()
	if err := endpoint.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := endpoint.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("accept after transfer = %v, want closed", err)
	}
	if err := conn.SetDeadline(time.Now().Add(pipeTestTimeout)); err != nil {
		t.Fatal(err)
	}
	var payload [6]byte
	if _, err := io.ReadFull(conn, payload[:]); err != nil || string(payload[:]) != "worker" {
		t.Fatalf("read from admitted pipe after listener close: %q, %v", payload, err)
	}
	if _, err := io.WriteString(conn, expectedReply); err != nil {
		t.Fatal(err)
	}
	err = <-done
	finished = true
	if err != nil {
		t.Fatalf("worker fixture failed: %v\n%s", err, output.String())
	}
}

func TestPipeWorkerFixture(t *testing.T) {
	address := os.Getenv(fixtureAddressEnv)
	if address == "" {
		t.Skip("worker subprocess fixture")
	}
	var gate [1]byte
	if _, err := io.ReadFull(os.Stdin, gate[:]); err != nil {
		t.Fatal(err)
	}
	conn := dialPipeFixture(t, address)
	defer conn.Close()
	if _, err := io.WriteString(conn, "worker"); err != nil {
		t.Fatal(err)
	}
	var reply [4]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil || string(reply[:]) != "host" {
		t.Fatalf("worker fixture reply: %q, %v", reply, err)
	}
}

// A process that adds an instance could receive the worker's connection
// (TPT-009, TPT-023). It is tried from another process, without the flag that
// asks for the first instance.
func TestPipeTakesNoSecondInstance(t *testing.T) {
	intrude := func(address string) string {
		ctx, cancel := context.WithTimeout(t.Context(), pipeTestTimeout)
		defer cancel()
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPipeIntruderFixture$")
		command.Env = append(os.Environ(), fixtureIntruderEnv+"="+address)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("intruder: %v\n%s", err, output)
		}
		result, _, _ := strings.Cut(string(output), "\n")
		return strings.TrimSpace(result)
	}
	endpoint, err := (PipeTransport{}).Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = endpoint.Close() })
	if got, want := intrude(endpoint.Descriptor().Address), windows.ERROR_PIPE_BUSY.Error(); got != want {
		t.Errorf("second instance of the worker's pipe: %q, want %q", got, want)
	}
	// The same attempt succeeds on a pipe that allows more instances.
	open := createSharedPipe(t, `\\.\pipe\gopmgr-test-`+rand.Text())
	if got := intrude(open); got != "created" {
		t.Errorf("second instance of a shared pipe: %q, want it created", got)
	}
}

func TestPipeIntruderFixture(t *testing.T) {
	address := os.Getenv(fixtureIntruderEnv)
	if address == "" {
		t.Skip("intruder subprocess fixture")
	}
	if handle, err := newSharedPipe(address); err != nil {
		fmt.Println(err)
	} else {
		fmt.Println("created")
		_ = windows.CloseHandle(handle)
	}
}

// If a name could be guessed, a process could create the pipe first and wait
// for the worker there. The host must then refuse to use the name (TPT-006).
func TestPipeRefusesANameInUse(t *testing.T) {
	nonce := bytes.Repeat([]byte{0x5a}, 16)
	previous := rand.Reader
	t.Cleanup(func() { rand.Reader = previous })
	rand.Reader = bytes.NewReader(nonce)
	createSharedPipe(t, `\\.\pipe\gopmgr-worker-`+hex.EncodeToString(nonce))
	endpoint, err := (PipeTransport{}).Listen()
	if err == nil {
		_ = endpoint.Close()
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("listen on a name in use: %v, want access denied", err)
	}
}

// createSharedPipe makes a pipe to which any process of this user can add
// instances.
func createSharedPipe(t *testing.T, name string) string {
	t.Helper()
	handle, err := newSharedPipe(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(handle) })
	return name
}

func newSharedPipe(name string) (windows.Handle, error) {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	return windows.CreateNamedPipe(path, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_BYTE|windows.PIPE_WAIT, windows.PIPE_UNLIMITED_INSTANCES, 4096, 4096, 0, nil)
}

func TestPipeCloseRetiresPendingConnect(t *testing.T) {
	endpoint, accepted := openPipeFixture(t)
	ticker := time.NewTicker(5 * time.Millisecond)
	t.Cleanup(ticker.Stop)
	deadline := time.After(pipeTestTimeout)
	for {
		endpoint.mu.Lock()
		pending := endpoint.pending != nil
		endpoint.mu.Unlock()
		if pending {
			break
		}
		select {
		case <-ticker.C:
		case <-deadline:
			t.Fatal("pipe did not reach pending connect")
		}
	}
	closed := make(chan error, 1)
	go func() { closed <- endpoint.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(pipeTestTimeout):
		t.Fatal("listener did not close")
	}
	if result := awaitPipeAccept(t, accepted); result.conn != nil || !errors.Is(result.err, net.ErrClosed) {
		t.Fatalf("pending accept returned %v, %v", result.conn, result.err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), pipeTestTimeout)
	defer cancel()
	conn, err := winio.DialPipeContext(ctx, endpoint.Descriptor().Address)
	if conn != nil {
		_ = conn.Close()
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pipe instance remains after Close: %v", err)
	}
}

func openPipeFixture(t *testing.T) (*pipeEndpoint, <-chan pipeAcceptResult) {
	t.Helper()
	endpoint, err := (PipeTransport{}).Listen()
	if err != nil {
		t.Fatal(err)
	}
	return endpoint.(*pipeEndpoint), startPipeAccept(t, endpoint)
}

func dialPipeFixture(t *testing.T, address string) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), pipeTestTimeout)
	defer cancel()
	conn, err := winio.DialPipeContext(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(pipeTestTimeout)); err != nil {
		t.Fatal(err)
	}
	return conn
}

func waitPipeRefusal(t *testing.T, endpoint Endpoint, total uint64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), pipeTestTimeout)
	defer cancel()
	// The endpoint can refuse and disconnect the client between the client's
	// CreateFile and the pipe query go-winio makes before DialPipeContext
	// returns. That query then fails with ERROR_PIPE_NOT_CONNECTED, which is
	// the same refusal seen earlier than a read would see it.
	var n int
	conn, err := winio.DialPipeContext(ctx, endpoint.Descriptor().Address)
	if err == nil {
		defer conn.Close()
		if err = conn.SetDeadline(time.Now().Add(pipeTestTimeout)); err != nil {
			t.Fatal(err)
		}
		var payload [1]byte
		n, err = conn.Read(payload[:])
	}
	disconnected := errors.Is(err, io.EOF) || errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
		errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) || errors.Is(err, windows.ERROR_NO_DATA)
	if n != 0 || !disconnected || endpoint.Refused() != total {
		t.Fatalf("pipe refusal: read %d, error %v, count %d (want %d)", n, err, endpoint.Refused(), total)
	}
}

type pipeAcceptResult struct {
	conn net.Conn
	err  error
}

func startPipeAccept(t *testing.T, endpoint Endpoint) <-chan pipeAcceptResult {
	t.Helper()
	result := make(chan pipeAcceptResult, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := endpoint.Listener().Accept()
		result <- pipeAcceptResult{conn, err}
	}()
	t.Cleanup(func() {
		timer := time.NewTimer(pipeTestTimeout)
		defer timer.Stop()
		closed := make(chan error, 1)
		go func() { closed <- endpoint.Close() }()
		select {
		case err := <-closed:
			if err != nil {
				t.Errorf("close worker pipe fixture: %v", err)
			}
		case <-timer.C:
			t.Error("worker pipe fixture did not close")
			return
		}
		select {
		case <-done:
		case <-timer.C:
			t.Error("worker pipe fixture accept did not stop")
			return
		}
		select {
		case entry := <-result:
			if entry.conn != nil {
				_ = entry.conn.Close()
			}
		default:
		}
	})
	return result
}

func awaitPipeAccept(t *testing.T, result <-chan pipeAcceptResult) pipeAcceptResult {
	t.Helper()
	select {
	case entry := <-result:
		return entry
	case <-time.After(pipeTestTimeout):
		t.Fatal("worker pipe accept did not return")
		return pipeAcceptResult{}
	}
}
