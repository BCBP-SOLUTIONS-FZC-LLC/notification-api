// Package api embeds the AsyncAPI event contract, served at /asyncapi.yaml (LLD §7).
package api

import _ "embed"

// AsyncAPI is the raw AsyncAPI 3.0 document describing the events notification-api
// produces via the platform-events/v2 ordered outbox (NotificationRead, NotificationCreated).
//
//go:embed asyncapi.yaml
var AsyncAPI []byte
