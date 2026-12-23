// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.transport;

import io.netty.bootstrap.Bootstrap;
import io.netty.buffer.ByteBuf;
import io.netty.buffer.Unpooled;
import io.netty.channel.Channel;
import io.netty.channel.ChannelFuture;
import io.netty.channel.ChannelHandlerContext;
import io.netty.channel.ChannelInboundHandlerAdapter;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.channels.AsynchronousFileChannel;
import java.nio.channels.ClosedChannelException;
import java.nio.file.FileSystemException;
import java.nio.file.Files;
import java.nio.file.NoSuchFileException;
import java.nio.file.StandardOpenOption;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Random;
import java.util.concurrent.ConcurrentLinkedQueue;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.BooleanSupplier;
import java.util.function.Consumer;
import java.util.function.UnaryOperator;

/**
 * Checks the bridge's rules (transport design section 7) on any system, against {@link FakePipe}.
 * The Go tests run the bridge over a real Windows pipe.
 */
public final class PipeBridgeFixture {
  private static final int BLOCK = 64 << 10;
  private static final ConcurrentLinkedQueue<Throwable> UNCAUGHT = new ConcurrentLinkedQueue<>();

  private PipeBridgeFixture() {}

  private interface Case {
    void run() throws Exception;
  }

  public static void main(String[] args) throws Exception {
    var main = Thread.currentThread();
    Thread.setDefaultUncaughtExceptionHandler((thread, failure) -> {
      if (thread == main) {
        failure.printStackTrace();
      } else {
        UNCAUGHT.add(failure);
      }
    });
    check("bytes both ways, with partial writes", PipeBridgeFixture::movesBytesBothWays);
    check("stalled host", PipeBridgeFixture::boundsWhatWaitsForTheHost);
    check("close with pending operations", PipeBridgeFixture::closeReleasesPendingOperations);
    check("completions after the close deadline", PipeBridgeFixture::lateCompletionsStillReleaseBuffers);
    check("second connection", PipeBridgeFixture::refusesASecondConnection);
    check("empty buffer", PipeBridgeFixture::dropsEmptyBuffers);
    check("host closes", PipeBridgeFixture::endsWithTheHost);
    check("failed operations", PipeBridgeFixture::everyFailureClosesTheBridge);
    check("writes after the host left", PipeBridgeFixture::laterWritesFailAsOnASocket);
    check("defect in a completion", PipeBridgeFixture::reportsDefects);
    check("busy pipe", PipeBridgeFixture::waitsForABusyPipe);
    if (System.getProperty("os.name").startsWith("Windows")) {
      check("shared completion port", PipeBridgeFixture::exitCheckSeesTheSharedPort);
    }
    System.out.println("Java pipe bridge checks passed.");
  }

  private static void check(String name, Case test) throws Exception {
    try {
      test.run();
      require(UNCAUGHT.isEmpty(), "uncaught " + UNCAUGHT.peek());
    } catch (Exception | AssertionError failure) {
      throw new AssertionError(name, failure);
    }
  }

  // BR-2: the double reports a second read or write in flight.
  private static void movesBytesBothWays() throws Exception {
    byte[] toHost = randomBytes(1, 4 << 20);
    byte[] toWorker = randomBytes(2, 4 << 20);
    try (var end = new Ends(pipe -> pipe.writeAtMost(10_000))) {
      for (int at = 0; at < toHost.length; at += BLOCK) {
        end.pipe.hostSends(Arrays.copyOfRange(toWorker, at, at + BLOCK));
        end.grpc.writeAndFlush(Unpooled.wrappedBuffer(toHost, at, BLOCK));
      }
      await("both ways", () -> end.received.size() == toWorker.length
          && end.pipe.hostReceived().length == toHost.length);
      require(Arrays.equals(end.received.toByteArray(), toWorker), "bytes from the host changed");
      require(Arrays.equals(end.pipe.hostReceived(), toHost), "bytes to the host changed");
      require(end.bridge.diagnostics().failures() == 0, "failure: " + end.bridge.diagnostics());
    }
  }

