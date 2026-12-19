//go:build windows

package config

func currentIDs() (int, int) {
	return -1, -1
}

func isRoot() bool {
	return false
}
