// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.transport;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.channels.AsynchronousFileChannel;
import java.nio.channels.CompletionHandler;
import java.nio.channels.FileLock;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;

/** The bridge's own pipe, and what the bridge cannot tell: whether a write is stuck in it. */
public final class WatchedPipe extends AsynchronousFileChannel {
  private static final long STUCK_NANOS = TimeUnit.MILLISECONDS.toNanos(200);
  private static final long NONE = 0;
  private static volatile WatchedPipe opened;

  private final AsynchronousFileChannel pipe;
  private volatile long writingSince = NONE;

  private WatchedPipe(AsynchronousFileChannel pipe) {
    this.pipe = pipe;
  }

  /** Opens the pipe as {@link PipeBridge#connect} does. */
  public static PipeBridge connect(String pipeName) throws IOException, InterruptedException {
    var opener = PipeBridge.opener(pipeName);
    return PipeBridge.start(completions -> opened = new WatchedPipe(opener.open(completions)));
  }

  /** Waits up to two seconds for one write that has been in the pipe for 200 ms. */
  public static boolean awaitStuckWrite() throws InterruptedException {
    long started = System.nanoTime();
    while (System.nanoTime() - started < TimeUnit.SECONDS.toNanos(2)) {
      long since = opened.writingSince;
      if (since != NONE && System.nanoTime() - since > STUCK_NANOS) {
        return true;
      }
      Thread.sleep(1);
    }
    return false;
  }

  @Override
  public <A> void write(ByteBuffer src, long position, A attachment, CompletionHandler<Integer, ? super A> handler) {
    writingSince = System.nanoTime() | 1; // never NONE
    pipe.write(src, position, attachment, new CompletionHandler<Integer, A>() {
      @Override
      public void completed(Integer count, A unchanged) {
        writingSince = NONE;
        handler.completed(count, unchanged);
      }

      @Override
      public void failed(Throwable cause, A unchanged) {
        writingSince = NONE;
        handler.failed(cause, unchanged);
      }
    });
  }

  @Override
  public <A> void read(ByteBuffer dst, long position, A attachment, CompletionHandler<Integer, ? super A> handler) {
    pipe.read(dst, position, attachment, handler);
  }

  @Override
  public void close() throws IOException {
    pipe.close();
  }

  @Override
  public boolean isOpen() {
    return pipe.isOpen();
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
