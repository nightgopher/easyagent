package main

// 桌面托管的 lark 看门狗：随核心拉起 `watch serve` 子进程。核心地址与令牌
// 每次启动都会轮换，托管进程由桌面在核心就绪后用当次值直接注入，核心重启
// 时随 stop/start 一并重启，不存在地址漂移；唤醒目标会话由子进程按 EA_HOME
// 下的 feishu-routes.json 自动发现（恰好一个 owner 会话即生效）。
//
// lark-cli 由看门狗按用户身份轮询飞书，GUI 启动的进程没有 shell PATH，因此
// 这里按常见安装位置解析出绝对路径传给 EA_LARKWATCH_LARK_CLI。

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// watchStopGrace 是停止看门狗进程的宽限期，超时强杀。
const watchStopGrace = 5 * time.Second

// larkLookPath/larkStat 抽成变量供测试注入。
var (
	larkLookPath = exec.LookPath
	larkStat     = func(path string) bool { _, err := os.Stat(path); return err == nil }
	nodeLookPath = exec.LookPath
)

// resolveLarkCLI 按 PATH 与常见用户级安装位置解析 lark-cli 绝对路径。
func resolveLarkCLI(home string) string {
	if path, err := larkLookPath("lark-cli"); err == nil {
		return path
	}
	for _, candidate := range []string{
		filepath.Join(home, ".npm-global", "bin", "lark-cli"),
		filepath.Join(home, ".local", "bin", "lark-cli"),
		"/opt/homebrew/bin/lark-cli",
		"/usr/local/bin/lark-cli",
	} {
		if larkStat(candidate) {
			return candidate
		}
	}
	return ""
}

// resolveNodeDir locates the Node.js runtime directory: lark-cli is a
// Node program whose `#!/usr/bin/env node` shebang needs node on PATH,
// and Homebrew/nvm installs live outside the PATH a GUI-spawned process
// inherits.
func resolveNodeDir(home string) string {
	if path, err := nodeLookPath("node"); err == nil {
		return filepath.Dir(path)
	}
	for _, candidate := range []string{
		"/opt/homebrew/bin/node",
		"/usr/local/bin/node",
	} {
		if larkStat(candidate) {
			return filepath.Dir(candidate)
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin")); len(matches) > 0 {
		return matches[len(matches)-1]
	}
	return ""
}

// ApplyLarkWatch 应用看门狗开关：保存偏好并在核心在线时立即生效。
// 拉起失败不回滚开关，错误经状态接口在设置页展示。
func (m *localBackend) ApplyLarkWatch(on bool, groups string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.watchOn = on
	m.watchGroups = groups
	m.watchErr = ""
	if m.client != nil {
		if on {
			if err := m.startLarkWatchLocked(); err != nil {
				m.watchErr = err.Error()
			}
		} else {
			m.stopLarkWatchLocked()
		}
	}
}

// startLarkWatchLocked 在核心就绪后拉起看门狗子进程；重复调用先停旧进程。
// 调用方需持有 m.mu 且 m.client 已就绪。
func (m *localBackend) startLarkWatchLocked() error {
	m.watchErr = ""
	m.stopLarkWatchLocked()
	if m.client == nil {
		return nil
	}
	binary, err := coreBinary()
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	larkCLI := resolveLarkCLI(home)
	if larkCLI == "" {
		return errors.New("未找到 lark-cli，请先安装并完成 lark-cli auth login")
	}
	pathDirs := []string{filepath.Dir(larkCLI)}
	if nodeDir := resolveNodeDir(home); nodeDir != "" {
		pathDirs = append(pathDirs, nodeDir)
	}
	pathDirs = append(pathDirs, os.Getenv("PATH"))
	// m.client belongs exclusively to the loopback core spawned by localBackend.
	// Its port rotates on restart; its private core home is stable.
	coreHome, err := filepath.Abs(filepath.Join(m.dir, "core-home"))
	if err != nil {
		return err
	}
	env := map[string]string{
		"EA_LARKWATCH_STATUS":        "1",
		"EA_LARKWATCH_LOCAL_CORE_ID": coreHome,
		"EA_LARKWATCH_CORE_URL":      m.client.URL,
		"EA_SERVER_API_KEY":          m.client.Token,
		"EA_HOME":                    coreHome,
		"EA_LARKWATCH_LARK_CLI":      larkCLI,
		"EA_LARKWATCH_GROUP_CHATS":   m.watchGroups,
		"PATH":                       strings.Join(pathDirs, ":"),
	}
	stderr := newRingBuffer(8192)
	cmd := exec.Command(binary, "watch", "serve") //nolint:gosec // 与核心 helper 同源：Bin 为本机装配的核心，参数固定
	cmd.Env = filterEnvironment(env)
	cmd.Stdout = &watchDeliveryStream{status: &m.watchDelivery}
	cmd.Stderr = stderr
	if err = cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // also drains stdout before discarding this process's state
		m.watchDelivery.processExited(done)
	}()
	m.watchCmd, m.watchDone, m.watchStderr = cmd, done, stderr
	return nil
}

// stopLarkWatch 终止看门狗子进程；无进程时是空操作。
func (m *localBackend) stopLarkWatch() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLarkWatchLocked()
}

func (m *localBackend) stopLarkWatchLocked() {
	if m.watchCmd == nil {
		return
	}
	cmd, done := m.watchCmd, m.watchDone
	m.watchCmd, m.watchDone, m.watchStderr = nil, nil, nil
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-done:
	case <-time.After(watchStopGrace):
		_ = cmd.Process.Kill()
		<-done
	}
}

// LarkWatchStatus reports state without exposing arbitrary process stderr.
func (m *localBackend) LarkWatchStatus() (on, running bool, detail string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	on = m.watchOn
	if m.watchCmd == nil {
		if m.watchErr != "" {
			detail = "看门狗启动失败，请检查本机配置。"
		}
		return on, false, detail
	}
	select {
	case <-m.watchDone:
		return on, false, "看门狗已退出，请检查本机配置。"
	default:
		return on, true, m.watchDelivery.current()
	}
}