  // BR-1 and BR-3.
  private static void boundsWhatWaitsForTheHost() throws Exception {
    byte[] toHost = randomBytes(3, 8 << 20);
    try (var end = new Ends(FakePipe::stall)) {
      for (int at = 0; at < toHost.length; at += BLOCK) {
        end.grpc.writeAndFlush(Unpooled.wrappedBuffer(toHost, at, BLOCK));
      }
      // This runs after the writes, and only if none of them holds the event loop.
      require(end.grpc.eventLoop().submit(() -> { }).await(5, TimeUnit.SECONDS), "event loop is blocked");
      await("a pause", () -> end.bridge.diagnostics().readPauses() == 1);
      end.pipe.resume();
      await("the rest", () -> end.pipe.hostReceived().length == toHost.length);
      require(Arrays.equals(end.pipe.hostReceived(), toHost), "bytes to the host changed");
      long peak = end.bridge.diagnostics().peakQueuedBytes();
      require(peak > 1 << 20 && peak <= (1 << 20) + BLOCK, "peak " + peak);
    }
  }

  // BR-5 and BR-6a.
  private static void closeReleasesPendingOperations() throws Exception {
    var end = new Ends(FakePipe::stall);
    var sent = sendBlocks(end, 32);
    require(end.pipe.reading() && end.pipe.writing(), "nothing is pending");
    long started = System.nanoTime();
    end.bridge.close();
    long millis = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - started);
    require(end.bridge.eventLoopGroup().isTerminated(), "event loop still runs");
    requireReleased(sent);
    end.bridge.close();
    var diagnostics = end.bridge.diagnostics();
    require(diagnostics.forcedShutdowns() == 0 && diagnostics.lateCompletions() == 0
        && diagnostics.failures() == 0, "after " + millis + " ms: " + diagnostics);
    end.requireClean();
  }

  // BR-5: the host kills a worker that needs longer than one second to leave.
  private static void lateCompletionsStillReleaseBuffers() throws Exception {
    var end = new Ends(pipe -> pipe.stall().holdFailures());
    var sent = sendBlocks(end, 4);
    long started = System.nanoTime();
    end.bridge.close();
    long millis = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - started);
    require(millis < 800, "close took " + millis + " ms");
    require(end.bridge.diagnostics().forcedShutdowns() == 1, "not counted: " + end.bridge.diagnostics());
    require(end.bridge.eventLoopGroup().isTerminated(), "event loop still runs");
    end.pipe.deliverHeld();
    await("both late completions", () -> end.bridge.diagnostics().lateCompletions() == 2);
    requireReleased(sent);
    end.requireClean();
  }

  // BR-4.
  private static void refusesASecondConnection() throws Exception {
    try (var end = new Ends(UnaryOperator.identity())) {
      var second = connect(end.bridge, bytes -> { });
      require(second.closeFuture().await(5, TimeUnit.SECONDS), "second connection stays open");
      require(end.bridge.diagnostics().refusedConnections() == 1, "not counted");
      end.grpc.writeAndFlush(Unpooled.wrappedBuffer(new byte[] {1, 2, 3}));
      await("the first connection", () -> end.pipe.hostReceived().length == 3);
    }
  }

  // BR-7a: gRPC sends one of these when it connects.
  private static void dropsEmptyBuffers() throws Exception {
    try (var end = new Ends(UnaryOperator.identity())) {
      var empty = Unpooled.directBuffer(1);
      end.grpc.writeAndFlush(empty).sync();
      await("the empty buffer", () -> end.bridge.diagnostics().emptyBuffersDropped() == 1);
      require(empty.refCnt() == 0, "empty buffer is not released");
      end.grpc.writeAndFlush(Unpooled.wrappedBuffer(new byte[] {1, 2, 3}));
      await("later bytes", () -> end.pipe.hostReceived().length == 3);
    }
  }

  private static void endsWithTheHost() throws Exception {
    try (var end = new Ends(UnaryOperator.identity())) {
      end.pipe.endReadWith(-1);
      end.requireEndedByItself();
      require(end.bridge.diagnostics().failures() == 0, "counted as a failure");
    }
  }

  // BR-7 and BR-8.
  private static void everyFailureClosesTheBridge() throws Exception {
    var cause = new IOException("fixture");
    failure(end -> end.pipe.endRead(cause), cause);
    failure(end -> end.pipe.endWrite(cause), cause);
    require(failure(end -> end.pipe.endWriteWith(0), null) instanceof IllegalStateException,
        "a write without progress looks like a host that left");
    // The JDK can call the handler before the call that starts the operation returns.
    require(failure(end -> {
      end.pipe.failInline();
      end.pipe.hostSends(new byte[1]);
    }, null) instanceof IOException, "wrong failure");
  }

  // BR-9: gRPC reports a ClosedChannelException as UNKNOWN, and other I/O errors as UNAVAILABLE.
  private static void laterWritesFailAsOnASocket() throws Exception {
    try (var end = new Ends(UnaryOperator.identity())) {
      var sent = new ArrayList<ByteBuf>();
      // gRPC does not know yet that its side is closed: it hears that in a later task.
      var afterClose = end.grpc.eventLoop().<ChannelFuture>newPromise();
      end.grpc.closeFuture().addListener(closed -> afterClose.setSuccess(writeByte(end, sent)));
      end.pipe.failInline();
      // The first write ends the bridge. The second runs before gRPC's side is closed.
      var beforeClose = end.grpc.eventLoop().submit(() -> {
        writeByte(end, sent);
        require(end.grpc.isActive(), "gRPC's side was closed too early for this check");
        return writeByte(end, sent);
      });
      require(afterClose.await(5, TimeUnit.SECONDS), "gRPC's side stays open");
      for (var write : List.of(beforeClose.sync().getNow(), afterClose.getNow())) {
        require(write.await(5, TimeUnit.SECONDS), "a write never ended");
        require(write.cause() instanceof IOException && !(write.cause() instanceof ClosedChannelException),
            "write ended with " + write.cause());
      }
      requireReleased(sent);
    }
  }

  private static ChannelFuture writeByte(Ends end, List<ByteBuf> sent) {
    sent.add(Unpooled.wrappedBuffer(new byte[1]));
    return end.grpc.writeAndFlush(sent.getLast());
  }

  /** Returns what the bridge recorded, which is the cause if there is one. */
  private static Throwable failure(Consumer<Ends> fail, Throwable cause) throws Exception {
    try (var end = new Ends(FakePipe::stall)) {
      var sent = sendBlocks(end, 3);
      fail.accept(end);
      end.requireEndedByItself();
      requireReleased(sent);
      var diagnostics = end.bridge.diagnostics();
      require(diagnostics.failures() == 1 && (cause == null || diagnostics.failure() == cause),
          "recorded " + diagnostics);
      return diagnostics.failure();
    }
  }

  // BR-6b: Netty only logs what a task throws, so a test run would not notice it.
  private static void reportsDefects() throws Exception {
    var end = new Ends(UnaryOperator.identity());
    end.pipe.endReadWith(null);
    end.requireEndedByItself();
    require(end.bridge.diagnostics().failure() instanceof NullPointerException, "not recorded");
    await("the report", () -> UNCAUGHT.size() == 1);
    require(UNCAUGHT.remove() instanceof NullPointerException, "not reported");
    // The bridge can no longer tell whether the read is over, so this close is a forced one.
    end.bridge.close();
  }

  private static void waitsForABusyPipe() throws Exception {
    var attempts = new AtomicInteger();
    PipeBridge.start(completions -> {
      if (attempts.incrementAndGet() < 4) {
        throw new FileSystemException("pipe", null, "All pipe instances are busy.");
      }
      return new FakePipe(completions);
    }).close();
    require(attempts.get() == 4, attempts + " attempts");

    attempts.set(0);
    try {
      PipeBridge.start(completions -> {
        attempts.incrementAndGet();
        throw new NoSuchFileException("pipe");
      });
      throw new AssertionError("opened a pipe that does not exist");
    } catch (NoSuchFileException expected) {
      require(attempts.get() == 1, "tried a missing pipe again");
    }
  }

  // Shows that the check for BR-6 can fail: this channel uses the port that all channels share.
  private static void exitCheckSeesTheSharedPort() throws Exception {
    require(!completionPortInUse(), "a port thread before the test");
    var file = Files.createTempFile("bridge", null);
    AsynchronousFileChannel.open(file, StandardOpenOption.READ).close();
    require(completionPortInUse(), "the shared port's thread was not found");
    Files.delete(file);
  }

  /**
   * Reports whether a thread still waits on one of the JDK's completion ports. Such a thread delays
   * the end of the process by about half a second (BR-6). A closed channel's thread ends soon.
   */
  public static boolean completionPortInUse() throws InterruptedException {
    for (var entry : Thread.getAllStackTraces().entrySet()) {
      if (Arrays.stream(entry.getValue()).anyMatch(frame -> frame.getClassName().startsWith("sun.nio.ch.Iocp"))) {
        entry.getKey().join(500);
        if (entry.getKey().isAlive()) {
          return true;
        }
      }
    }
    return false;
  }

  /** The bridge with the host's end of the pipe and gRPC's end of the connection. */
  private static final class Ends implements AutoCloseable {
    final PipeBridge bridge;
    final Channel grpc;
    final ByteArrayOutputStream received = new ByteArrayOutputStream();
    FakePipe pipe;

    Ends(UnaryOperator<FakePipe> prepare) throws Exception {
      bridge = PipeBridge.start(completions -> pipe = prepare.apply(new FakePipe(completions)));
      grpc = connect(bridge, received::writeBytes);
      await("the first read", pipe::reading);
    }

    void requireEndedByItself() throws Exception {
      require(grpc.closeFuture().await(5, TimeUnit.SECONDS), "connection stays open");
      await("the pipe to close", () -> !pipe.isOpen());
    }

    void requireClean() {
      require(pipe.violations().isEmpty(), pipe.violations().toString());
      // Closing a real pipe can wait, so it may not happen on the event loop.
      require(!pipe.closedBy().getName().startsWith("pipe-bridge-loop"), "closed on the event loop");
    }

    @Override
    public void close() {
      bridge.close();
      require(!pipe.isOpen(), "pipe stays open");
      require(bridge.diagnostics().forcedShutdowns() == 0, "forced: " + bridge.diagnostics());
      requireClean();
    }
  }

  private static Channel connect(PipeBridge bridge, Consumer<byte[]> received) throws InterruptedException {
    return new Bootstrap().group(bridge.eventLoopGroup()).channelFactory(bridge.channelFactory())
        .handler(new ChannelInboundHandlerAdapter() {
          @Override
          public void channelRead(ChannelHandlerContext context, Object message) {
            var buffer = (ByteBuf) message;
            byte[] bytes = new byte[buffer.readableBytes()];
            buffer.readBytes(bytes);
            buffer.release();
            received.accept(bytes);
          }
        })
        .connect(bridge.address()).sync().channel();
  }

  private static List<ByteBuf> sendBlocks(Ends end, int count) {
    var sent = new ArrayList<ByteBuf>();
    for (int i = 0; i < count; i++) {
      var block = Unpooled.directBuffer(BLOCK).writeZero(BLOCK);
      sent.add(block);
      end.grpc.writeAndFlush(block);
    }
    await("a pending write", end.pipe::writing);
    return sent;
  }

  private static void requireReleased(List<ByteBuf> sent) {
    await("every buffer to be released", () -> sent.stream().allMatch(buffer -> buffer.refCnt() == 0));
  }

  private static byte[] randomBytes(long seed, int length) {
    byte[] bytes = new byte[length];
    new Random(seed).nextBytes(bytes);
    return bytes;
  }

  private static void await(String what, BooleanSupplier condition) {
    long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(10);
    while (!condition.getAsBoolean()) {
      require(System.nanoTime() < deadline, "no sign of " + what);
      try {
        Thread.sleep(1);
      } catch (InterruptedException interrupted) {
        throw new AssertionError(interrupted);
      }
    }
  }

  private static void require(boolean condition, String problem) {
    if (!condition) {
      throw new AssertionError(problem);
    }
  }
}
