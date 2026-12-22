// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import io.grpc.ManagedChannel;
import io.grpc.Metadata;
import io.grpc.Status;
import io.grpc.StatusException;
import io.grpc.netty.NettyChannelBuilder;
import io.grpc.stub.BlockingClientCall;
import io.grpc.stub.MetadataUtils;
import io.netty.channel.MultiThreadIoEventLoopGroup;
import io.netty.channel.nio.NioIoHandler;
import io.netty.channel.socket.nio.NioDomainSocketChannel;
import java.io.IOException;
import java.net.UnixDomainSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.GeneralSecurityException;
import java.security.SecureRandom;
import java.time.InstantSource;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HexFormat;
import java.util.concurrent.TimeUnit;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import org.gopmgr.interop.v1.Session.HostCommand;
import org.gopmgr.interop.v1.Session.JobCompleted;
import org.gopmgr.interop.v1.Session.RecordSchemaRange;
import org.gopmgr.interop.v1.Session.StreamCredit;
import org.gopmgr.interop.v1.Session.WorkerEvent;
import org.gopmgr.interop.v1.Session.WorkerHealth;
import org.gopmgr.interop.v1.Session.WorkerHello;
import org.gopmgr.interop.v1.Session.WorkerState;
import org.gopmgr.interop.v1.WorkerSessionGrpc;

/** Java worker for tests of the Go supervisor. The host's capability ID chooses how a job ends. */
public final class UnixSessionFixture {
  private static final int UNSUPPORTED_SELECTION = 31;
  private static final int UNEXPECTED_MESSAGE = 32;
  static final int SESSION_ERROR = 33;
  private static final int CLEANUP_ERROR = 34;
  private static final int THROW = 35;
  /** Exit status of a canceled worker, transport design section 5. */
  static final int CANCELLED = 21;

  /** Project text, as a careless parser would print it. The Go tests search for it. */
  private static final String TASK_NOTE = "Task note: pay invoice 4711";

  private UnixSessionFixture() {}

  public static void main(String[] args) {
    if (args.length != 1 || !(args[0].equals("ready") || args[0].equals("incompatible"))) {
      System.exit(UNEXPECTED_MESSAGE);
    }
    System.exit(WorkerStartup.run(System.in, InstantSource.system(),
        startup -> run(startup, args[0].equals("incompatible"))));
  }

  private static int run(BootstrapReader.Startup startup, boolean incompatible) {
    if (!startup.transportId().equals("uds")) {
      return UNEXPECTED_MESSAGE;
    }
    var loop = new MultiThreadIoEventLoopGroup(1, NioIoHandler.newFactory());
    ManagedChannel channel = null;
    int result;
    try {
      channel = NettyChannelBuilder.forAddress(UnixDomainSocketAddress.of(startup.address()))
          .channelType(NioDomainSocketChannel.class, UnixDomainSocketAddress.class)
          .eventLoopGroup(loop)
          .usePlaintext()
          .build();
      result = exchange(startup, channel, incompatible);
    } catch (GeneralSecurityException | IOException | StatusException | RuntimeException failure) {
      result = SESSION_ERROR;
    } catch (InterruptedException interrupted) {
      Thread.currentThread().interrupt();
      result = SESSION_ERROR;
    } finally {
      if (channel != null) {
        channel.shutdownNow();
      }
      loop.shutdownGracefully(0, 1, TimeUnit.SECONDS);
    }
    try {
      if (channel != null && !channel.awaitTermination(2, TimeUnit.SECONDS)) {
        return CLEANUP_ERROR;
      }
      if (!loop.terminationFuture().await(2, TimeUnit.SECONDS)) {
        return CLEANUP_ERROR;
      }
    } catch (InterruptedException interrupted) {
      Thread.currentThread().interrupt();
      return CLEANUP_ERROR;
    }
    if (result == THROW) {
      // Uncaught, so the runtime prints the message and ends with status 1.
      throw new IllegalStateException(TASK_NOTE);
    }
    return result;
  }

