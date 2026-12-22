// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import io.grpc.Status;
import io.grpc.StatusException;
import io.grpc.stub.BlockingClientCall;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.util.ArrayDeque;
import java.util.HexFormat;
import org.gopmgr.interop.v1.Records.ArtifactDigest;
import org.gopmgr.interop.v1.Records.ProjectHeader;
import org.gopmgr.interop.v1.Records.ScheduleRecord;
import org.gopmgr.interop.v1.Session.HostCommand;
import org.gopmgr.interop.v1.Session.JobCompleted;
import org.gopmgr.interop.v1.Session.JobProgress;
import org.gopmgr.interop.v1.Session.LogicalDigest;
import org.gopmgr.interop.v1.Session.SourceBlock;
import org.gopmgr.interop.v1.Session.StreamCredit;
import org.gopmgr.interop.v1.Session.WorkerEvent;

/**
 * Reads a source of any length in bounded memory while it sends records. One thread always reads
 * the host's commands. The other parses and is the only one that writes.
 */
final class FlowFixture {
  private static final int WINDOW_BYTES = 64 << 10;
  private static final int WINDOW_BLOCKS = 32;
  private static final int BLOCKS_PER_RECORD = 64;

  private final BlockingClientCall<WorkerEvent, HostCommand> stream;
  private final int maxMessage;
  private long sequence;

  // Guarded by this.
  private final ArrayDeque<SourceBlock> blocks = new ArrayDeque<>();
  private long recordBytes;
  private long recordMessages;
  private long sourceBytes;
  private long sourceMessages;
  private Status ended;

  FlowFixture(BlockingClientCall<WorkerEvent, HostCommand> stream, int maxMessage, long sequence) {
    this.stream = stream;
    this.maxMessage = maxMessage;
    this.sequence = sequence;
  }

  /** Returns the exit status. */
  int run() throws GeneralSecurityException, InterruptedException {
    var reader = new Thread(this::readCommands, "command-reader");
    reader.setDaemon(true);
    reader.start();
    boolean complete = false;
    try {
      complete = transfer();
    } catch (StatusException lost) {
      // The reader learns why.
    }
    reader.join();
    synchronized (this) {
      if (ended.getCode() != Status.Code.UNAVAILABLE) {
        return UnixSessionFixture.SESSION_ERROR;
      }
    }
    return complete ? 0 : UnixSessionFixture.CANCELLED;
  }

  private boolean transfer() throws GeneralSecurityException, InterruptedException, StatusException {
    var digest = MessageDigest.getInstance("SHA-256");
    var record = ScheduleRecord.newBuilder()
        .setProject(ProjectHeader.newBuilder().setReaderId("r".repeat(3000))).build();
    grant(WINDOW_BYTES, WINDOW_BLOCKS);
    // More than the pipe and the host's window for diagnostics hold.
    System.err.print("e".repeat(1 << 20));
    long records = 0;
    long returnedBytes = 0;
    long returnedBlocks = 0;
    for (long read = 1; ; read++) {
      SourceBlock block = nextBlock();
      if (block == null) {
        return false;
      }
      digest.update(block.getChunk().asReadOnlyByteBuffer());
      returnedBytes += cost(block.getChunk().size());
      returnedBlocks++;
      if (returnedBlocks >= WINDOW_BLOCKS / 4 || returnedBytes >= WINDOW_BYTES / 4) {
        grant(returnedBytes, returnedBlocks);
        returnedBytes = 0;
        returnedBlocks = 0;
      }
      if (block.getLast() || read % BLOCKS_PER_RECORD == 0) {
        send(WorkerEvent.newBuilder().setProgress(JobProgress.newBuilder().setProcessed(records)));
        if (!awaitRecordCredit(cost(record.getSerializedSize()))) {
          return false;
        }
        send(WorkerEvent.newBuilder().setRecord(record));
        records++;
      }
      if (block.getLast()) {
        break;
      }
    }
    send(WorkerEvent.newBuilder().setCompleted(JobCompleted.newBuilder().setRecordCount(records)
        .setLogicalDigest(LogicalDigest.newBuilder().setDigest(
            ArtifactDigest.newBuilder().setSha256Hex(HexFormat.of().formatHex(digest.digest()))))));
    return true;
  }

  private static long cost(int size) {
    return Math.max(size, 1);
  }

  private void grant(long bytes, long messages) throws InterruptedException, StatusException {
    synchronized (this) {
      sourceBytes += bytes;
      sourceMessages += messages;
    }
    send(WorkerEvent.newBuilder()
        .setSourceCredit(StreamCredit.newBuilder().setBytes(bytes).setMessages(messages)));
  }

  private void send(WorkerEvent.Builder event) throws InterruptedException, StatusException {
    if (!stream.write(event.setJobId("fixture-job").setSequence(sequence++).build())) {
      throw Status.UNAVAILABLE.asException();
    }
  }

  private synchronized SourceBlock nextBlock() throws InterruptedException {
    while (blocks.isEmpty() && ended == null) {
      wait();
    }
    return blocks.poll();
  }

  private synchronized boolean awaitRecordCredit(long bytes) throws InterruptedException {
    while ((recordBytes < bytes || recordMessages < 1) && ended == null) {
      wait();
    }
    recordBytes -= bytes;
    recordMessages--;
    return ended == null;
  }

  private void readCommands() {
    Status reason = Status.UNKNOWN;
    try {
      HostCommand command;
      while ((command = stream.read()) != null) {
        accept(command);
      }
    } catch (StatusException stopped) {
      reason = stopped.getStatus();
    } catch (InterruptedException | IllegalStateException broken) {
      stream.cancel("host broke the contract", broken);
    }
    synchronized (this) {
      ended = reason;
      notifyAll();
    }
  }

  private synchronized void accept(HostCommand command) {
    if (command.getSerializedSize() > maxMessage) {
      throw new IllegalStateException("message over the limit");
    }
    if (command.hasRecordCredit()) {
      recordBytes += command.getRecordCredit().getBytes();
      recordMessages += command.getRecordCredit().getMessages();
    } else if (command.hasSource()) {
      sourceBytes -= cost(command.getSource().getChunk().size());
      sourceMessages--;
      if (sourceBytes < 0 || sourceMessages < 0) {
        throw new IllegalStateException("source without credit");
      }
      blocks.add(command.getSource());
    } else {
      throw new IllegalStateException("unexpected command");
    }
    notifyAll();
  }
}
