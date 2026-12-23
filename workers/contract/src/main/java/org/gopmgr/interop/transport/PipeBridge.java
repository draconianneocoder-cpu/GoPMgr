// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.transport;

import io.netty.bootstrap.ServerBootstrap;
import io.netty.buffer.ByteBuf;
import io.netty.channel.ChannelFactory;
import io.netty.channel.ChannelHandlerContext;
import io.netty.channel.ChannelInboundHandlerAdapter;
import io.netty.channel.ChannelInitializer;
import io.netty.channel.ChannelOutboundHandlerAdapter;
import io.netty.channel.ChannelPromise;
import io.netty.channel.EventLoopGroup;
import io.netty.channel.MultiThreadIoEventLoopGroup;
import io.netty.channel.local.LocalAddress;
import io.netty.channel.local.LocalChannel;
import io.netty.channel.local.LocalIoHandler;
import io.netty.channel.local.LocalServerChannel;
import io.netty.util.ReferenceCountUtil;
import io.netty.util.concurrent.DefaultThreadFactory;
import io.netty.util.concurrent.Promise;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.channels.AsynchronousFileChannel;
import java.nio.channels.ClosedChannelException;
import java.nio.channels.CompletionHandler;
import java.nio.file.FileSystemException;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.util.ArrayDeque;
import java.util.Set;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;
import java.util.function.IntConsumer;

/**
 * Carries one gRPC connection over one Windows named pipe. Netty has no channel for a named pipe,
 * so gRPC connects to {@link #address} inside this process, and the bridge moves the bytes. Nothing
 * listens outside the process. The rules BR-1 to BR-9 are in section 7 of the transport design.
 *
 * <p>One thread, the event loop, owns all state and runs gRPC's transport too. It also gets every
 * completion from the JDK. Nothing on it may block.
 */
public final class PipeBridge implements AutoCloseable {
  private static final int READ_BYTES = 64 << 10;
  private static final long HIGH_WATER = 1 << 20;
  private static final long LOW_WATER = 256 << 10;
  private static final long OPEN_NANOS = TimeUnit.SECONDS.toNanos(5);
  // Together well below the second that the host waits before it ends a worker.
  private static final long DRAIN_MILLIS = 400;
  private static final long STOP_MILLIS = 200;

  /** Opens the pipe so that its completions run on the given executor. */
  interface Opener {
    AsynchronousFileChannel open(ExecutorService completions) throws IOException;
  }

  /**
   * What happened so far. A host that closes its end usually shows as a failed read, because
   * Windows reports it that way. The failure's message can name the pipe.
   */
  public record Diagnostics(long refusedConnections, long readPauses, long peakQueuedBytes,
      long emptyBuffersDropped, long lateCompletions, long forcedShutdowns, long failures, Throwable failure) {}

  private final EventLoopGroup loop = new CompletionLoop();
  private final LocalAddress address = new LocalAddress(PipeBridge.class);
  private final Promise<Void> drained = loop.next().newPromise();
  private final AtomicLong refusedConnections = new AtomicLong();
  private final AtomicLong readPauses = new AtomicLong();
  private final AtomicLong peakQueuedBytes = new AtomicLong();
  private final AtomicLong emptyBuffersDropped = new AtomicLong();
  private final AtomicLong lateCompletions = new AtomicLong();
  private final AtomicLong forcedShutdowns = new AtomicLong();
  private final AtomicLong failures = new AtomicLong();
  private final AtomicReference<Throwable> failure = new AtomicReference<>();
  private AsynchronousFileChannel pipe;
  private boolean closed; // guarded by this

  // Owned by the event loop.
  private Connection connection;
  private boolean stopped;
  private boolean pipeClosed;
  private boolean reading;
  private boolean writing;

  private PipeBridge() {}

  /**
   * Opens the pipe and waits for up to five seconds while another process holds it. The host
   * disconnects a process that is not its worker.
   */
  public static PipeBridge connect(String pipeName) throws IOException, InterruptedException {
    return start(opener(pipeName));
  }

  static Opener opener(String pipeName) {
    var path = Path.of(pipeName);
    var access = Set.of(StandardOpenOption.READ, StandardOpenOption.WRITE);
    // With an executor of its own, the channel also gets its own completion port. The thread of the
    // port that channels otherwise share delays the end of the process (BR-6).
    return completions -> AsynchronousFileChannel.open(path, access, completions);
  }

  static PipeBridge start(Opener opener) throws IOException, InterruptedException {
    var bridge = new PipeBridge();
    try {
      bridge.pipe = open(opener, bridge.loop);
      new ServerBootstrap().group(bridge.loop).channel(LocalServerChannel.class)
          .childHandler(new ChannelInitializer<LocalChannel>() {
            @Override
            protected void initChannel(LocalChannel channel) {
              channel.pipeline().addLast(bridge.new Connection());
            }
          })
          .bind(bridge.address).sync();
      return bridge;
    } catch (IOException | InterruptedException | RuntimeException failed) {
      bridge.close();
      throw failed;
    }
  }

