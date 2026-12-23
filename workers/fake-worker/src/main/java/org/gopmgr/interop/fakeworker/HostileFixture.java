// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.fakeworker;

import io.grpc.Channel;
import io.grpc.Metadata;
import io.grpc.Status;
import io.grpc.StatusException;
import io.grpc.stub.BlockingClientCall;
import io.grpc.stub.MetadataUtils;
import java.io.IOException;
import java.net.ConnectException;
import java.net.UnixDomainSocketAddress;
import java.nio.channels.AsynchronousFileChannel;
import java.nio.channels.SocketChannel;
import java.nio.file.FileSystemException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import org.gopmgr.interop.bootstrap.BootstrapReader;
import org.gopmgr.interop.transport.WatchedPipe;
import org.gopmgr.interop.v1.Records.ProjectHeader;
import org.gopmgr.interop.v1.Records.ScheduleRecord;
import org.gopmgr.interop.v1.Session.HostCommand;
import org.gopmgr.interop.v1.Session.JobProgress;
import org.gopmgr.interop.v1.Session.WorkerEvent;
import org.gopmgr.interop.v1.WorkerSessionGrpc;
import org.gopmgr.interop.v1.WorkerSessionGrpc.WorkerSessionBlockingV2Stub;

/** What a broken or hostile worker does, for the scenarios of transport design section 8. */
final class HostileFixture {
  static final String CHILD = "child";
  private static final int REPLAYS = 10;

  private HostileFixture() {}

  /** Starts a second Java process, as a worker must not, and waits until it runs. */
  static void startChild() throws IOException, InterruptedException {
    var child = new ProcessBuilder(
        Path.of(System.getProperty("java.home"), "bin", "java").toString(), "-Xmx16m",
        "-cp", System.getProperty("java.class.path"), SessionFixture.class.getName(), CHILD)
        .redirectOutput(ProcessBuilder.Redirect.DISCARD)
        .redirectError(ProcessBuilder.Redirect.DISCARD)
        .start();
    while (!Files.exists(childMarker(child.pid()))) {
      if (child.waitFor(10, TimeUnit.MILLISECONDS)) {
        throw new IOException("the child process ended by itself");
      }
    }
  }

  /** Outlives every wait of the tests. It does not read its input, which ends with the parent. */
  static void runChild() {
    try {
      Files.createFile(childMarker(ProcessHandle.current().pid()));
      Thread.sleep(120_000);
    } catch (IOException | InterruptedException failure) {
      System.exit(1);
    }
  }

  private static Path childMarker(long pid) {
    return Path.of("child-" + pid);
  }

  /** Sends until a write waits, says so, and goes on until the session ends. */
  static int flood(BlockingClientCall<WorkerEvent, HostCommand> stream, long sequence)
      throws IOException, InterruptedException {
    try {
      while (true) {
        try {
          if (!stream.write(progress(sequence), 500, TimeUnit.MILLISECONDS)) {
            return SessionFixture.SESSION_ERROR;
          }
          sequence++;
        } catch (TimeoutException full) {
          break;
        }
      }
      Files.createFile(Path.of("blocked"));
      // gRPC can still make room, so this goes on until the session ends.
      while (stream.write(progress(sequence))) {
        sequence++;
      }
      return SessionFixture.SESSION_ERROR;
    } catch (StatusException ended) {
      return ended.getStatus().getCode() == Status.Code.UNAVAILABLE
          ? SessionFixture.CANCELLED : SessionFixture.SESSION_ERROR;
    }
  }

