//go:build !windows

package ctl

func decodeOEM(raw []byte) string { return string(raw) }
