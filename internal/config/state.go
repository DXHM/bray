package config

import (
	"encoding/json"
	"os"
	"time"
)

// State 是 Bray 的运行时状态，由 `bray on` 写入，`bray off` 清除。
type State struct {
	Mode           string    `json:"mode"`
	PID            int       `json:"pid"`
	Port           int       `json:"port"`
	ControllerPort int       `json:"controller_port"`
	Secret         string    `json:"secret,omitempty"`
	CurrentID      string    `json:"current_id,omitempty"`
	CoreVersion    string    `json:"core_version,omitempty"`
	StartedAt      time.Time `json:"started_at"`
}

// Running 判断是否已记录进程。
func (s State) Running() bool { return s.PID > 0 }

// Uptime 返回运行时长。
func (s State) Uptime() time.Duration {
	if s.StartedAt.IsZero() {
		return 0
	}
	d := time.Since(s.StartedAt)
	if d < 0 {
		return 0
	}
	return d
}

// LoadState 读取运行时状态，不存在或损坏时返回零值。
func LoadState(p Paths) State {
	var s State
	data, err := os.ReadFile(p.StateFile)
	if err != nil {
		return s
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}
	}
	return s
}

// SaveState 写入运行时状态。
func (p Paths) SaveState(s State) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return p.WriteFile(p.StateFile, append(data, '\n'), 0o600)
}

// ClearState 删除运行时状态文件。
func (p Paths) ClearState() error {
	if err := os.Remove(p.StateFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
