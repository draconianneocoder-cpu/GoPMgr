// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"bufio"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

const testdata = "../../../proto/gopmgr/interop/testdata"

func wireFixtures(t *testing.T) map[string][]byte {
	t.Helper()
	file, err := os.Open(filepath.Join(testdata, "wire.properties"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	fixtures := make(map[string][]byte)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		name, encoded, ok := strings.Cut(line, "=")
		if !ok || name == "" || fixtures[name] != nil {
			t.Fatalf("invalid fixture line %q", line)
		}
		raw, err := hex.DecodeString(encoded)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fixtures[name] = raw
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return fixtures
}

func unmarshal(t *testing.T, bytes []byte, message proto.Message) {
	t.Helper()
	if err := proto.Unmarshal(bytes, message); err != nil {
		t.Fatal(err)
	}
}

func marshal(t *testing.T, message proto.Message) []byte {
	t.Helper()
	data, err := proto.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMoneyWireAcrossAdjacentVersions(t *testing.T) {
	fixtures := wireFixtures(t)
	const exact = int64(9_007_199_254_740_993)
	files, err := protodesc.NewFiles(readDescriptors(t, filepath.Join(testdata, "compatibility.pb")))
	if err != nil {
		t.Fatal(err)
	}
	oldType, err := files.FindDescriptorByName("gopmgr.interop.fixture.MoneyPrevious")
	if err != nil {
		t.Fatal(err)
	}
	futureType, err := files.FindDescriptorByName("gopmgr.interop.fixture.MoneyNext")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		want *int64
	}{
		{"money_absent", nil},
		{"money_zero", proto.Int64(0)},
		{"money_previous", proto.Int64(-1)},
		{"money_current", proto.Int64(exact)},
		{"money_next", proto.Int64(exact)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := new(v1.Money)
			unmarshal(t, fixtures[tc.name], now)
			if now.GetCurrency() != "USD" || (now.Hundredths == nil) != (tc.want == nil) ||
				tc.want != nil && now.GetHundredths() != *tc.want {
				t.Fatalf("wrong currency, presence or exact amount: %v", now)
			}
		})
	}
	previous := dynamicpb.NewMessage(oldType.(protoreflect.MessageDescriptor))
	unmarshal(t, fixtures["money_current"], previous)
	if previous.Get(previous.Descriptor().Fields().ByName("hundredths")).Int() != exact {
		t.Fatal("older reader lost exact amount")
	}
	restored := new(v1.Money)
	unmarshal(t, marshal(t, previous), restored)
	if restored.GetSource().GetSourceDecimal() != "90071992547409.93" ||
		restored.GetSource().GetSourceUnit() != "USD" {
		t.Fatalf("older reader dropped the newer source facts: %v", restored)
	}

	now := new(v1.Money)
	unmarshal(t, fixtures["money_next"], now)
	if now.GetSource().GetSourceDecimal() != "90071992547409.93" ||
		now.GetSource().GetSourceUnit() != "USD" {
		t.Fatalf("current reader lost source facts from the future fixture: %v", now)
	}
	future := dynamicpb.NewMessage(futureType.(protoreflect.MessageDescriptor))
	unmarshal(t, marshal(t, now), future)
	if future.Get(future.Descriptor().Fields().ByName("future_label")).String() != "next" {
		t.Fatal("current reader dropped the future field")
	}
	source := future.Get(future.Descriptor().Fields().ByName("source")).Message()
	if source.Get(source.Descriptor().Fields().ByName("source_decimal")).String() != "90071992547409.93" ||
		source.Get(source.Descriptor().Fields().ByName("source_unit")).String() != "USD" {
		t.Fatal("future reader did not recover the existing source fields")
	}
}

func TestObservationAndHandshakeWire(t *testing.T) {
	fixtures := wireFixtures(t)
	note := new(v1.FieldObservation)
	unmarshal(t, fixtures["observation_unknown"], note)
	replayed := new(v1.FieldObservation)
	unmarshal(t, marshal(t, note), replayed)
	if replayed.GetSourceField() != "cost" || replayed.GetPresence() != 41 {
		t.Fatalf("unknown presence number was replaced: %v", replayed)
	}
	for fixture, expected := range map[string]v1.UnavailableValue{
		"custom_null":        v1.UnavailableValue_UNAVAILABLE_VALUE_NULL,
		"custom_unsupported": v1.UnavailableValue_UNAVAILABLE_VALUE_UNSUPPORTED,
	} {
		value := new(v1.CustomFieldValue)
		unmarshal(t, fixtures[fixture], value)
		if value.GetUnavailable() != expected {
			t.Fatalf("%s: got %v, want %v", fixture, value, expected)
		}
	}
	response := new(v1.HostCommand)
	unmarshal(t, fixtures["host_hello"], response)
	if response.GetHello().GetOperationId() != "op" || response.GetHello().GetProofHex() != "00" ||
		response.GetExecute() != nil || response.GetSource() != nil {
		t.Fatalf("host proof was not decoded as the standalone hello: %v", response)
	}
}

func TestHostProofWireContract(t *testing.T) {
	fixtures := wireFixtures(t)
	keyBytes := fixtures["host_proof_key"]
	if len(keyBytes) != 32 {
		t.Fatal("invalid fixture key width")
	}
	key := [32]byte(keyBytes)
	nonce := hex.EncodeToString(fixtures["host_proof_nonce"])
	operation := string(fixtures["host_proof_operation"])
	want := hex.EncodeToString(fixtures["host_proof_tag"])
	if got, err := HostProof(&key, nonce, operation); err != nil || got != want {
		t.Fatalf("host proof did not match the approved vector: %v", err)
	}
	for _, test := range []struct {
		name, nonce, operation string
	}{
		{"uppercase nonce", strings.ToUpper(nonce), operation},
		{"short nonce", nonce[:len(nonce)-2], operation},
		{"nonhex nonce", "zz" + nonce[2:], operation},
		{"empty operation", nonce, ""},
		{"invalid UTF-8 operation", nonce, "\xff"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if tag, err := HostProof(&key, test.nonce, test.operation); err == nil || tag != "" {
				t.Fatal("invalid input produced a host proof")
			}
		})
	}
}
