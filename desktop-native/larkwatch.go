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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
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

func watchSeconds(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "30", true
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n < 10 {
		return "30", false
	}
	return strconv.FormatUint(n, 10), true
}

// ApplyLarkWatch 应用看门狗开关：保存偏好并在核心在线时立即生效。
// 拉起失败不回滚开关，错误经状态接口在设置页展示。
func (m *localBackend) ApplyLarkWatch(on bool, groups, seconds string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.watchOn = on
	m.watchGroups = groups
	interval, _ := watchSeconds(seconds)
	m.watchInterval = interval + "s"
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
		"EA_LARKWATCH_INTERVAL":      m.watchInterval,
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

// LarkWatchObservations returns only complete, strictly structured observation
// records from the current process's bounded in-memory stderr buffer. Never
// return arbitrary stderr: even a line containing the marker may contain secrets.
func (m *localBackend) LarkWatchObservations() []string {
	m.mu.Lock()
	buffer := m.watchStderr
	m.mu.Unlock()
	if buffer == nil {
		return nil
	}
	return filteredWatchObservations(buffer.String())
}

var watchObservationPattern = regexp.MustCompile(`^time=([^ ]{1,40}) level=INFO msg="triage observation only; relay unchanged" event=larkwatch-[0-9a-f]{16} needs_owner=([0-9.eE+-]{1,24}) threshold=([0-9.eE+-]{1,24}) below_threshold=(true|false) category=(work|approval|question|routine|unknown) confidence=([0-9.eE+-]{1,24}) messages=([0-9]{1,7})$`)

func filteredWatchObservations(stderr string) []string {
	lines := strings.Split(stderr, "\n")
	// The last fragment may still be in the middle of a write.
	lines = lines[:len(lines)-1]
	var result []string
	for _, line := range lines {
		matches := watchObservationPattern.FindStringSubmatch(line)
		if matches == nil {
			continue
		}
		when, err := time.Parse(time.RFC3339Nano, matches[1])
		if err != nil {
			continue
		}
		values := make([]float64, 3)
		valid := true
		for i, index := range []int{2, 3, 6} {
			values[i], err = strconv.ParseFloat(matches[index], 64)
			if err != nil || values[i] < 0 || values[i] > 1 {
				valid = false
			}
		}
		count, err := strconv.Atoi(matches[7])
		if !valid || err != nil {
			continue
		}
		result = append(result, fmt.Sprintf("%s · 类型 %s · 需主人 %.3f · 阈值 %.3f · 低于阈值 %s · 置信度 %.3f · 消息数 %d", when.Format(time.RFC3339), matches[5], values[0], values[1], matches[4], values[2], count))
	}
	if len(result) > 20 {
		result = result[len(result)-20:]
	}
	return result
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
