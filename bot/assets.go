// Package bot embeds files that ship inside the binary.
package bot

import _ "embed"

// ExampleInstruments seeds the watchlist on first boot.
//
//go:embed instruments.toml.example
var ExampleInstruments []byte
