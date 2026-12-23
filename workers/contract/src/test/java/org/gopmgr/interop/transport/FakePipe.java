// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.transport;

import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;
import java.nio.channels.AsynchronousCloseException;
import java.nio.channels.AsynchronousFileChannel;
import java.nio.channels.ClosedChannelException;
import java.nio.channels.CompletionHandler;
import java.nio.channels.FileLock;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

/**
 * Behaves like the JDK's channel for a Windows pipe, and lets a test be the host at the other end.
 * As in the JDK, one thread of its own hands each completion to the executor that came with the
 * open call, a completion that the executor refuses is lost, and an empty write completes with 0.
 */
final class FakePipe extends AsynchronousFileChannel {
  private final ExecutorService completions;
  private final ExecutorService port = Executors.newSingleThreadExecutor(task -> {
    var thread = new Thread(task, "fake-pipe-port");
    thread.setDaemon(true);
    return thread;
  });

  // Guarded by this.
  private final ByteArrayOutputStream written = new ByteArrayOutputStream();
  private final ArrayDeque<ByteBuffer> toRead = new ArrayDeque<>();
  private final List<Runnable> held = new ArrayList<>();
  private final List<String> violations = new ArrayList<>();
  private Operation<?> read;
  private Operation<?> write;
  private boolean stalled;
  private boolean holdFailures;
  private boolean failInline;
  private boolean open = true;
  private Thread closedBy;
  private int mostPerWrite = Integer.MAX_VALUE;

  private record Operation<A>(ByteBuffer buffer, A attachment, CompletionHandler<Integer, ? super A> handler) {
    void succeed(Integer count) {
      handler.completed(count, attachment);
    }

    void fail(Throwable cause) {
      handler.failed(cause, attachment);
    }
  }

  FakePipe(ExecutorService completions) {
    this.completions = completions;
  }

  /** Writes wait until {@link #resume}. */
  synchronized FakePipe stall() {
    stalled = true;
    return this;
  }

  synchronized void resume() {
    stalled = false;
    finishWrite();
  }

  synchronized FakePipe writeAtMost(int bytes) {
    mostPerWrite = bytes;
    return this;
  }

  /** Operations that the close call ends are reported only when {@link #deliverHeld} is called. */
  synchronized FakePipe holdFailures() {
    holdFailures = true;
    return this;
  }

  synchronized void deliverHeld() {
    held.forEach(port::execute);
    held.clear();
  }

  /** The next operations fail before the call returns, on the caller's thread. */
  synchronized FakePipe failInline() {
    failInline = true;
    return this;
  }

  synchronized void hostSends(byte[] bytes) {
    toRead.add(ByteBuffer.wrap(bytes));
    finishRead();
  }

  synchronized void endRead(Throwable cause) {
    var ended = read;
    read = null;
    post(() -> ended.fail(cause));
  }

  synchronized void endReadWith(Integer count) {
    var ended = read;
    read = null;
    post(() -> ended.succeed(count));
  }

  synchronized void endWrite(Throwable cause) {
    var ended = write;
    write = null;
    post(() -> ended.fail(cause));
  }

  synchronized void endWriteWith(Integer count) {
    var ended = write;
    write = null;
    post(() -> ended.succeed(count));
  }

  synchronized byte[] hostReceived() {
    return written.toByteArray();
  }

  synchronized boolean reading() {
    return read != null;
  }

  synchronized boolean writing() {
    return write != null;
  }

  synchronized List<String> violations() {
    return List.copyOf(violations);
  }

  synchronized Thread closedBy() {
    return closedBy;
  }

  @Override
  public synchronized <A> void read(ByteBuffer dst, long position, A attachment,
      CompletionHandler<Integer, ? super A> handler) {
    if (read != null) {
      violations.add("second read in flight");
    }
    var operation = new Operation<>(dst, attachment, handler);
    if (refused(operation)) {
      return;
    }
    read = operation;
    finishRead();
  }

  @Override
  public synchronized <A> void write(ByteBuffer src, long position, A attachment,
      CompletionHandler<Integer, ? super A> handler) {
    if (write != null) {
      violations.add("second write in flight");
    }
    var operation = new Operation<>(src, attachment, handler);
    if (refused(operation)) {
      return;
    }
    if (!src.hasRemaining()) {
      violations.add("empty write");
      post(() -> operation.succeed(0));
      return;
    }
    write = operation;
    finishWrite();
  }

  private boolean refused(Operation<?> operation) {
    if (!open) {
      violations.add("operation after close");
      post(() -> operation.fail(new ClosedChannelException()));
      return true;
    }
    if (failInline) {
      operation.fail(new java.io.IOException("inline"));
      return true;
    }
    return false;
  }

  private void finishRead() {
    if (read == null || toRead.isEmpty()) {
      return;
    }
    var source = toRead.peek();
    int count = Math.min(source.remaining(), read.buffer().remaining());
    read.buffer().put(source.slice(source.position(), count));
    source.position(source.position() + count);
    if (!source.hasRemaining()) {
      toRead.remove();
    }
    endReadWith(count);
  }

  private void finishWrite() {
    if (write == null || stalled) {
      return;
    }
    byte[] bytes = new byte[Math.min(write.buffer().remaining(), mostPerWrite)];
    write.buffer().get(bytes);
    written.writeBytes(bytes);
    endWriteWith(bytes.length);
  }

  private void post(Runnable completion) {
    port.execute(() -> completions.execute(completion));
  }

  @Override
  public synchronized void close() {
    if (!open) {
      return;
    }
    open = false;
    closedBy = Thread.currentThread();
    for (var pending : new Operation<?>[] {read, write}) {
      if (pending == null) {
        continue;
      }
      Runnable failure = () -> completions.execute(() -> pending.fail(new AsynchronousCloseException()));
      if (holdFailures) {
        held.add(failure);
      } else {
        port.execute(failure);
      }
    }
    read = null;
    write = null;
  }

  @Override
  public synchronized boolean isOpen() {
    return open;
  }

  @Override
  public long size() {
    throw new UnsupportedOperationException();
  }

  @Override
  public AsynchronousFileChannel truncate(long size) {
    throw new UnsupportedOperationException();
  }

  @Override
  public void force(boolean metaData) {
    throw new UnsupportedOperationException();
  }

  @Override
  public <A> void lock(long position, long size, boolean shared, A attachment,
      CompletionHandler<FileLock, ? super A> handler) {
    throw new UnsupportedOperationException();
  }

  @Override
  public Future<FileLock> lock(long position, long size, boolean shared) {
    throw new UnsupportedOperationException();
  }

  @Override
  public FileLock tryLock(long position, long size, boolean shared) {
    throw new UnsupportedOperationException();
  }

  @Override
  public Future<Integer> read(ByteBuffer dst, long position) {
    throw new UnsupportedOperationException();
  }

  @Override
  public Future<Integer> write(ByteBuffer src, long position) {
    throw new UnsupportedOperationException();
  }
}