  /**
   * Fills the pipe until a write is stuck in it, says so, and leaves when the host cancels. gRPC
   * holds messages back at about the size of the pipe, but not the metadata of a call.
   */
  static int leaveWithStuckWrite(Channel channel, BlockingClientCall<WorkerEvent, HostCommand> stream)
      throws IOException, InterruptedException {
    var headers = new Metadata();
    headers.put(Metadata.Key.of("x-filler", Metadata.ASCII_STRING_MARSHALLER), "X".repeat(2 << 20));
    WorkerSessionGrpc.newBlockingV2Stub(channel)
        .withInterceptors(MetadataUtils.newAttachHeadersInterceptor(headers)).connect();
    if (!WatchedPipe.awaitStuckWrite()) {
      return SessionFixture.NO_STUCK_WRITE;
    }
    Files.createFile(Path.of("stuck"));
    try {
      HostCommand next = stream.read();
      return next != null && next.hasCancel() ? SessionFixture.CANCELLED : SessionFixture.UNEXPECTED_MESSAGE;
    } catch (StatusException ended) {
      return ended.getStatus().getCode() == Status.Code.UNAVAILABLE
          ? SessionFixture.CANCELLED : SessionFixture.SESSION_ERROR;
    }
  }

  private static WorkerEvent progress(long sequence) {
    return WorkerEvent.newBuilder().setJobId("fixture-job").setSequence(sequence)
        .setProgress(JobProgress.newBuilder().setProcessed(sequence)).build();
  }

  /** Waits for the credit, then sends one message over the transport's limit of 4 MiB. */
  static int sendOversized(BlockingClientCall<WorkerEvent, HostCommand> stream, long sequence)
      throws InterruptedException, StatusException {
    HostCommand credit = stream.read();
    if (credit == null || !credit.hasRecordCredit()) {
      return SessionFixture.UNEXPECTED_MESSAGE;
    }
    try {
      stream.write(WorkerEvent.newBuilder().setJobId("fixture-job").setSequence(sequence)
          .setRecord(ScheduleRecord.newBuilder().setProject(
              ProjectHeader.newBuilder().setReaderId("r".repeat((4 << 20) + 1)))).build());
      stream.read();
      return SessionFixture.SESSION_ERROR;
    } catch (StatusException refused) {
      // The refusal, or the end of the connection if that came first.
      return switch (refused.getStatus().getCode()) {
        case RESOURCE_EXHAUSTED, UNAVAILABLE -> SessionFixture.CANCELLED;
        default -> SessionFixture.SESSION_ERROR;
      };
    }
  }

  /** Uses the accepted proof again, then opens a second connection. Returns 0 if all are refused. */
  static int replay(WorkerSessionBlockingV2Stub stub, BootstrapReader.Startup startup)
      throws InterruptedException {
    for (int i = 0; i < REPLAYS; i++) {
      var again = stub.withDeadlineAfter(5, TimeUnit.SECONDS).connect();
      try {
        again.read();
        return SessionFixture.REPLAY_ADMITTED;
      } catch (StatusException refused) {
        if (refused.getStatus().getCode() != Status.Code.UNAUTHENTICATED) {
          return SessionFixture.SESSION_ERROR;
        }
      } finally {
        again.cancel("fixture finished", null);
      }
    }
    return secondConnectionRefused(startup) ? 0 : SessionFixture.SECOND_CONNECTION_ADMITTED;
  }

  /**
   * The address worked for the first connection. On Unix the host has removed it since. On Windows
   * it lasts as long as that connection, and another process could take a name that is free.
   */
  private static boolean secondConnectionRefused(BootstrapReader.Startup startup) {
    var address = Path.of(startup.address());
    boolean unix = startup.transportId().equals("uds");
    try {
      if (unix) {
        SocketChannel.open(UnixDomainSocketAddress.of(address)).close();
      } else {
        AsynchronousFileChannel.open(address, StandardOpenOption.READ, StandardOpenOption.WRITE).close();
      }
      return false;
    } catch (IOException refused) {
      if (unix) {
        // The host stops listening before it removes the address.
        return refused instanceof ConnectException || Files.notExists(address);
      }
      // The JDK has a type for a missing pipe and for a refused one, but none for a busy one.
      return refused.getClass() == FileSystemException.class;
    }
  }

  /** Stays although the session has ended, for longer than the host waits. */
  static void linger() throws IOException, InterruptedException {
    Files.createFile(Path.of("lingers"));
    Thread.sleep(60_000);
  }
}
