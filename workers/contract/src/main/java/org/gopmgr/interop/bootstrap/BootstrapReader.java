// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import com.google.protobuf.ByteString;
import java.io.IOException;
import java.io.InputStream;
import java.time.InstantSource;
import java.util.Arrays;
import org.gopmgr.interop.v1.BootstrapContract.Bootstrap;
import org.gopmgr.interop.v1.Session.ProtocolVersion;

/** Reads the host-owned bootstrap pipe once and closes the input. */
public final class BootstrapReader {
  private static final int MAX_FRAME_BYTES = 4096;
  private static final int MALFORMED = 20;
  private static final int EXPIRED = 24;
  private static final String LOCAL_PIPE_PREFIX = "\\\\.\\pipe\\";

  private BootstrapReader() {}

  /**
   * Reads one frame and checks EOF before handing off startup data. The host
   * owns the pipe write deadline and closes its writer before publication.
   */
  public static Startup read(InputStream input, InstantSource clock) throws Rejected {
    Bootstrap frame;
    try (input) {
      frame = readFrame(input);
      validate(frame);
    } catch (IOException failure) {
      // Drop parse and read errors, including any suppressed close failure.
      throw new Rejected(MALFORMED);
    }
    if (frame.getExpiresUnixMs() <= clock.millis()) {
      throw new Rejected(EXPIRED);
    }
    return new Startup(frame.getOperationId(), frame.getWorkerId(),
        frame.getTransportId(), frame.getAddress(), frame.getCredential(),
        frame.getExpiresUnixMs(), frame.getMinimumProtocol(), frame.getMaximumProtocol());
  }

  private static Bootstrap readFrame(InputStream input) throws IOException {
    int first = input.read();
    if (first < 0) {
      throw new Rejected(MALFORMED);
    }
    int length = first;
    int prefixBytes = 1;
    if ((first & 0x80) != 0) {
      int second = input.read();
      // Only canonical one- and two-byte prefixes can fit the frame limit.
      if (second <= 0 || second >= 0x80) {
        throw new Rejected(MALFORMED);
      }
      length = (first & 0x7f) | (second << 7);
      prefixBytes++;
    }
    if (length == 0 || length > MAX_FRAME_BYTES - prefixBytes) {
      throw new Rejected(MALFORMED);
    }

    byte[] payload = new byte[length];
    try {
      // The extra read verifies EOF and never becomes part of the frame.
      if (input.readNBytes(payload, 0, length) != length || input.read() != -1) {
        throw new Rejected(MALFORMED);
      }
      return Bootstrap.parseFrom(payload);
    } finally {
      Arrays.fill(payload, (byte) 0);
    }
  }

  private static void validate(Bootstrap frame) throws Rejected {
    ProtocolVersion minimum = frame.getMinimumProtocol();
    ProtocolVersion maximum = frame.getMaximumProtocol();
    if (frame.getVersion() != 1 || frame.getOperationId().isEmpty()
        || frame.getWorkerId().isEmpty() || frame.getCredential().size() != 32
        || frame.getExpiresUnixMs() <= 0
        || minimum.getMajor() != 1 || maximum.getMajor() != 1
        || Integer.compareUnsigned(minimum.getMinor(), maximum.getMinor()) > 0
        || !isLocalEndpoint(frame.getTransportId(), frame.getAddress())) {
      throw new Rejected(MALFORMED);
    }
  }

  private static boolean isLocalEndpoint(String transport, String address) {
    if (address.indexOf(0) >= 0) {
      return false;
    }
    return switch (transport) {
      case "uds" -> address.startsWith("/") && address.length() > 1;
      case "npipe-async" ->
          address.startsWith(LOCAL_PIPE_PREFIX) && address.length() > LOCAL_PIPE_PREFIX.length();
      default -> false;
    };
  }

  public record Startup(String operationId, String workerId, String transportId, String address,
      ByteString credential, long expiresUnixMs, ProtocolVersion minimum, ProtocolVersion maximum) {
    @Override
    public String toString() {
      return "Worker bootstrap metadata";
    }
  }

  public static final class Rejected extends IOException {
    private final int exitCode;

    private Rejected(int exitCode) {
      super(exitCode == EXPIRED ? "Worker bootstrap expired." : "Worker bootstrap refused.");
      this.exitCode = exitCode;
    }

    public int exitCode() {
      return exitCode;
    }
  }
}
