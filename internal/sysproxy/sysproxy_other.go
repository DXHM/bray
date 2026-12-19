//go:build !linux

package sysproxy

import (
	"errors"

	"github.com/DXHM/bray/internal/config"
)

// ErrUnsupported 表示当前平台不支持写入系统代理。
var ErrUnsupported = errors.New("系统代理模式目前仅支持 Linux（GNOME / KDE / environment.d）")

// Detect 在非 Linux 平台上没有桌面代理可写，直接返回 unknown。
func Detect() string { return "unknown" }

// Supported 报告当前平台是否支持写入系统代理。
func Supported() bool { return false }

// Apply 在非 Linux 平台上不支持。
func Apply(_ config.Paths, _ int) (*Status, error) {
	return &Status{Desktop: "unknown"}, ErrUnsupported
}

// Restore 在非 Linux 平台上没有需要还原的内容。
func Restore(_ config.Paths) ([]string, error) { return nil, nil }
