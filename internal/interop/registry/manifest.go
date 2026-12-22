// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package registry

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

const manifestSchema = "gopmgr.plugin/v1"

// Lower case only, so that a rule about one format cannot be missed by
// spelling the format another way.
var identifier = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*$`)

type manifest struct {
	APIVersion string `json:"api_version"`
	ID         string `json:"id"`
	Version    string `json:"version"`
	Protocol   struct {
		Minimum protocolVersion `json:"minimum"`
		Maximum protocolVersion `json:"maximum"`
	} `json:"protocol"`
	RecordSchemas struct {
		Minimum *uint32 `json:"minimum"`
		Maximum *uint32 `json:"maximum"`
	} `json:"record_schemas"`
	Transports   map[string]string `json:"transports"` // By platform.
	Capabilities []struct {
		ID        string    `json:"id"`
		Direction Direction `json:"direction"`
		Formats   []struct {
			ID       string   `json:"id"`
			Families []string `json:"families"`
		} `json:"formats"`
	} `json:"capabilities"`
}

// Pointers, because zero is a valid minor version and must be stated.
type protocolVersion struct {
	Major *uint32 `json:"major"`
	Minor *uint32 `json:"minor"`
}

// readHeader reads the two members that every manifest schema has. A later
// schema may add others, so they are not checked yet.
func readHeader(data []byte) (id string, supported bool, err error) {
	var header struct {
		APIVersion string `json:"api_version"`
		ID         string `json:"id"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return "", false, err
	}
	if header.APIVersion == "" {
		return "", false, errors.New("missing api_version")
	}
	if !identifier.MatchString(header.ID) {
		return "", false, fmt.Errorf("invalid worker ID %q", header.ID)
	}
	return header.ID, header.APIVersion == manifestSchema, nil
}

func readManifest(data []byte) (*manifest, error) {
	m := new(manifest)
	if err := json.Unmarshal(data, m, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if m.Version == "" {
		return nil, errors.New("missing version")
	}
	for _, number := range []*uint32{
		m.Protocol.Minimum.Major, m.Protocol.Minimum.Minor, m.Protocol.Maximum.Major, m.Protocol.Maximum.Minor,
		m.RecordSchemas.Minimum, m.RecordSchemas.Maximum,
	} {
		if number == nil {
			return nil, errors.New("incomplete protocol or record_schemas range")
		}
	}
	if len(m.Transports) == 0 || len(m.Capabilities) == 0 {
		return nil, errors.New("missing transports or capabilities")
	}
	for _, capability := range m.Capabilities {
		if !identifier.MatchString(capability.ID) || len(capability.Formats) == 0 {
			return nil, fmt.Errorf("capability %q has an invalid ID or no formats", capability.ID)
		}
		if capability.Direction != Read && capability.Direction != Write {
			return nil, fmt.Errorf("capability %q has unknown direction %q", capability.ID, capability.Direction)
		}
		for _, format := range capability.Formats {
			if !identifier.MatchString(format.ID) || len(format.Families) == 0 {
				return nil, fmt.Errorf("format %q has an invalid ID or no version families", format.ID)
			}
			for _, family := range format.Families {
				if !identifier.MatchString(family) {
					return nil, fmt.Errorf("format %q has invalid version family %q", format.ID, family)
				}
			}
		}
	}
	return m, nil
}

// offer is what the worker is expected to say about its versions at launch.
func (m *manifest) offer() *v1.WorkerHello {
	return &v1.WorkerHello{
		MinimumProtocol: &v1.ProtocolVersion{Major: *m.Protocol.Minimum.Major, Minor: *m.Protocol.Minimum.Minor},
		MaximumProtocol: &v1.ProtocolVersion{Major: *m.Protocol.Maximum.Major, Minor: *m.Protocol.Maximum.Minor},
		RecordSchemas:   &v1.RecordSchemaRange{Minimum: *m.RecordSchemas.Minimum, Maximum: *m.RecordSchemas.Maximum},
	}
}

func (m *manifest) claims() map[Capability]bool {
	claims := make(map[Capability]bool)
	for _, capability := range m.Capabilities {
		for _, format := range capability.Formats {
			for _, family := range format.Families {
				claims[Capability{capability.ID, capability.Direction, format.ID, family}] = true
			}
		}
	}
	return claims
}
