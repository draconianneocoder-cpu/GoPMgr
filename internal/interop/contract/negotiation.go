// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

// IncompatibleWorkerError refuses a worker because of the versions it offered.
// Offering the same versions again cannot succeed.
type IncompatibleWorkerError struct{ status *status.Status }

func (e *IncompatibleWorkerError) Error() string              { return e.status.Err().Error() }
func (e *IncompatibleWorkerError) GRPCStatus() *status.Status { return e.status }

func incompatibleWorker(code codes.Code, reason string) error {
	return &IncompatibleWorkerError{status.New(code, reason)}
}

// NegotiateHostVersions selects the highest shared V1 minor and record schema.
// The host minor bounds are the ones published in the private bootstrap.
func NegotiateHostVersions(offer *v1.WorkerHello, hostMinMinor, hostMaxMinor uint32,
	hostSchemas *v1.RecordSchemaRange) (*v1.HostHello, error) {
	if hostMinMinor > hostMaxMinor || !validRecordSchemas(hostSchemas) {
		return nil, status.Error(codes.Internal, "invalid host version ranges")
	}

	workerMin, workerMax := offer.GetMinimumProtocol(), offer.GetMaximumProtocol()
	workerSchemas := offer.GetRecordSchemas()
	if workerMin == nil || workerMax == nil || !validRecordSchemas(workerSchemas) {
		return nil, incompatibleWorker(codes.InvalidArgument, "missing or invalid worker version ranges")
	}
	if workerMin.GetMajor() != 1 || workerMax.GetMajor() != 1 {
		return nil, incompatibleWorker(codes.FailedPrecondition, "unsupported worker protocol major")
	}
	if workerMin.GetMinor() > workerMax.GetMinor() {
		return nil, incompatibleWorker(codes.InvalidArgument, "invalid worker protocol range")
	}

	minor := min(hostMaxMinor, workerMax.GetMinor())
	schema := min(hostSchemas.GetMaximum(), workerSchemas.GetMaximum())
	if minor < max(hostMinMinor, workerMin.GetMinor()) ||
		schema < max(hostSchemas.GetMinimum(), workerSchemas.GetMinimum()) {
		return nil, incompatibleWorker(codes.FailedPrecondition, "no compatible worker protocol or record schema")
	}

	return &v1.HostHello{
		Protocol:            &v1.ProtocolVersion{Major: 1, Minor: minor},
		RecordSchemaVersion: schema,
	}, nil
}

func validRecordSchemas(schemas *v1.RecordSchemaRange) bool {
	return schemas.GetMinimum() != 0 && schemas.GetMinimum() <= schemas.GetMaximum()
}
