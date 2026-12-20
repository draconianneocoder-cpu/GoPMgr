// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import java.security.GeneralSecurityException;
import java.util.Optional;
import org.gopmgr.interop.v1.Session.HostCommand;
import org.gopmgr.interop.v1.Session.ProtocolVersion;
import org.gopmgr.interop.v1.Session.WorkerHealth;
import org.gopmgr.interop.v1.Session.WorkerHello;
import org.gopmgr.interop.v1.Session.WorkerState;

/** Evaluates the host's first response before the worker can confirm readiness. */
public final class WorkerReadiness {
  private WorkerReadiness() {}

  /**
   * Returns READY for a valid host proof and supported versions. The caller
   * supplies the validated startup, the exact offer sent, and the first
   * response from the same stream.
   */
  public static Optional<WorkerHealth> confirm(BootstrapReader.Startup startup, WorkerHello offer,
      HostCommand firstResponse) throws GeneralSecurityException {
    if (!firstResponse.hasHello() || !offer.hasMinimumProtocol()
        || !offer.hasMaximumProtocol() || !offer.hasRecordSchemas()) {
      return Optional.empty();
    }
    var hello = firstResponse.getHello();
    var selected = hello.getProtocol();
    var schemas = offer.getRecordSchemas();
    int schema = hello.getRecordSchemaVersion();
    if (!hello.hasProtocol()
        || !supportsProtocol(selected, startup.minimum(), startup.maximum())
        || !supportsProtocol(selected, offer.getMinimumProtocol(), offer.getMaximumProtocol())
        // Zero is the default for an unset scalar record schema version.
        || schema == 0 || schemas.getMinimum() == 0 || schemas.getMaximum() == 0
        || !withinUnsignedRange(schema, schemas.getMinimum(), schemas.getMaximum())
        || !HostProof.verifies(startup, offer.getNonceHex(), hello)) {
      return Optional.empty();
    }
    return Optional.of(WorkerHealth.newBuilder().setState(WorkerState.WORKER_STATE_READY).build());
  }

  private static boolean supportsProtocol(ProtocolVersion selected, ProtocolVersion minimum,
      ProtocolVersion maximum) {
    return selected.getMajor() == 1 && minimum.getMajor() == 1 && maximum.getMajor() == 1
        && withinUnsignedRange(selected.getMinor(), minimum.getMinor(), maximum.getMinor());
  }

  private static boolean withinUnsignedRange(int value, int minimum, int maximum) {
    return Integer.compareUnsigned(value, minimum) >= 0
        && Integer.compareUnsigned(value, maximum) <= 0;
  }
}
