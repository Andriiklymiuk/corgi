//go:build !darwin

package daemon

func listenForLidEvents(func()) bool { return false }
