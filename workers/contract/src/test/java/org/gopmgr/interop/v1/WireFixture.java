// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package org.gopmgr.interop.v1;

import com.google.protobuf.DescriptorProtos.FileDescriptorSet;
import com.google.protobuf.Descriptors.Descriptor;
import com.google.protobuf.Descriptors.FileDescriptor;
import com.google.protobuf.DynamicMessage;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.HexFormat;
import java.util.Properties;
import org.gopmgr.interop.bootstrap.BootstrapReaderFixture;
import org.gopmgr.interop.bootstrap.HostProofFixture;

public final class WireFixture {
  private static final long EXACT = 9_007_199_254_740_993L;

  private WireFixture() {}

  public static void main(String[] args) throws Exception {
    Path directory = Path.of(args[0]);
    Properties fixtures = new Properties();
    try (var input = Files.newInputStream(directory.resolve("wire.properties"))) {
      fixtures.load(input);
    }
    var set = FileDescriptorSet.parseFrom(Files.readAllBytes(directory.resolve("compatibility.pb")));
    FileDescriptor adjacent = FileDescriptor.buildFrom(set.getFile(0), new FileDescriptor[0]);
    money(fixtures, adjacent);
    presenceAndHandshake(fixtures);
    BootstrapReaderFixture.verify();
    HostProofFixture.verify(fixtures);
    System.out.println("G1-2 Java wire fixtures passed.");
  }

  private static void money(Properties fixtures, FileDescriptor adjacent) throws IOException {
    checkMoney(fixtures, "money_absent", null);
    checkMoney(fixtures, "money_zero", 0L);
    checkMoney(fixtures, "money_previous", -1L);
    checkMoney(fixtures, "money_current", EXACT);
    checkMoney(fixtures, "money_next", EXACT);

    Descriptor previous = adjacent.findMessageTypeByName("MoneyPrevious");
    var old = DynamicMessage.parseFrom(previous, fixture(fixtures, "money_current"));
    require(old.getField(previous.findFieldByName("hundredths")).equals(EXACT), "old amount");
    var restored = Records.Money.parseFrom(old.toByteArray());
    require(restored.getSource().getSourceDecimal().equals("90071992547409.93"), "source decimal");
    require(restored.getSource().getSourceUnit().equals("USD"), "source unit");

    var now = Records.Money.parseFrom(fixture(fixtures, "money_next"));
    require(now.getSource().getSourceDecimal().equals("90071992547409.93"), "future source decimal");
    require(now.getSource().getSourceUnit().equals("USD"), "future source unit");
    Descriptor future = adjacent.findMessageTypeByName("MoneyNext");
    var recovered = DynamicMessage.parseFrom(future, now.toByteArray());
    require(recovered.getField(future.findFieldByName("future_label")).equals("next"), "future field");
    var source = (DynamicMessage) recovered.getField(future.findFieldByName("source"));
    Descriptor quantity = source.getDescriptorForType();
    require(source.getField(quantity.findFieldByName("source_decimal")).equals("90071992547409.93"),
        "recovered source decimal");
    require(source.getField(quantity.findFieldByName("source_unit")).equals("USD"),
        "recovered source unit");
  }

  private static void checkMoney(Properties fixtures, String name, Long expected) throws IOException {
    var money = Records.Money.parseFrom(fixture(fixtures, name));
    require(money.getCurrency().equals("USD"), name + " currency");
    require(money.hasHundredths() == (expected != null), name + " presence");
    require(expected == null || money.getHundredths() == expected, name + " exact units");
  }

  private static void presenceAndHandshake(Properties fixtures) throws IOException {
    var note = Records.FieldObservation.parseFrom(fixture(fixtures, "observation_unknown"));
    var replayed = Records.FieldObservation.parseFrom(note.toByteArray());
    require(replayed.getSourceField().equals("cost"), "source field");
    require(replayed.getPresenceValue() == 41, "unknown enum number");

    var absent = Records.CustomFieldValue.parseFrom(fixture(fixtures, "custom_null"));
    require(absent.getUnavailable() == Records.UnavailableValue.UNAVAILABLE_VALUE_NULL, "null");
    var unsupported = Records.CustomFieldValue.parseFrom(fixture(fixtures, "custom_unsupported"));
    require(unsupported.getUnavailable() == Records.UnavailableValue.UNAVAILABLE_VALUE_UNSUPPORTED,
        "unsupported");

    var hello = Session.HostCommand.parseFrom(fixture(fixtures, "host_hello"));
    require(hello.getCommandCase() == Session.HostCommand.CommandCase.HELLO, "hello command arm");
    require(hello.getHello().getOperationId().equals("op"), "operation id");
    require(hello.getHello().getProofHex().equals("00"), "opaque fixture token");
  }

  private static byte[] fixture(Properties fixtures, String name) {
    String value = fixtures.getProperty(name);
    require(value != null, "missing " + name);
    return HexFormat.of().parseHex(value);
  }

  private static void require(boolean condition, String field) {
    if (!condition) {
      throw new AssertionError(field);
    }
  }
}
