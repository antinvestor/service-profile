// Package opl exposes the generated Keto OPL namespace files so tests can run
// Keto against exactly the schema that is merged into production, instead of a
// hand-maintained copy that can drift from the proto permission manifest.
package opl

import _ "embed"

// Geolocation is the generated OPL for the service_geolocation namespace.
//
//go:embed geolocation/service_geolocation.opl.ts
var Geolocation string