  private static AsynchronousFileChannel open(Opener opener, ExecutorService completions)
      throws IOException, InterruptedException {
    long started = System.nanoTime();
    for (long pause = 5; ; pause = Math.min(2 * pause, 200)) {
      try {
        return opener.open(completions);
      } catch (FileSystemException busy) {
        // The JDK has a type for a missing pipe and for a refused one, but none for a busy one.
        if (busy.getClass() != FileSystemException.class || System.nanoTime() - started > OPEN_NANOS) {
          throw busy;
        }
      }
      Thread.sleep(pause);
    }
  }

  /** Where gRPC connects, with {@link #channelFactory} on {@link #eventLoopGroup}. */
  public LocalAddress address() {
    return address;
  }

  /**
   * Makes gRPC's end of the connection. A write after the bridge has stopped fails as on a socket
   * whose peer has left. Netty's own error for it would make gRPC report UNKNOWN in place of
   * UNAVAILABLE (BR-9).
   */
  public ChannelFactory<LocalChannel> channelFactory() {
    return () -> {
      var channel = new LocalChannel();
      // First, so that everything gRPC writes passes it.
      channel.pipeline().addFirst(new ChannelOutboundHandlerAdapter() {
        @Override
        public void write(ChannelHandlerContext to, Object message, ChannelPromise written) {
          if (stopped) {
            ReferenceCountUtil.release(message);
            written.tryFailure(new IOException("the worker pipe is closed", failure.get()));
          } else {
            to.write(message, written);
          }
        }
      });
      return channel;
    };
  }

  /** The bridge's event loop. It runs until {@link #close}. */
  public EventLoopGroup eventLoopGroup() {
    return loop;
  }

  public Diagnostics diagnostics() {
    return new Diagnostics(refusedConnections.get(), readPauses.get(), peakQueuedBytes.get(),
        emptyBuffersDropped.get(), lateCompletions.get(), forcedShutdowns.get(), failures.get(), failure.get());
  }

  /**
   * Closes the connection and the pipe, and ends the event loop, in less than a second. Call it from
   * another thread than the event loop, after gRPC's channel has ended. Bytes that still wait for
   * the host are dropped, as they are when gRPC closes its connection.
   */
  @Override
  public synchronized void close() {
    if (closed) {
      return;
    }
    closed = true;
    loop.execute(this::stop);
    // The JDK reports the operations that closing the pipe ends only later, to this event loop.
    boolean clean = drained.awaitUninterruptibly(DRAIN_MILLIS);
    clean &= loop.shutdownGracefully(0, STOP_MILLIS, TimeUnit.MILLISECONDS).awaitUninterruptibly(STOP_MILLIS);
    if (!clean) {
      forcedShutdowns.incrementAndGet();
    }
  }

  // The methods below run on the event loop, or on the JDK's thread once the event loop has ended.

  private void stop() {
    if (stopped) {
      return;
    }
    stopped = true;
    if (connection != null) {
      connection.releaseQueue();
      connection.context.close();
    }
    if (pipe == null) {
      pipeClosed = true;
      reportDrained();
      return;
    }
    // Closing the pipe can wait for the operations in flight.
    var closer = new Thread(() -> {
      try {
        pipe.close();
      } catch (IOException failed) {
        loop.execute(() -> record(failed));
      }
      loop.execute(() -> {
        pipeClosed = true;
        reportDrained();
      });
    }, "pipe-bridge-close");
    closer.setDaemon(true);
    closer.start();
  }

  private void reportDrained() {
    if (pipeClosed && !reading && !writing) {
      drained.trySuccess(null);
    }
  }

  private void record(Throwable cause) {
    failures.incrementAndGet();
    failure.compareAndSet(null, cause);
  }

  private void fail(Throwable cause) {
    if (!stopped) {
      record(cause);
      stop();
    }
  }

  /** Netty would only log what a task throws, so this hands it to the thread's handler as well. */
  private void runGuarded(Runnable task) {
    try {
      task.run();
    } catch (Throwable defect) {
      record(defect);
      stop();
      var thread = Thread.currentThread();
      thread.getUncaughtExceptionHandler().uncaughtException(thread, defect);
    }
  }

  /**
   * An event loop that also runs what arrives after its end. If it refused a completion, the JDK
   * would lose it together with the buffer that waits for it.
   */
  private final class CompletionLoop extends MultiThreadIoEventLoopGroup {
    CompletionLoop() {
      super(1, new DefaultThreadFactory("pipe-bridge-loop", true), LocalIoHandler.newFactory());
    }

