// Package deploy carries the Linux service files so owovmctl can install them.
package deploy

import "embed"

//go:embed linux/*
var Linux embed.FS
