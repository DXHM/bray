//go:build !windows

package config

import "os"

func currentIDs() (int, int) {
	return os.Geteuid(), os.Getegid()
}

func isRoot() bool {
	return os.Geteuid() == 0
}