    @Override
    public void execute(Runnable task) {
      Runnable guarded = () -> runGuarded(task);
      try {
        super.execute(guarded);
      } catch (RejectedExecutionException ended) {
        lateCompletions.incrementAndGet();
        synchronized (this) {
          guarded.run();
        }
      }
    }
  }

  /** Reports the end of one read or write. The JDK may call it before the operation's call returns. */
  private record Completion(IntConsumer done, Consumer<Throwable> failed)
      implements CompletionHandler<Integer, Void> {
    @Override
    public void completed(Integer count, Void unused) {
      done.accept(count);
    }

    @Override
    public void failed(Throwable cause, Void unused) {
      failed.accept(cause);
    }
  }

  /** gRPC's connection. Only the first one uses the pipe. */
  private final class Connection extends ChannelInboundHandlerAdapter {
    private final ArrayDeque<ByteBuf> queue = new ArrayDeque<>();
    private long queuedBytes; // with the buffer that is being written
    private ChannelHandlerContext context;
    private ByteBuffer input;

    @Override
    public void channelActive(ChannelHandlerContext active) {
      if (connection != null || stopped) {
        refusedConnections.incrementAndGet();
        active.close();
        return;
      }
      context = active;
      input = ByteBuffer.allocateDirect(READ_BYTES);
      connection = this;
      read();
    }

    /** Starts the only read. The next one starts when gRPC's side has these bytes. */
    private void read() {
      if (stopped) {
        return;
      }
      reading = true;
      input.clear();
      pipe.read(input, 0, null, new Completion(this::deliver, cause -> {
        reading = false;
        fail(cause);
        reportDrained();
      }));
    }

    private void deliver(int count) {
      reading = false;
      if (stopped) {
        reportDrained();
      } else if (count < 0) {
        stop();
      } else {
        // A copy, so that a small message does not hold the whole input buffer.
        var bytes = context.alloc().buffer(count).writeBytes(input.flip());
        context.writeAndFlush(bytes).addListener(delivered -> runGuarded(() -> {
          if (delivered.isSuccess()) {
            read();
          } else if (delivered.cause() instanceof ClosedChannelException) {
            stop(); // gRPC has closed its connection.
          } else {
            fail(delivered.cause());
          }
        }));
      }
    }

    @Override
    public void channelRead(ChannelHandlerContext from, Object message) {
      var buffer = (ByteBuf) message;
      if (stopped || connection != this) {
        buffer.release();
        return;
      }
      if (!buffer.isReadable()) {
        // gRPC sends one when it connects. A pipe write without bytes reports no progress.
        emptyBuffersDropped.incrementAndGet();
        buffer.release();
        return;
      }
      queue.add(buffer);
      queuedBytes += buffer.readableBytes();
      peakQueuedBytes.accumulateAndGet(queuedBytes, Math::max);
      if (queuedBytes > HIGH_WATER && context.channel().config().isAutoRead()) {
        // gRPC's own flow control then limits what it can still send.
        context.channel().config().setAutoRead(false);
        readPauses.incrementAndGet();
      }
      if (!writing) {
        writeNext();
      }
    }

    private void writeNext() {
      var buffer = queue.poll();
      if (buffer != null) {
        writing = true;
        write(buffer, buffer.nioBuffer());
      }
    }

    private void write(ByteBuf buffer, ByteBuffer bytes) {
      pipe.write(bytes, 0, null, new Completion(count -> {
        if (count <= 0) {
          finishWrite(buffer);
          // Not an IOException: those can mean that the host has left.
          fail(new IllegalStateException("the pipe accepted no bytes"));
          reportDrained();
        } else if (bytes.hasRemaining() && !stopped) {
          write(buffer, bytes);
        } else {
          finishWrite(buffer);
          reportDrained();
          if (!stopped) {
            writeNext();
            // This can deliver bytes at once, so the next write has to be in flight already.
            if (queuedBytes <= LOW_WATER) {
              context.channel().config().setAutoRead(true);
            }
          }
        }
      }, cause -> {
        finishWrite(buffer);
        fail(cause);
        reportDrained();
      }));
    }

    private void finishWrite(ByteBuf buffer) {
      writing = false;
      queuedBytes -= buffer.readableBytes();
      buffer.release();
    }

    private void releaseQueue() {
      queue.forEach(ByteBuf::release);
      queue.clear();
    }

    @Override
    public void channelInactive(ChannelHandlerContext inactive) {
      if (connection == this) {
        stop();
      }
    }

    @Override
    public void exceptionCaught(ChannelHandlerContext from, Throwable cause) {
      runGuarded(() -> {
        throw new IllegalStateException("pipe bridge connection", cause);
      });
    }
  }
}
