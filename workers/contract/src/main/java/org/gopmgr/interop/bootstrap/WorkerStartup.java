// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import java.io.InputStream;
import java.time.InstantSource;
import java.util.function.ToIntFunction;

/** Adapts the one-shot bootstrap reader to a worker entry point. */
public final class WorkerStartup {
  private WorkerStartup() {}

  /**
   * Consumes and closes the private bootstrap input. Returns the rejection's exit status
   * or invokes the worker with the validated startup metadata and returns its status.
   */
  public static int run(InputStream input, InstantSource clock,
      ToIntFunction<BootstrapReader.Startup> worker) {
    BootstrapReader.Startup startup;
    try {
      startup = BootstrapReader.read(input, clock);
    } catch (BootstrapReader.Rejected rejection) {
      return rejection.exitCode();
    }
    return worker.applyAsInt(startup);
  }
}
