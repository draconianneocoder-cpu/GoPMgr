// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

// The native fixture reads until EOF, then independently checks the complete
// frame and its metadata before using the kernel-admitted socket.
func readFixtureBootstrap() *interopv1.Bootstrap {
	frame, err := io.ReadAll(io.LimitReader(os.Stdin, 4097))
	if err != nil || len(frame) > 4096 {
		return nil
	}
	size, prefix := binary.Uvarint(frame)
	if prefix <= 0 || size != uint64(len(frame)-prefix) {
		return nil
	}
	bootstrap := new(interopv1.Bootstrap)
	if err := proto.Unmarshal(frame[prefix:], bootstrap); err != nil {
		return nil
	}
	remaining := time.Until(time.UnixMilli(bootstrap.ExpiresUnixMs))
	if bootstrap.Version != 1 || bootstrap.WorkerId != "fixture-worker" ||
		bootstrap.OperationId != "fixture-operation" || bootstrap.TransportId != "uds" ||
		bootstrap.Address == "" || len(bootstrap.Credential) != 32 ||
		remaining <= 0 || remaining > 60*time.Second ||
		bootstrap.MinimumProtocol.GetMajor() != 1 || bootstrap.MinimumProtocol.GetMinor() != 0 ||
		bootstrap.MaximumProtocol.GetMajor() != 1 || bootstrap.MaximumProtocol.GetMinor() != 2 {
		return nil
	}
	return bootstrap
}

func TestBootstrapLimitsEntireFrame(t *testing.T) {
	endpoint := ipc.Descriptor{TransportID: "uds", Address: "/tmp/worker.sock"}
	expires := time.UnixMilli(1000)
	// These fixed encodings use 83 bytes other than the operation ID,
	// including the frame prefix and the field's tag and length.
	identity := bootstrapIdentity{operationID: strings.Repeat("o", 4013), workerID: "worker"}
	frame, err := encodeBootstrap(identity, endpoint, expires)
	if err != nil {
		t.Fatal(err)
	}
	if len(frame) != 4096 || !bytes.Equal(frame[:2], []byte{0xfe, 0x1f}) {
		t.Fatalf("frame has %d bytes or an unexpected length prefix", len(frame))
	}
	identity.operationID += "o"
	if frame, err := encodeBootstrap(identity, endpoint, expires); frame != nil || err == nil {
		t.Fatal("accepted bootstrap whose body fits but whose full frame exceeds the cap")
	}
}

func TestExpiredBootstrapWritesNothing(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
	if err := sendBootstrap(writer, []byte{1, 2, 3}, time.Now().Add(-time.Second)); !errors.Is(err, errBootstrapExpired) {
		t.Fatalf("expired bootstrap write returned %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(reader); len(data) != 0 || err != nil {
		t.Fatalf("expired bootstrap emitted %d bytes, read error %v", len(data), err)
	}
}

func TestBootstrapCreatesDistinctLaunchCredentials(t *testing.T) {
	identity := bootstrapIdentity{operationID: "op", workerID: "worker"}
	endpoint := ipc.Descriptor{TransportID: "uds", Address: "/tmp/worker.sock"}
	expires := time.UnixMilli(1000)
	var credentials [2][32]byte
	defer clear(credentials[:])
	for i := range credentials {
		frame, err := encodeBootstrap(identity, endpoint, expires)
		if err != nil {
			t.Fatal(err)
		}
		_, prefix := binary.Uvarint(frame)
		if prefix <= 0 {
			t.Fatal("invalid frame prefix")
		}
		message := new(interopv1.Bootstrap)
		err = proto.Unmarshal(frame[prefix:], message)
		clear(frame)
		if err != nil || len(message.Credential) != 32 {
			t.Fatal("invalid bootstrap credential field")
		}
		copy(credentials[i][:], message.Credential)
		clear(message.Credential)
	}
	if credentials[0] == credentials[1] {
		t.Fatal("two independently prepared launches used the same credential")
	}
}

func TestStalledBootstrapWriteHonorsPipeDeadline(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
	frame := make([]byte, 4096)
	if err := writer.SetWriteDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := writer.Write(frame); err != nil {
			if !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatal(err)
			}
			break
		}
	}
	if err := writer.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- sendBootstrap(writer, frame, time.Now().Add(100*time.Millisecond)) }()
	select {
	case err := <-result:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stalled bootstrap write returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stalled bootstrap write exceeded the test watchdog")
	}
}

const startupDiagnosticFixture = "private fixture worker output"

func rejectFixtureBootstrap(exitCode int) int {
	if readFixtureBootstrap() == nil {
		return 98
	}
	// Keep coverage-counter diagnostics out of the subprocess's stderr.
	if err := os.Setenv("GOCOVERDIR", "."); err != nil {
		return 97
	}
	if _, err := os.Stderr.WriteString(startupDiagnosticFixture); err != nil {
		return 99
	}
	return exitCode
}

func TestSupervisorReportsTypedBootstrapExit(t *testing.T) {
	var owner supervisor
	closeFault := errors.New("fixture endpoint cleanup failure")
	for _, test := range []struct {
		role     string
		exitCode int
		reason   workerStartupFailure
		closeErr error
	}{
		{"worker-test-bootstrap-refused", 20, workerBootstrapRefused, nil},
		{"worker-test-bootstrap-expired", 24, workerBootstrapExpired, closeFault},
	} {
		t.Run(test.role, func(t *testing.T) {
			var transport ipc.Transport = ipc.UnixTransport{}
			if test.closeErr != nil {
				transport = closeErrorTransport{closeErr: test.closeErr}
			}
			run, err := owner.start(transport, makeWorkerLaunch(t, test.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			address := run.endpoint.Descriptor().Address
			select {
			case <-run.done:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not exit after receiving bootstrap")
			}
			if run.state == nil || run.state.ExitCode() != test.exitCode || run.escalated {
				t.Fatalf("process state = %v, escalated = %v", run.state, run.escalated)
			}
			err = run.shutdown()
			var failure workerStartupFailure
			if !errors.As(err, &failure) || failure != test.reason || failure.Code() != "PLUGIN_START_FAILED" {
				t.Fatalf("exit %d did not produce its typed startup failure", test.exitCode)
			}
			if test.closeErr != nil && !errors.Is(err, test.closeErr) {
				t.Fatal("process classification hid the cleanup failure")
			}
			wantStderr := diagnosticCounts{withinWindow: uint64(len(startupDiagnosticFixture)), complete: true}
			if run.stderr != wantStderr {
				t.Fatalf("stderr counts = %+v, want %+v", run.stderr, wantStderr)
			}
			if strings.Contains(err.Error(), startupDiagnosticFixture) {
				t.Fatal("startup failure exposed worker output")
			}
			if _, err := os.Lstat(address); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("endpoint after bootstrap exit: %v, want not exist", err)
			}
		})
	}
	fresh, err := owner.reserve("fixture")
	if err != nil {
		t.Fatal("handled startup failure prevented a later launch")
	}
	fresh.finish(false)
}

type closeErrorTransport struct {
	ipc.UnixTransport
	closeErr error
}

func (t closeErrorTransport) Listen() (ipc.Endpoint, error) {
	endpoint, err := t.UnixTransport.Listen()
	if err != nil {
		return nil, err
	}
	return closeErrorEndpoint{Endpoint: endpoint, closeErr: t.closeErr}, nil
}

type closeErrorEndpoint struct {
	ipc.Endpoint
	closeErr error
}

func (e closeErrorEndpoint) Close() error {
	return errors.Join(e.Endpoint.Close(), e.closeErr)
}
