package cli

import (
	"fmt"
	"os"
	"strings"
)

// ANSI 颜色。
const (
	cReset   = "\033[0m"
	cBold    = "\033[1m"
	cDim     = "\033[2m"
	cRed     = "\033[31m"
	cGreen   = "\033[32m"
	cYellow  = "\033[33m"
	cBlue    = "\033[34m"
	cMagenta = "\033[35m"
	cCyan    = "\033[36m"
	cGray    = "\033[90m"
)

// UI 负责所有终端输出：颜色、对齐、表格、提示。
type UI struct {
	Color   bool
	JSON    bool
	Quiet   bool
	Verbose bool
}

// NewUI 创建输出器，自动检测是否支持颜色。
func NewUI() *UI {
	return &UI{Color: supportsColor()}
}

func supportsColor() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("BRAY_NO_COLOR") != "" {
		return false
	}
	st, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

func (u *UI) paint(code, s string) string {
	if !u.Color || s == "" {
		return s
	}
	return code + s + cReset
}

// Bold 加粗。
func (u *UI) Bold(s string) string { return u.paint(cBold, s) }

// Dim 变暗。
func (u *UI) Dim(s string) string { return u.paint(cDim, s) }

// Green 绿色。
func (u *UI) Green(s string) string { return u.paint(cGreen, s) }

// Yellow 黄色。
func (u *UI) Yellow(s string) string { return u.paint(cYellow, s) }

// Red 红色。
func (u *UI) Red(s string) string { return u.paint(cRed, s) }

// Cyan 青色。
func (u *UI) Cyan(s string) string { return u.paint(cCyan, s) }

// Magenta 品红。
func (u *UI) Magenta(s string) string { return u.paint(cMagenta, s) }

// Printf 直接输出。
func (u *UI) Printf(format string, args ...any) {
	fmt.Fprintf(os.Stdout, format, args...)
}

// Println 直接输出一行。
func (u *UI) Println(args ...any) {
	fmt.Fprintln(os.Stdout, args...)
}

// Blank 输出空行。
func (u *UI) Blank() { fmt.Fprintln(os.Stdout) }

// Line 输出带前缀的一行。
func (u *UI) Line(prefix, format string, args ...any) {
	fmt.Fprintf(os.Stdout, "  %s %s\n", prefix, fmt.Sprintf(format, args...))
}

// Info 普通信息。
func (u *UI) Info(format string, args ...any) {
	if u.Quiet {
		return
	}
	u.Line(u.Cyan("›"), format, args...)
}

// Success 成功信息。
func (u *UI) Success(format string, args ...any) {
	if u.Quiet {
		return
	}
	u.Line(u.Green("✓"), format, args...)
}

// Warn 警告。
func (u *UI) Warn(format string, args ...any) {
	u.Line(u.Yellow("!"), format, args...)
}

// Error 错误（输出到 stderr）。
func (u *UI) Error(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "  %s %s\n", u.Red("✗"), fmt.Sprintf(format, args...))
}

// KeyValue 输出 "标签  值" 的一行。
func (u *UI) KeyValue(label, value string) {
	pad := 10 - displayWidth(label)
	if pad < 2 {
		pad = 2
	}
	u.Printf("  %s%s%s\n", u.Dim(label), strings.Repeat(" ", pad), value)
}

// Table 输出一张对齐的表格；第一列通常是标记列。
func (u *UI) Table(headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	measure := func(cells []string) {
		for i, cell := range cells {
			if i >= len(widths) {
				break
			}
			if w := displayWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}
	measure(headers)
	for _, row := range rows {
		measure(row)
	}

	var head strings.Builder
	for i, h := range headers {
		head.WriteString(padRight(h, widths[i]))
		if i < len(headers)-1 {
			head.WriteString("  ")
		}
	}
	u.Println("  " + u.Dim(strings.TrimRight(head.String(), " ")))

	for _, row := range rows {
		var sb strings.Builder
		for i, cell := range row {
			if i >= len(headers) {
				break
			}
			if i == len(headers)-1 {
				sb.WriteString(cell)
				break
			}
			sb.WriteString(padRight(cell, widths[i]))
			sb.WriteString("  ")
		}
		u.Println("  " + strings.TrimRight(sb.String(), " "))
	}
}

func padRight(s string, width int) string {
	gap := width - displayWidth(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

// displayWidth 计算字符串在终端里的显示宽度（中文/emoji 占 2 列，ANSI 转义不计宽）。
func displayWidth(s string) int {
	w := 0
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == 0x1b {
			// 跳过 ESC[...m
			for i < len(runes) && runes[i] != 'm' {
				i++
			}
			continue
		}
		w += runeWidth(r)
	}
	return w
}

func runeWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 32:
		return 0
	case isWideRune(r):
		return 2
	}
	return 1
}

func isWideRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F,
		r >= 0x2E80 && r <= 0x303E,
		r >= 0x3041 && r <= 0x33FF,
		r >= 0x3400 && r <= 0x4DBF,
		r >= 0x4E00 && r <= 0x9FFF,
		r >= 0xA000 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F1E6 && r <= 0x1F1FF,
		r >= 0x1F300 && r <= 0x1F64F,
		r >= 0x1F900 && r <= 0x1F9FF,
		r >= 0x20000 && r <= 0x3FFFD:
		return true
	}
	return false
}

// truncateWidth 按显示宽度截断字符串。
func truncateWidth(s string, width int) string {
	if displayWidth(s) <= width {
		return s
	}
	var sb strings.Builder
	w := 0
	for _, r := range s {
		rw := runeWidth(r)
		if w+rw > width-1 {
			break
		}
		sb.WriteRune(r)
		w += rw
	}
	return sb.String() + "…"
}
