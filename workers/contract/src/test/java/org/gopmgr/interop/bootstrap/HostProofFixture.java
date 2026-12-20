// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import com.google.protobuf.ByteString;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.util.HexFormat;
import java.util.Locale;
import java.util.Properties;
import org.gopmgr.interop.v1.Session.HostHello;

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
  }

  private static BootstrapReader.Startup startup(String operation, ByteString key) {
    return new BootstrapReader.Startup(operation, "worker", "uds", "/tmp/worker.sock",
        key, 1000, null, null);
  }

  private static void require(boolean condition, String scenario) {
    if (!condition) {
      throw new AssertionError(scenario);
    }
  }
}
