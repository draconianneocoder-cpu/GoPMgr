// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.bootstrap;

import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.HexFormat;
import java.util.regex.Pattern;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import org.gopmgr.interop.v1.Session.HostHello;

/** Checks the host proof for the nonce sent on the current worker stream. */
public final class HostProof {
  private static final String ALGORITHM = "HmacSHA256";
  private static final byte[] LABEL =
      "GoPMgr/interop/v1/host-proof\0".getBytes(StandardCharsets.US_ASCII);
  private static final Pattern HEX_32_BYTES = Pattern.compile("[0-9a-f]{64}");

  private HostProof() {}

  /** Verifies the proof and operation ID from a validated startup. */
  public static boolean verifies(BootstrapReader.Startup startup, String nonceHex, HostHello hello)
      throws GeneralSecurityException {
    String operationId = startup.operationId();
    if (operationId.isEmpty() || !operationId.equals(hello.getOperationId())
        || !StandardCharsets.UTF_8.newEncoder().canEncode(operationId)
        || startup.credential().size() != 32
        || !HEX_32_BYTES.matcher(nonceHex).matches()
        || !HEX_32_BYTES.matcher(hello.getProofHex()).matches()) {
      return false;
    }
    var hex = HexFormat.of();
    var mac = Mac.getInstance(ALGORITHM);
    byte[] key = startup.credential().toByteArray();
    try {
      mac.init(new SecretKeySpec(key, ALGORITHM));
    } finally {
      Arrays.fill(key, (byte) 0);
    }
    mac.update(LABEL);
    mac.update(hex.parseHex(nonceHex));
    byte[] expected = mac.doFinal(operationId.getBytes(StandardCharsets.UTF_8));
    try {
      return MessageDigest.isEqual(expected, hex.parseHex(hello.getProofHex()));
    } finally {
      Arrays.fill(expected, (byte) 0);
    }
  }
}
