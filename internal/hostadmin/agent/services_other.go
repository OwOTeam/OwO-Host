//go:build !windows

package agent

func windowsServices() serviceManager { return nil }
