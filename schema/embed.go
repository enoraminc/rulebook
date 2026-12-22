// Package schema holds the JSON Schema for card.ActionCard.
package schema

import _ "embed"

// CardSchemaJSON is the content of card.schema.json. It is embedded so that a
// program can check cards against the schema of the version it was built with.
//
//go:embed card.schema.json
var CardSchemaJSON []byte
