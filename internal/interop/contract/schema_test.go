// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

const currentDescriptor = "interopv1/schema.pb"

func readDescriptors(t *testing.T, path string) *descriptorpb.FileDescriptorSet {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	descriptors := new(descriptorpb.FileDescriptorSet)
	if err := proto.Unmarshal(data, descriptors); err != nil {
		t.Fatal(err)
	}
	return descriptors
}

func TestV1DescriptorHasOnlyTypedRecords(t *testing.T) {
	set := readDescriptors(t, currentDescriptor)
	if _, err := protodesc.NewFiles(set); err != nil {
		t.Fatal(err)
	}
	if err := lintWireTypes(set); err != nil {
		t.Fatal(err)
	}
}

func TestWireTypeLintRejectsNestedUntypedValues(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind descriptorpb.FieldDescriptorProto_Type
		ref  string
	}{
		{"opaque nested payload", descriptorpb.FieldDescriptorProto_TYPE_BYTES, ""},
		{"nested Any", descriptorpb.FieldDescriptorProto_TYPE_MESSAGE, ".google.protobuf.Any"},
		{"nested Struct", descriptorpb.FieldDescriptorProto_TYPE_MESSAGE, ".google.protobuf.Struct"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := readDescriptors(t, currentDescriptor)
			set.File[0].MessageType[0].NestedType = append(set.File[0].MessageType[0].NestedType, &descriptorpb.DescriptorProto{
				Name: proto.String("Nested"),
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name: proto.String("payload"), Number: proto.Int32(1), Type: tc.kind.Enum(), TypeName: proto.String(tc.ref),
				}},
			})
			err := lintWireTypes(set)
			if err == nil || !strings.Contains(err.Error(), ".Nested.payload") {
				t.Fatalf("nested payload must be rejected, got %v", err)
			}
		})
	}
}

// Visits all defined messages, including imported files and nested message
// definitions. References to dynamic Google well-known types are also rejected.
func lintWireTypes(set *descriptorpb.FileDescriptorSet) error {
	allowed := map[string]bool{
		"gopmgr.interop.v1.Bootstrap.credential": false,
		"gopmgr.interop.v1.SourceBlock.chunk":    false,
		"gopmgr.interop.v1.EvidenceChunk.data":   false,
	}
	var visit func(string, []*descriptorpb.DescriptorProto) error
	visit = func(prefix string, messages []*descriptorpb.DescriptorProto) error {
		for _, message := range messages {
			name := prefix + "." + message.GetName()
			for _, field := range message.GetField() {
				path := name + "." + field.GetName()
				switch field.GetTypeName() {
				case ".google.protobuf.Any", ".google.protobuf.Struct", ".google.protobuf.Value", ".google.protobuf.ListValue":
					return fmt.Errorf("%s: untyped wire value %s", path, field.GetTypeName())
				}
				if field.GetType() == descriptorpb.FieldDescriptorProto_TYPE_BYTES {
					if _, ok := allowed[path]; !ok {
						return fmt.Errorf("%s: bytes not allowed", path)
					}
					allowed[path] = true
				}
			}
			if err := visit(name, message.GetNestedType()); err != nil {
				return err
			}
		}
		return nil
	}
	for _, file := range set.GetFile() {
		if err := visit(file.GetPackage(), file.GetMessageType()); err != nil {
			return err
		}
	}
	for field, found := range allowed {
		if !found {
			return fmt.Errorf("%s: required labeled byte field missing", field)
		}
	}
	return nil
}

func TestV1PreviousFieldNumbers(t *testing.T) {
	path := os.Getenv("GOPMGR_INTEROP_PREVIOUS_DESCRIPTOR")
	if path == "" {
		t.Skip("no previous V1 descriptor supplied")
	}
	previous := readDescriptors(t, path)
	current := readDescriptors(t, currentDescriptor)
	files, err := protodesc.NewFiles(previous)
	if err != nil {
		t.Fatal(err)
	}
	next, err := protodesc.NewFiles(current)
	if err != nil {
		t.Fatal(err)
	}
	files.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		eachMessage(file.Messages(), func(old protoreflect.MessageDescriptor) {
			descriptor, err := next.FindDescriptorByName(old.FullName())
			if err != nil {
				t.Errorf("previous V1 message unavailable: %v", err)
				return
			}
			if err := checkFieldNumbers(old, descriptor.(protoreflect.MessageDescriptor)); err != nil {
				t.Error(err)
			}
		})
		return true
	})
}

