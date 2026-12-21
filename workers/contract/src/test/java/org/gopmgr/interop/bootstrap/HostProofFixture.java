// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import com.google.protobuf.ByteString;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.util.HexFormat;
import java.util.Locale;
import java.util.Properties;
import org.gopmgr.interop.v1.Session.HostCommand;
import org.gopmgr.interop.v1.Session.HostHello;
import org.gopmgr.interop.v1.Session.ProtocolVersion;
import org.gopmgr.interop.v1.Session.RecordSchemaRange;
import org.gopmgr.interop.v1.Session.WorkerHello;
import org.gopmgr.interop.v1.Session.WorkerState;

public final class HostProofFixture {
  private HostProofFixture() {}

  public static void verify(Properties fixtures) throws GeneralSecurityException {
    var hex = HexFormat.of();
    var key = ByteString.copyFrom(hex.parseHex(fixtures.getProperty("host_proof_key")));
    String nonce = fixtures.getProperty("host_proof_nonce");
    String operation = new String(hex.parseHex(fixtures.getProperty("host_proof_operation")),
        StandardCharsets.UTF_8);
    String proof = fixtures.getProperty("host_proof_tag");
    var startup = startup(operation, key);
    var hello = HostHello.newBuilder().setOperationId(operation).setProofHex(proof).build();

    require(HostProof.verifies(startup, nonce, hello), "approved host proof");
    require(!HostProof.verifies(startup, "00" + nonce.substring(2), hello), "different nonce");
    require(!HostProof.verifies(startup, nonce.toUpperCase(Locale.ROOT), hello), "uppercase nonce");
    require(!HostProof.verifies(startup, nonce, hello.toBuilder().setOperationId("op-e\u0301").build()),
        "different Unicode encoding");
    require(!HostProof.verifies(startup("other-op", key), nonce,
        hello.toBuilder().setOperationId("other-op").build()), "tag bound to operation");
    require(!HostProof.verifies(startup, nonce,
        hello.toBuilder().setProofHex("00" + proof.substring(2)).build()), "different tag");
    require(!HostProof.verifies(startup, nonce,
        hello.toBuilder().setProofHex(proof.toUpperCase(Locale.ROOT)).build()), "uppercase tag");
    require(!HostProof.verifies(startup, nonce,
        hello.toBuilder().setProofHex(proof.substring(2)).build()), "short tag");
    verifyReadiness(startup, nonce, hello);
  }

  private static void verifyReadiness(BootstrapReader.Startup startup, String nonce, HostHello hello)
      throws GeneralSecurityException {
    var offer = WorkerHello.newBuilder().setNonceHex(nonce)
        .setMinimumProtocol(version(2)).setMaximumProtocol(version(6))
        .setRecordSchemas(RecordSchemaRange.newBuilder().setMinimum(1).setMaximum(-1))
        .build();
    var selected = hello.toBuilder().setProtocol(version(2)).setRecordSchemaVersion(1).build();
    var command = HostCommand.newBuilder().setHello(selected).build();
    require(WorkerReadiness.confirm(startup, offer, command)
        .filter(event -> event.getState() == WorkerState.WORKER_STATE_READY).isPresent(),
        "verified host selection yields READY");
    var highSchema = selected.toBuilder().setRecordSchemaVersion(Integer.MIN_VALUE);
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder().setHello(highSchema).build())
        .isPresent(), "schema membership is unsigned");

    require(WorkerReadiness.confirm(startup, offer, HostCommand.getDefaultInstance()).isEmpty(),
        "first host command must be hello");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().clearProofHex()).build()).isEmpty(), "READY requires proof");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().setProofHex("00" + selected.getProofHex().substring(2)))
        .build()).isEmpty(), "READY requires a matching proof");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().setProtocol(version(2).toBuilder().setMajor(2)))
        .build()).isEmpty(), "unsupported protocol major");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().setProtocol(version(5))).build()).isEmpty(),
        "selection must fit bootstrap protocol bounds");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().setProtocol(version(1))).build()).isEmpty(),
        "selection must fit advertised protocol bounds");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().clearProtocol()).build()).isEmpty(),
        "selection must specify protocol");
    require(WorkerReadiness.confirm(startup, offer, command.toBuilder()
        .setHello(selected.toBuilder().clearRecordSchemaVersion()).build()).isEmpty(),
        "selection must specify record schema");
    var schemaTwoOnly = offer.toBuilder()
        .setRecordSchemas(RecordSchemaRange.newBuilder().setMinimum(2).setMaximum(2)).build();
    require(WorkerReadiness.confirm(startup, schemaTwoOnly, command).isEmpty(),
        "selection must fit advertised record schema bounds");
    require(WorkerReadiness.confirm(startup, offer.toBuilder().clearRecordSchemas().build(), command)
        .isEmpty(), "worker must advertise record schema bounds");
  }

  private static ProtocolVersion version(int minor) {
    return ProtocolVersion.newBuilder().setMajor(1).setMinor(minor).build();
  }

  private static BootstrapReader.Startup startup(String operation, ByteString key) {
    return new BootstrapReader.Startup(operation, "worker", "uds", "/tmp/worker.sock",
        key, 1000, version(0), version(4));
  }

  private static void require(boolean condition, String scenario) {
    if (!condition) {
      throw new AssertionError(scenario);
    }
  }
}
