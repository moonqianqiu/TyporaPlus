package console

// 控制台界面：纯标准库，不依赖颜色库。
// Windows 10/11 的 conhost 与 Windows Terminal 都支持 ANSI 转义；
// 若颜色把界面搞花（旧系统），可用 --no-color 关掉。

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

var (
	colorOn   = true
	inputFile *os.File
	lineInput *bufio.Reader
	exitHook  func()
)

// inputReader 返回当前 os.Stdin 对应的缓冲读取器。
// attachConsole 等场景会重新赋值 os.Stdin，因此不能在包初始化时绑定旧句柄。
func inputReader() *bufio.Reader {
	if lineInput == nil || inputFile != os.Stdin {
		inputFile = os.Stdin
		lineInput = bufio.NewReader(os.Stdin)
	}
	return lineInput
}

// SetExitHook 注册 ReadLine 遇到 EOF 直接退出前的清理回调（可传 nil 清除）。
func SetExitHook(fn func()) { exitHook = fn }

func exitNow(code int) {
	if exitHook != nil {
		exitHook()
	}
	os.Exit(code)
}

const (
	cReset  = "\x1b[0m"
	cBold   = "\x1b[1m"
	cDim    = "\x1b[2m"
	cRed    = "\x1b[31m"
	cGreen  = "\x1b[32m"
	cYellow = "\x1b[33m"
	cCyan   = "\x1b[36m"
)

// ColorCyan 导出给调用方拼 Paint 用（其余颜色只在包内使用）。
const ColorCyan = cCyan

// SetColor 开关彩色输出。
func SetColor(on bool) { colorOn = on }

// Paint 给文本上色（关闭彩色时原样返回）。
func Paint(color, s string) string {
	if !colorOn {
		return s
	}
	return color + s + cReset
}

// Banner 打印工具抬头。
func Banner() {
	fmt.Println()
	fmt.Println(Paint(cBold+cCyan, "  ╔══════════════════════════════════════════════╗"))
	fmt.Println(Paint(cBold+cCyan, "  ║                  TyporaPlus                  ║"))
	fmt.Println(Paint(cBold+cCyan, "  ╚══════════════════════════════════════════════╝"))
}

// ReadLine 读一行输入，去掉首尾空白。
// stdin 结束（EOF / Ctrl+Z / 管道耗尽）时直接退出程序，避免菜单空转。
func ReadLine() string {
	s, err := inputReader().ReadString('\n')
	if err != nil && s == "" {
		exitNow(0)
	}
	return strings.TrimSpace(s)
}

// Ask 提示输入；为空时返回默认值。
func Ask(prompt, def string) string {
	if def != "" {
		fmt.Printf("  %s [%s]: ", prompt, Paint(cDim, def))
	} else {
		fmt.Printf("  %s: ", prompt)
	}
	s := ReadLine()
	if s == "" {
		return def
	}
	return s
}

// Confirm 是/否确认，默认值由 def 决定。
func Confirm(prompt string, def bool) bool {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	fmt.Printf("  %s %s: ", prompt, hint)
	s := strings.ToLower(ReadLine())
	if s == "" {
		return def
	}
	return s == "y" || s == "yes" || s == "是"
}

// Pause 等用户按回车。
func Pause() {
	fmt.Print(Paint(cDim, "  按回车继续…"))
	_, _ = inputReader().ReadString('\n')
}

// Ok / Warn / Fail / Info 打印一条“成功/提示/失败/细节”。
func printLine(color, mark, msg string) { fmt.Println("  " + Paint(color, mark) + msg) }
func Ok(msg string)                     { printLine(cGreen, "✓ ", msg) }
func Warn(msg string)                   { printLine(cYellow, "! ", msg) }
func Fail(msg string)                   { printLine(cRed, "✗ ", msg) }
func Info(msg string)                   { printLine(cDim, "· ", msg) }
