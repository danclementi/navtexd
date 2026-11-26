//go:build !linux && !windows

package record

func freeBytes(string) (int64, bool) { return 0, false }
