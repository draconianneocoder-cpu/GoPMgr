// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"math"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

func TestNegotiateHostVersions(t *testing.T) {
	tests := []struct {
		name             string
		hostMin, hostMax uint32
		hostSchemas      *v1.RecordSchemaRange
		offer            *v1.WorkerHello
		wantMinor        uint32
		wantSchema       uint32
		wantCode         codes.Code
	}{
		{
			name: "each endpoint supplies one upper bound", hostMin: 2, hostMax: 7,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 2, Maximum: 9},
			offer:       versionOffer(1, 9, 1, 6), wantMinor: 7, wantSchema: 6,
		},
		{
			name: "worker caps minor and host caps schema", hostMin: 1, hostMax: 8,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 2, Maximum: 5},
			offer:       versionOffer(2, 4, 3, 9), wantMinor: 4, wantSchema: 5,
		},
		{
			name: "one point overlaps at minor zero", hostMax: 0,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 2},
			offer:       versionOffer(0, 4, 2, 3), wantMinor: 0, wantSchema: 2,
		},
		{
			name: "unsigned maximum", hostMin: math.MaxUint32 - 2, hostMax: math.MaxUint32,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: math.MaxUint32},
			offer:       versionOffer(math.MaxUint32-1, math.MaxUint32, math.MaxUint32, math.MaxUint32),
			wantMinor:   math.MaxUint32, wantSchema: math.MaxUint32,
		},
		{
			name: "disjoint protocol", hostMin: 3, hostMax: 4,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			offer:       versionOffer(0, 2, 1, 1), wantCode: codes.FailedPrecondition,
		},
		{
			name: "disjoint schema", hostMin: 0, hostMax: 2,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 2, Maximum: 3},
			offer:       versionOffer(0, 2, 1, 1), wantCode: codes.FailedPrecondition,
		},
		{
			name: "reserved schema zero", hostMax: 2,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			offer:       versionOffer(0, 2, 0, 1), wantCode: codes.InvalidArgument,
		},
		{
			name: "reversed offer protocol range", hostMax: 2,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			offer:       versionOffer(2, 1, 1, 1), wantCode: codes.InvalidArgument,
		},
		{
			name: "missing offer range", hostMax: 2,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			offer:       &v1.WorkerHello{}, wantCode: codes.InvalidArgument,
		},
		{
			name: "different major", hostMax: 2,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			offer: &v1.WorkerHello{
				MinimumProtocol: &v1.ProtocolVersion{Major: 1}, MaximumProtocol: &v1.ProtocolVersion{Major: 2},
				RecordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
			},
			wantCode: codes.FailedPrecondition,
		},
		{
			name: "invalid host range", hostMax: 2,
			hostSchemas: &v1.RecordSchemaRange{Minimum: 2, Maximum: 1},
			offer:       versionOffer(0, 2, 1, 2), wantCode: codes.Internal,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NegotiateHostVersions(tc.offer, tc.hostMin, tc.hostMax, tc.hostSchemas)
			if status.Code(err) != tc.wantCode {
				t.Fatalf("status = %v, want %v", err, tc.wantCode)
			}
			if tc.wantCode != codes.OK {
				if got != nil {
					t.Fatal("failed negotiation returned a HostHello")
				}
				return
			}
			if got.GetProtocol().GetMajor() != 1 || got.GetProtocol().GetMinor() != tc.wantMinor ||
				got.GetRecordSchemaVersion() != tc.wantSchema {
				t.Fatalf("negotiated %v/%d, want 1.%d/%d", got.GetProtocol(),
					got.GetRecordSchemaVersion(), tc.wantMinor, tc.wantSchema)
			}
		})
	}
}

func versionOffer(minMinor, maxMinor, minSchema, maxSchema uint32) *v1.WorkerHello {
	return &v1.WorkerHello{
		MinimumProtocol: &v1.ProtocolVersion{Major: 1, Minor: minMinor},
		MaximumProtocol: &v1.ProtocolVersion{Major: 1, Minor: maxMinor},
		RecordSchemas:   &v1.RecordSchemaRange{Minimum: minSchema, Maximum: maxSchema},
	}
}
