// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import com.google.protobuf.ByteString;
import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.Arrays;
import java.util.HexFormat;
import java.util.concurrent.atomic.AtomicReference;
import org.gopmgr.interop.v1.BootstrapContract.Bootstrap;
import org.gopmgr.interop.v1.Session.ProtocolVersion;

public final class BootstrapReaderFixture {
  private static final Clock STARTUP_CLOCK =
      Clock.fixed(Instant.ofEpochMilli(900), ZoneOffset.UTC);
  // Independently specified V1 frame with a synthetic 32-byte credential.
  private static final byte[] VALID = HexFormat.of().parseHex(
      "54080112026f701a06776f726b657222037564732a102f746d702f776f726b65722e736f636b3220"
          + "a5".repeat(32) + "38e807420208014a0408011002");

  private BootstrapReaderFixture() {}

  public static void verify() throws Exception {
    var input = new TrackingInput(VALID);
    var startup = BootstrapReader.read(input, STARTUP_CLOCK);
    require(input.closed, "valid input closed");
    require(startup.operationId().equals("op") && startup.workerId().equals("worker"),
        "startup identity");
    require(startup.transportId().equals("uds") && startup.address().equals("/tmp/worker.sock"),
        "Unix endpoint");
    byte[] sample = new byte[32];
    Arrays.fill(sample, (byte) 0xa5);
    require(startup.credential().equals(ByteString.copyFrom(sample)), "credential bytes");
    require(startup.expiresUnixMs() == 1000 && startup.minimum().getMajor() == 1
        && startup.minimum().getMinor() == 0 && startup.maximum().getMinor() == 2,
        "expiry and protocol range");
    require(!startup.toString().contains(startup.address())
        && !startup.toString().contains(startup.workerId()), "safe startup summary");

    var base = Bootstrap.parseFrom(Arrays.copyOfRange(VALID, 1, VALID.length));
    byte[] exact = encode(base.toBuilder().setOperationId("x".repeat(4011)).build());
    require(exact.length == 4096, "boundary fixture size");
    BootstrapReader.read(new TrackingInput(exact), STARTUP_CLOCK);
    reject(encode(base.toBuilder().setOperationId("x".repeat(4012)).build()), 20, "oversize");
    reject(new byte[] {}, 20, "missing prefix");
    reject(new byte[] {(byte) 0x80}, 20, "truncated prefix");
    reject(new byte[] {(byte) 0x81, 0, 1}, 20, "noncanonical prefix");
    reject(new byte[] {(byte) 0x80, (byte) 0x80, 1}, 20, "prefix too long");
    reject(new byte[] {0}, 20, "empty frame");
    reject(new byte[] {1, 0}, 20, "invalid protobuf");
    reject(Arrays.copyOf(VALID, VALID.length - 1), 20, "truncated payload");
    reject(Arrays.copyOf(VALID, VALID.length + 1), 20, "trailing data");
    reject(encode(base.toBuilder().setVersion(2).build()), 20, "unknown version");
    reject(encode(base.toBuilder().clearWorkerId().build()), 20, "empty worker identity");
    reject(encode(base.toBuilder().setTransportId("tcp").build()), 20, "unknown transport");
    reject(encode(base.toBuilder().setAddress("relative.sock").build()), 20, "relative Unix path");
    reject(encode(base.toBuilder().setAddress("/tmp/worker\0.sock").build()), 20, "NUL in path");
    var pipe = base.toBuilder().setTransportId("npipe-async");
    reject(encode(pipe.setAddress("\\\\other-server\\pipe\\worker").build()), 20, "remote pipe");
    var pipeAddress = "\\\\.\\pipe\\worker";
    require(BootstrapReader.read(new TrackingInput(encode(pipe.setAddress(pipeAddress).build())),
        STARTUP_CLOCK).address().equals(pipeAddress), "local pipe metadata");
    reject(encode(base.toBuilder().clearCredential().build()), 20, "missing credential");
    reject(encode(base.toBuilder().clearMaximumProtocol().build()), 20, "missing protocol bound");
    reject(encode(base.toBuilder().setMinimumProtocol(
        ProtocolVersion.newBuilder().setMajor(1).setMinor(-1)).build()), 20,
        "inverted unsigned protocol range");
    reject(encode(base.toBuilder().setExpiresUnixMs(900).build()), 24, "expiry equality");
    reject(encode(base.toBuilder().setExpiresUnixMs(899).build()), 24, "past expiry");
    reject(encode(base.toBuilder().clearExpiresUnixMs().build()), 20, "missing expiry");
    var now = new AtomicReference<>(STARTUP_CLOCK.instant());
    try {
      BootstrapReader.read(new TrackingInput(VALID) {
        @Override
        public void close() throws IOException {
          super.close();
          now.set(Instant.ofEpochMilli(1000));
        }
      }, now::get);
      throw new AssertionError("expiry during close accepted");
    } catch (BootstrapReader.Rejected rejection) {
      require(rejection.exitCode() == 24, "expiry during close");
    }

    TrackingInput closeFailure = new TrackingInput(new byte[] {}) {
      @Override
      public void close() throws IOException {
        super.close();
        throw new IOException("private fixture close");
      }
    };
    expectRejection(closeFailure, 20, "input close error");
    require(closeFailure.closed, "attempted close on frame rejection");
    var partial = new PartialInputFailure();
    expectRejection(partial, 20, "partial input read error");
    require(partial.received != null && partial.written, "partial read reached payload buffer");
    require(Arrays.equals(partial.received, new byte[partial.received.length]),
        "partial payload cleared after read failure");
    System.out.println("G1 Java bootstrap fixtures passed.");
  }

  private static void reject(byte[] frame, int code, String scenario) throws IOException {
    var input = new TrackingInput(frame);
    expectRejection(input, code, scenario);
    require(input.closed, scenario + " closed");
  }

  private static void expectRejection(InputStream input, int code, String scenario)
      throws IOException {
    try {
      BootstrapReader.read(input, STARTUP_CLOCK);
      throw new AssertionError(scenario + " accepted");
    } catch (BootstrapReader.Rejected rejection) {
      require(rejection.exitCode() == code, scenario + " exit code");
      require(rejection.getCause() == null && rejection.getSuppressed().length == 0
          && !rejection.getMessage().contains("private fixture"), scenario + " safe error");
    }
  }

  private static byte[] encode(Bootstrap bootstrap) throws IOException {
    var out = new ByteArrayOutputStream();
    bootstrap.writeDelimitedTo(out);
    return out.toByteArray();
  }

  private static void require(boolean condition, String scenario) {
    if (!condition) {
      throw new AssertionError(scenario);
    }
  }

  private static final class PartialInputFailure extends InputStream {
    private byte[] received;
    private boolean written;

    @Override
    public int read() {
      return 8; // A canonical prefix with eight payload bytes.
    }

    @Override
    public int read(byte[] destination, int offset, int length) throws IOException {
      received = destination;
      destination[offset] = (byte) 0xa5;
      written = destination[offset] != 0;
      throw new IOException("private fixture read");
    }
  }

  private static class TrackingInput extends ByteArrayInputStream {
    boolean closed;

    TrackingInput(byte[] bytes) {
      super(bytes);
    }

    @Override
    public void close() throws IOException {
      closed = true;
      super.close();
    }
  }
}
