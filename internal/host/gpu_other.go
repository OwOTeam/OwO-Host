//go:build !linux

package host

// amdGPUs has no source outside Linux; Windows shows NVIDIA cards through nvidia-smi.
func amdGPUs() []GPU { return nil }
