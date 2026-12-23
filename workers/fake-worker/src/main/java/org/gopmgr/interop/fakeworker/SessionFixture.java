// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.fakeworker;

import io.grpc.ManagedChannel;
import io.grpc.Metadata;
import io.grpc.Status;
import io.grpc.StatusException;
import io.grpc.netty.NettyChannelBuilder;
import io.grpc.stub.BlockingClientCall;
import io.grpc.stub.MetadataUtils;
import io.netty.channel.MultiThreadIoEventLoopGroup;
import io.netty.channel.local.LocalAddress;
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
import java.util.Set;
import java.util.concurrent.TimeUnit;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import org.gopmgr.interop.bootstrap.BootstrapReader;
import org.gopmgr.interop.bootstrap.HostProof;
import org.gopmgr.interop.bootstrap.WorkerReadiness;
import org.gopmgr.interop.bootstrap.WorkerStartup;
import org.gopmgr.interop.transport.PipeBridge;
import org.gopmgr.interop.transport.PipeBridgeFixture;
import org.gopmgr.interop.transport.WatchedPipe;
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
public final class SessionFixture {
  private static final int UNSUPPORTED_SELECTION = 31;
  static final int UNEXPECTED_MESSAGE = 32;
  static final int SESSION_ERROR = 33;
  private static final int CLEANUP_ERROR = 34;
  private static final int THROW = 35;
  private static final int PIPE_NOT_OPENED = 36;
  private static final int BRIDGE_DEFECT = 37;
  private static final int BRIDGE_FORCED = 38;
  private static final int COMPLETION_PORT_IN_USE = 39;
  private static final int UNCAUGHT = 40;
  /** Exit status of a canceled worker, transport design section 5. */
  static final int CANCELLED = 21;
  static final int REPLAY_ADMITTED = 41;
  static final int SECOND_CONNECTION_ADMITTED = 42;
  static final int NO_STUCK_WRITE = 43;

  /** Project text, as a careless parser would print it. The Go tests search for it. */
  private static final String TASK_NOTE = "Task note: pay invoice 4711";

  private SessionFixture() {}

  public static void main(String[] args) {
    if (args.length == 1 && args[0].equals(HostileFixture.CHILD)) {
      HostileFixture.runChild();
      return;
    }
    if (args.length != 1 || !Set.of("ready", "incompatible", "watched").contains(args[0])) {
      System.exit(UNEXPECTED_MESSAGE);
    }
    var main = Thread.currentThread();
    Thread.setDefaultUncaughtExceptionHandler((thread, failure) -> {
      failure.printStackTrace();
      // A failure on another thread must not hide behind a session that succeeds (BR-6b).
      if (thread != main) {
        Runtime.getRuntime().halt(UNCAUGHT);
      }
    });
    System.exit(WorkerStartup.run(System.in, InstantSource.system(),
        startup -> run(startup, args[0])));
  }

  private static int run(BootstrapReader.Startup startup, String mode) {
    int result = switch (startup.transportId()) {
      case "uds" -> overSocket(startup, mode);
      case "npipe-async" -> overPipe(startup, mode);
      default -> UNEXPECTED_MESSAGE;
    };
    if (result == THROW) {
      // Uncaught, so the runtime prints the message and ends with status 1.
      throw new IllegalStateException(TASK_NOTE);
    }
    return result;
  }

  private static int overSocket(BootstrapReader.Startup startup, String mode) {
    var loop = new MultiThreadIoEventLoopGroup(1, NioIoHandler.newFactory());
    int result = session(startup, mode,
        NettyChannelBuilder.forAddress(UnixDomainSocketAddress.of(startup.address()))
            .channelType(NioDomainSocketChannel.class, UnixDomainSocketAddress.class)
            .eventLoopGroup(loop));
    loop.shutdownGracefully(0, 1, TimeUnit.SECONDS);
    return loop.terminationFuture().awaitUninterruptibly(2, TimeUnit.SECONDS) ? result : CLEANUP_ERROR;
  }