func eachMessage(messages protoreflect.MessageDescriptors, visit func(protoreflect.MessageDescriptor)) {
	for i := range messages.Len() {
		msg := messages.Get(i)
		visit(msg)
		eachMessage(msg.Messages(), visit)
	}
}

func checkFieldNumbers(old, current protoreflect.MessageDescriptor) error {
	for i := range old.Fields().Len() {
		field := old.Fields().Get(i)
		next := current.Fields().ByNumber(field.Number())
		if next == nil {
			if current.Fields().ByName(field.Name()) != nil || !current.ReservedRanges().Has(field.Number()) {
				return fmt.Errorf("%s: removed field %d must be reserved and never renumbered", field.FullName(), field.Number())
			}
			continue
		}
		if next.Name() != field.Name() || next.Kind() != field.Kind() ||
			next.Cardinality() != field.Cardinality() || next.HasPresence() != field.HasPresence() ||
			protodesc.ToFieldDescriptorProto(next).GetTypeName() != protodesc.ToFieldDescriptorProto(field).GetTypeName() ||
			!sameOneof(field.ContainingOneof(), next.ContainingOneof()) {
			return fmt.Errorf("%s: field %d was reassigned or changed type, cardinality, presence or oneof", field.FullName(), field.Number())
		}
	}
	for i := range current.Fields().Len() {
		field := current.Fields().Get(i)
		if old.ReservedRanges().Has(field.Number()) {
			return fmt.Errorf("%s: reused previously reserved field number %d", field.FullName(), field.Number())
		}
	}
	return nil
}

func sameOneof(old, current protoreflect.OneofDescriptor) bool {
	if old == nil || current == nil {
		return old == nil && current == nil
	}
	return old.Name() == current.Name() && old.IsSynthetic() == current.IsSynthetic()
}

func TestRemovedFieldNumberRequiresReservation(t *testing.T) {
	set := readDescriptors(t, currentDescriptor)
	old, err := protodesc.NewFile(set.File[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	original := set.File[0].MessageType[0]
	number := original.Field[0].GetNumber()
	original.Field = original.Field[1:]

	for _, reserve := range []bool{false, true} {
		if reserve {
			original.ReservedRange = []*descriptorpb.DescriptorProto_ReservedRange{{
				Start: proto.Int32(number), End: proto.Int32(number + 1),
			}}
		}
		next, err := protodesc.NewFile(set.File[0], nil)
		if err != nil {
			t.Fatal(err)
		}
		err = checkFieldNumbers(old.Messages().Get(0), next.Messages().Get(0))
		if (err == nil) != reserve {
			t.Fatalf("reservation %v: got %v", reserve, err)
		}
	}
}

func TestUnchangedFieldNumberCannotChangeReferencedType(t *testing.T) {
	set := readDescriptors(t, currentDescriptor)
	previous, err := protodesc.NewFiles(set)
	if err != nil {
		t.Fatal(err)
	}
	const name = "gopmgr.interop.v1.Money"
	for _, file := range set.GetFile() {
		for _, message := range file.GetMessageType() {
			if file.GetPackage()+"."+message.GetName() != name {
				continue
			}
			for _, field := range message.GetField() {
				if field.GetName() == "source" {
					field.TypeName = proto.String(".gopmgr.interop.v1.CivilTime")
				}
			}
		}
	}
	current, err := protodesc.NewFiles(set)
	if err != nil {
		t.Fatal(err)
	}
	old, err := previous.FindDescriptorByName(name)
	if err != nil {
		t.Fatal(err)
	}
	next, err := current.FindDescriptorByName(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkFieldNumbers(old.(protoreflect.MessageDescriptor), next.(protoreflect.MessageDescriptor)); err == nil {
		t.Fatal("reassigning the type behind an existing tag must fail compatibility")
	}
}