  private static int exchange(BootstrapReader.Startup startup, ManagedChannel channel,
      boolean incompatible) throws GeneralSecurityException, IOException, StatusException, InterruptedException {
    byte[] nonce = new byte[32];
    new SecureRandom().nextBytes(nonce);
    var offer = WorkerHello.newBuilder()
        .setWorkerId(startup.workerId())
        .setNonceHex(HexFormat.of().formatHex(nonce))
        .setMinimumProtocol(startup.minimum())
        .setMaximumProtocol(startup.maximum())
        .setRecordSchemas(RecordSchemaRange.newBuilder().setMinimum(1).setMaximum(1))
        .build();

    BlockingClientCall<WorkerEvent, HostCommand> stream = WorkerSessionGrpc.newBlockingV2Stub(channel)
        .withInterceptors(MetadataUtils.newAttachHeadersInterceptor(workerProof(startup)))
        .withDeadlineAfter(30, TimeUnit.SECONDS)
        .connect();
    try {
      if (!stream.write(WorkerEvent.newBuilder().setSequence(1).setHello(offer).build())) {
        return UNEXPECTED_MESSAGE;
      }
      HostCommand first = stream.read();
      if (first == null || first.getSequence() != 1 || !first.hasHello()) {
        return UNEXPECTED_MESSAGE;
      }
      var ready = WorkerReadiness.confirm(startup, offer, first);
      if (incompatible) {
        var hello = first.getHello();
        return ready.isEmpty() && hello.getProtocol().getMajor() == 1
            && hello.getProtocol().getMinor() == 3 && hello.getRecordSchemaVersion() == 1
            && HostProof.verifies(startup, offer.getNonceHex(), hello)
            ? UNSUPPORTED_SELECTION : UNEXPECTED_MESSAGE;
      }
      if (first.getHello().getProtocol().getMinor() != 2
          || first.getHello().getLimits().getMaxMessageBytes() != 4096
          || ready.isEmpty() || !stream.write(WorkerEvent.newBuilder().setSequence(2)
          .setHealth(ready.orElseThrow()).build())) {
        return UNEXPECTED_MESSAGE;
      }
      HostCommand execute = stream.read();
      if (execute == null || execute.getSequence() != 2 || !execute.getJobId().equals("fixture-job")
          || !execute.hasExecute()) {
        return UNEXPECTED_MESSAGE;
      }
      System.out.println(TASK_NOTE);
      System.err.println(TASK_NOTE);
      // Its name tells the host which process to look at.
      Files.writeString(Files.createTempFile("pid-" + ProcessHandle.current().pid() + "-", null), TASK_NOTE);
      if (!stream.write(WorkerEvent.newBuilder().setJobId("fixture-job").setSequence(3)
          .setHealth(WorkerHealth.newBuilder().setState(WorkerState.WORKER_STATE_DRAINING)).build())) {
        return UNEXPECTED_MESSAGE;
      }
      if (execute.getExecute().getCapabilityId().equals("fixture-flow")) {
        return new FlowFixture(stream, first.getHello().getLimits().getMaxMessageBytes(), 4).run();
      }
      // Enough for the one empty block that the host sends.
      if (!stream.write(WorkerEvent.newBuilder().setJobId("fixture-job").setSequence(4)
          .setSourceCredit(StreamCredit.newBuilder().setBytes(1).setMessages(1)).build())) {
        return UNEXPECTED_MESSAGE;
      }
      HostCommand next;
      try {
        next = stream.read();
      } catch (StatusException ended) {
        // The host cancels by closing the connection.
        return ended.getStatus().getCode() == Status.Code.UNAVAILABLE ? CANCELLED : SESSION_ERROR;
      }
      if (next != null && next.hasCancel()) {
        return CANCELLED;
      }
      if (next == null || !next.hasSource()) {
        return UNEXPECTED_MESSAGE;
      }
      switch (execute.getExecute().getCapabilityId()) {
        case "schedule.inspect" -> { }
        case "fixture-out-of-memory" -> fillHeap();
        case "fixture-exception" -> {
          return THROW;
        }
        default -> {
          return UNEXPECTED_MESSAGE;
        }
      }
      if (!stream.write(WorkerEvent.newBuilder().setJobId("fixture-job").setSequence(5)
          .setCompleted(JobCompleted.getDefaultInstance()).build())) {
        return UNEXPECTED_MESSAGE;
      }
      // The Go side verifies delivery of the acknowledgement and completion.
      try {
        return stream.read() == null ? 0 : UNEXPECTED_MESSAGE;
      } catch (StatusException ended) {
        return ended.getStatus().getCode() == Status.Code.UNAVAILABLE ? 0 : SESSION_ERROR;
      }
    } finally {
      stream.cancel("fixture finished", null);
    }
  }

  private static void fillHeap() {
    var held = new ArrayList<byte[]>();
    while (true) {
      held.add(new byte[1 << 20]);
    }
  }

  private static Metadata workerProof(BootstrapReader.Startup startup) throws GeneralSecurityException {
    var mac = Mac.getInstance("HmacSHA256");
    byte[] credential = startup.credential().toByteArray();
    try {
      mac.init(new SecretKeySpec(credential, "HmacSHA256"));
    } finally {
      Arrays.fill(credential, (byte) 0);
    }
    mac.update("gopmgr-g0spike/connect/v1\0".getBytes(StandardCharsets.US_ASCII));
    mac.update(startup.operationId().getBytes(StandardCharsets.UTF_8));
    mac.update((byte) 0);
    var headers = new Metadata();
    headers.put(Metadata.Key.of("x-g0-proof", Metadata.ASCII_STRING_MARSHALLER),
        HexFormat.of().formatHex(mac.doFinal(startup.workerId().getBytes(StandardCharsets.UTF_8))));
    return headers;
  }
}
