//go:build !linux && !windows

package api

func sampleSYSystem() sySystemSample { return sySystemSample{} }
func sySystemMemory() *syUsage       { return nil }
func syDiskUsage(string) *syUsage    { return nil }
