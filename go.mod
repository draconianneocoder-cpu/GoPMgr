// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

module gopmgr

go 1.27.5

// go-sqlcipher v4.4.2 bindings with the SQLCipher 4.21.0 engine (SQLite 3.54.1)
// and GoPMgr's transaction-cleanup corrections.
// Provenance and maintenance instructions: third_party/go-sqlcipher/GOPMGR.md.
replace github.com/mutecomm/go-sqlcipher/v4 => ./third_party/go-sqlcipher

require (
	github.com/Microsoft/go-winio v0.6.4
	github.com/apache/arrow-go/v18 v18.9.0
	github.com/digitorus/pkcs7 v0.0.0-20261207145846-7cfcfa4eef35
	github.com/digitorus/timestamp v0.0.0-20260914073129-b4b58b92aa51
	github.com/go-pdf/fpdf v0.9.0
	github.com/gomutex/godocx v0.1.5
	github.com/mutecomm/go-sqlcipher/v4 v4.4.2
	github.com/pelletier/go-toml/v2 v2.4.3

	// rickar/cal/v2 supplies maintained holiday datasets for ~40
	// countries. Used by internal/calendar and internal/export/ical.go
	// to mark holidays on the Timeline view and to skip non-business
	// days when emitting iCal events.
	github.com/rickar/cal/v2 v2.1.36
	github.com/wailsapp/wails/v3 v3.1.0
	github.com/xuri/excelize/v2 v2.11.1
	golang.org/x/crypto v0.61.0
	golang.org/x/mod v0.44.0
	golang.org/x/sys v0.51.0
	gonum.org/v1/gonum v0.17.0
	google.golang.org/grpc v1.85.1
	google.golang.org/protobuf v1.36.12
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/andybalholm/brotli v1.3.0 // indirect
	github.com/apache/thrift v0.25.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/coder/websocket v1.8.14 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/goccy/go-json v0.12.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/google/flatbuffers v25.12.19+incompatible // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/klauspost/compress v1.20.5 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/niemeyer/pretty v0.0.0-20200227124842-a10e7caefd8e // indirect
	github.com/pierrec/lz4/v4 v4.1.35 // indirect
	github.com/richardlehane/mscfb v1.0.10 // indirect
	github.com/richardlehane/msoleps v1.0.6 // indirect
	github.com/tiendc/go-deepcopy v1.7.2 // indirect
	github.com/xuri/efp v0.0.3-0.20260924042702-217b81952dec // indirect
	github.com/xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9 // indirect
	github.com/zeebo/xxh3 v1.2.0 // indirect
	golang.org/x/exp v0.0.0-20260410095643-746e56fc9e2f // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260817212433-ac3dfec99bb1 // indirect
	gopkg.in/check.v1 v1.0.0-20200227125254-8fa46927fb4f // indirect
)