  private static int overPipe(BootstrapReader.Startup startup, String mode) {
    PipeBridge bridge;
    try {
      bridge = mode.equals("watched")
          ? WatchedPipe.connect(startup.address()) : PipeBridge.connect(startup.address());
    } catch (IOException | InterruptedException failure) {
      return PIPE_NOT_OPENED;
    }
    int result = session(startup, mode, NettyChannelBuilder.forAddress(bridge.address())
        .channelFactory(bridge.channelFactory(), LocalAddress.class)
        .eventLoopGroup(bridge.eventLoopGroup()));
    bridge.close();
    var diagnostics = bridge.diagnostics();
    if (diagnostics.failure() != null && !(diagnostics.failure() instanceof IOException)) {
      return BRIDGE_DEFECT;
    }
    if (diagnostics.forcedShutdowns() != 0) {
      return BRIDGE_FORCED;
    }
    try {
      return PipeBridgeFixture.completionPortInUse() ? COMPLETION_PORT_IN_USE : result;
    } catch (InterruptedException interrupted) {
      return CLEANUP_ERROR;
    }
  }

  private static int session(BootstrapReader.Startup startup, String mode,
      NettyChannelBuilder connection) {
    var channel = connection.usePlaintext().build();
    try {
      return exchange(startup, channel, mode.equals("incompatible"));
    } catch (GeneralSecurityException | IOException | StatusException | InterruptedException
        | RuntimeException failure) {
      return SESSION_ERROR;
    } finally {
      channel.shutdownNow();
      try {
        if (!channel.awaitTermination(2, TimeUnit.SECONDS)) {
          System.exit(CLEANUP_ERROR);
        }
      } catch (InterruptedException interrupted) {
        System.exit(CLEANUP_ERROR);
      }
    }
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

    var stub = WorkerSessionGrpc.newBlockingV2Stub(channel)
        .withInterceptors(MetadataUtils.newAttachHeadersInterceptor(workerProof(startup)));
    BlockingClientCall<WorkerEvent, HostCommand> stream =
        stub.withDeadlineAfter(30, TimeUnit.SECONDS).connect();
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
      String capability = execute.getExecute().getCapabilityId();
      if (capability.startsWith("fixture-child-")) {
        HostileFixture.startChild();
      }
      if (!stream.write(WorkerEvent.newBuilder().setJobId("fixture-job").setSequence(3)
          .setHealth(WorkerHealth.newBuilder().setState(WorkerState.WORKER_STATE_DRAINING)).build())) {
        return UNEXPECTED_MESSAGE;
      }
      if (capability.equals("fixture-flow")) {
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
      switch (capability) {
        case "schedule.inspect" -> { }
        case "fixture-out-of-memory" -> fillHeap();
        case "fixture-exception" -> {
          return THROW;
        }
        case "fixture-crash", "fixture-child-crash" -> crash();
        case "fixture-child-lingers" -> HostileFixture.linger();
        case "fixture-flood" -> {
          return HostileFixture.flood(stream, 5);
        }
        case "fixture-stuck-pipe" -> {
          return HostileFixture.leaveWithStuckWrite(channel, stream);
        }
        case "fixture-oversize" -> {
          return HostileFixture.sendOversized(stream, 5);
        }
        case "fixture-replay" -> {
          int refused = HostileFixture.replay(stub, startup);
          if (refused != 0) {
            return refused;
          }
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

  /** Writes to address 0 in the runtime's own code, which ends the runtime. */
  @SuppressWarnings({"removal", "deprecation"})
  private static void crash() {
    try {
      var field = sun.misc.Unsafe.class.getDeclaredField("theUnsafe");
      field.setAccessible(true);
      ((sun.misc.Unsafe) field.get(null)).putAddress(0, 0);
    } catch (ReflectiveOperationException unavailable) {
      throw new IllegalStateException(unavailable);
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
