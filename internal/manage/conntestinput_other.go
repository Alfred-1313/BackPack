//go:build !linux

package manage

func ctStartTerminalInput(b *ctBoard) func() { return nil }
