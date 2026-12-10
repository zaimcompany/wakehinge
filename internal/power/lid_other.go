//go:build !darwin

package power

func createLidMode() lidMode { return nil }
