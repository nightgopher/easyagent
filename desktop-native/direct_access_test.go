package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"
)

// TestDirectAccessStubCore 在子进程里充当本地核心：记录启动参数与令牌，在
// --listen 指定的地址上应答 /health、/sessions 与 /ws，直到收到 SIGINT。
func TestDirectAccessStubCore(t *testing.T) {
	record := os.Getenv("EA_TEST_CORE_RECORD")
	// 其他测试用 t.Setenv 设置的变量只在自己的执行期间存在；这里再确认确实带着
	// 核心参数被启动，避免被当作普通测试误执行。
	if record == "" || len(stubCoreArgs()) == 0 {
		t.Skip("仅作为 TestLocalCore* 的子进程核心")
	}
	args := stubCoreArgs()
	address := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--listen" {
			address = args[i+1]
		}
	}
	if err := os.WriteFile(record, []byte(strings.Join(args, " ")+"\n"+os.Getenv("EA_SERVER_API_KEY")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("stub listen %s: %v", address, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.HandleFunc("/sessions", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) })
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Upgrade(w, r, nil, 32<<10, 32<<10)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(listener) }()
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	<-interrupt
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func stubCoreArgs() []string {
	for i, arg := range os.Args {
		if arg == "--" {
			return os.Args[i+1:]
		}
	}
	return nil
}

const stubCoreScript = `#!/bin/sh
case " $* " in *" --also-listen "*) [ "$EA_TEST_CORE_FAIL_DIRECT" = 1 ] && exit 3 ;; esac
exec "$EA_TEST_CORE_HELPER" -test.run=TestDirectAccessStubCore -- "$@"
`

type brokenDirectSecrets struct{ memorySecrets }

func (s *brokenDirectSecrets) Get(name string) (string, error) {
	if name == directAccessSecret {
		return "", errors.New("keychain locked")
	}
	return s.memorySecrets.Get(name)
}

// testableDirectAddress 返回本机一个真实可绑定的非回环地址；没有则跳过。
func testableDirectAddress(t *testing.T) string {
	t.Helper()
	for _, candidate := range directCandidates(localInterfaceAddresses()) {
		if _, err := freeDirectPort(candidate.IP); err == nil {
			return candidate.IP
		}
	}
	t.Skip("本机没有可用于测试的非回环地址")
	return ""
}

func writeDirectConfig(t *testing.T, dir string, direct *directAccessConfig) {
	t.Helper()
	data, err := json.Marshal(clientConfig{Hosts: []hostConfig{{ID: "local", Name: "Local", Local: true}}, ActiveHost: "local", DirectAccess: direct})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "connections.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

// directAccessFixture 装好桩核心并返回已加载配置的预览，以及记录文件路径。
func directAccessFixture(t *testing.T, direct *directAccessConfig, secrets secretStore) (*preview, string) {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "core-record")
	if err := os.WriteFile(filepath.Join(dir, "stub-core"), []byte(stubCoreScript), 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("EASYAGENT_NATIVE_CORE", filepath.Join(dir, "stub-core"))
	t.Setenv("EA_TEST_CORE_HELPER", exe)
	t.Setenv("EA_TEST_CORE_RECORD", record)
	t.Setenv("EA_TEST_CORE_FAIL_DIRECT", "")
	if direct != nil {
		writeDirectConfig(t, dir, direct)
	}
	a := newConnectedPreview(dir)
	a.Live.Secrets = secrets
	t.Cleanup(func() {
		if a.Live.ctx.Err() == nil {
			a.closeLive()
		}
	})
	return a, record
}

func waitCoreConnected(t *testing.T, a *preview) {
	t.Helper()
	waitNative(t, a, func() bool { return !a.Live.Loading[directAccessLoading] && a.Live.Client != nil && !a.Live.Connecting })
}

// waitLiveConnected 等待本机界面与核心的连接（含 WebSocket）完全建立。
func waitLiveConnected(t *testing.T, a *preview) {
	t.Helper()
	waitNative(t, a, func() bool { return a.Live.Connected })
}

// readCoreRecord 返回桩核心最近一次启动的参数与令牌。
func readCoreRecord(t *testing.T, record string) (string, string) {
	t.Helper()
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(data), "\n", 3)
	if len(lines) < 2 {
		t.Fatalf("unexpected core record %q", data)
	}
	return lines[0], lines[1]
}

func TestLocalCoreAddsDirectListenerWithStoredToken(t *testing.T) {
	direct := &directAccessConfig{Enabled: true, Address: "192.0.2.10", Port: 41001}
	a, record := directAccessFixture(t, direct, &memorySecrets{values: map[string]string{directAccessSecret: "stored-direct-token"}})
	a.connectLive()
	waitCoreConnected(t, a)
	waitLiveConnected(t, a)
	args, token := readCoreRecord(t, record)
	if !strings.HasPrefix(args, "serve --listen 127.0.0.1:") || !strings.HasSuffix(args, " --also-listen 192.0.2.10:41001") {
		t.Fatalf("core did not keep loopback and add the direct listener: %q", args)
	}
	if token != "stored-direct-token" || a.Live.Client.Token != token {
		t.Fatalf("core and local client must share the stored token: core=%q client=%q", token, a.Live.Client.Token)
	}
	if a.Live.Core.DirectStatus() != "" || !a.Live.Connected {
		t.Fatalf("direct access reported a problem or the local client is not connected: %q", a.Live.Core.DirectStatus())
	}
}

func TestLocalCoreCreatesMissingDirectToken(t *testing.T) {
	secrets := &memorySecrets{}
	a, record := directAccessFixture(t, &directAccessConfig{Enabled: true, Address: "192.0.2.10", Port: 41002}, secrets)
	a.connectLive()
	waitCoreConnected(t, a)
	args, token := readCoreRecord(t, record)
	stored, _ := secrets.Get(directAccessSecret)
	if !strings.Contains(args, "--also-listen") || len(token) != 64 || stored != token {
		t.Fatalf("missing token was not created and reused: args=%q stored=%t", args, stored != "")
	}
}

func TestLocalCoreStaysLocalWhenDirectTokenIsUnavailable(t *testing.T) {
	a, record := directAccessFixture(t, &directAccessConfig{Enabled: true, Address: "192.0.2.10", Port: 41003}, &brokenDirectSecrets{})
	a.connectLive()
	waitCoreConnected(t, a)
	waitLiveConnected(t, a)
	args, token := readCoreRecord(t, record)
	if strings.Contains(args, "--also-listen") || token == "" || !a.Live.Connected {
		t.Fatalf("unavailable token must not block local use: args=%q connected=%t", args, a.Live.Connected)
	}
	if !strings.HasPrefix(a.Live.Core.DirectStatus(), "直连未生效") {
		t.Fatalf("direct access problem not surfaced: %q", a.Live.Core.DirectStatus())
	}
}

func TestLocalCoreIgnoresDisabledOrInvalidDirectAccess(t *testing.T) {
	for name, direct := range map[string]*directAccessConfig{
		"disabled":   {Enabled: false, Address: "192.0.2.10", Port: 41004},
		"loopback":   {Enabled: true, Address: "127.0.0.1", Port: 41004},
		"link-local": {Enabled: true, Address: "fe80::1", Port: 41004},
		"no port":    {Enabled: true, Address: "192.0.2.10"},
	} {
		t.Run(name, func(t *testing.T) {
			a, record := directAccessFixture(t, direct, &memorySecrets{})
			a.connectLive()
			waitCoreConnected(t, a)
			if args, _ := readCoreRecord(t, record); strings.Contains(args, "--also-listen") {
				t.Fatalf("core must stay loopback-only: %q", args)
			}
			if a.Live.Core.DirectStatus() != "" {
				t.Fatalf("inactive direct access reported %q", a.Live.Core.DirectStatus())
			}
		})
	}
}

func TestApplyDirectAccessEnableRotateAndDisable(t *testing.T) {
	address := testableDirectAddress(t)
	secrets := &memorySecrets{}
	a, record := directAccessFixture(t, nil, secrets)
	a.connectLive()
	waitCoreConnected(t, a)

	a.Live.Direct = nativeDirectAccess{Loaded: true, Addresses: directCandidates(localInterfaceAddresses())}
	a.Settings.DirectAddress = address
	a.enableDirectAccess()
	waitCoreConnected(t, a)
	direct := readDirectAccess(a.Live.Dir)
	if direct == nil || direct.Address != address || a.Live.Config.DirectAccess == nil {
		t.Fatalf("direct access was not persisted: %+v", direct)
	}
	first, _ := secrets.Get(directAccessSecret)
	args, token := readCoreRecord(t, record)
	if first == "" || token != first || !strings.HasSuffix(args, " --also-listen "+direct.listen()) {
		t.Fatalf("enabled core must use the stored token and listen on %s: args=%q", direct.listen(), args)
	}
	config, err := os.ReadFile(filepath.Join(a.Live.Dir, "connections.json"))
	if err != nil || strings.Contains(string(config), first) {
		t.Fatalf("direct token leaked into connections.json: %v", err)
	}

	a.applyDirectAccess(a.Live.Config.DirectAccess, true)
	waitCoreConnected(t, a)
	second, _ := secrets.Get(directAccessSecret)
	if _, token = readCoreRecord(t, record); second == "" || second == first || token != second {
		t.Fatalf("rotation did not replace the token: first=%t second=%t", first != "", second != "")
	}
	if rotated := readDirectAccess(a.Live.Dir); rotated == nil || rotated.Address != direct.Address || rotated.Port != direct.Port {
		t.Fatalf("rotation changed the listener: %+v", rotated)
	}

	a.applyDirectAccess(nil, false)
	waitCoreConnected(t, a)
	if args, token = readCoreRecord(t, record); strings.Contains(args, "--also-listen") || token == second {
		t.Fatalf("disabled core must drop the listener and the token: args=%q", args)
	}
	if leftover, _ := secrets.Get(directAccessSecret); readDirectAccess(a.Live.Dir) != nil || a.Live.Config.DirectAccess != nil || leftover != "" {
		t.Fatalf("disabling left state behind: config=%+v token=%t", a.Live.Config.DirectAccess, leftover != "")
	}
}

func TestApplyDirectAccessRollsBackWhenCoreRefusesListener(t *testing.T) {
	address := testableDirectAddress(t)
	secrets := &memorySecrets{}
	a, record := directAccessFixture(t, nil, secrets)
	a.connectLive()
	waitCoreConnected(t, a)

	t.Setenv("EA_TEST_CORE_FAIL_DIRECT", "1")
	a.applyDirectAccess(&directAccessConfig{Enabled: true, Address: address, Port: 41005}, false)
	waitCoreConnected(t, a)
	args, _ := readCoreRecord(t, record)
	if token, _ := secrets.Get(directAccessSecret); readDirectAccess(a.Live.Dir) != nil || a.Live.Config.DirectAccess != nil || token != "" || strings.Contains(args, "--also-listen") {
		t.Fatalf("failed apply was not rolled back: config=%+v token=%t args=%q", a.Live.Config.DirectAccess, token != "", args)
	}
	// 重连会清空全局错误，失败原因必须留在直连卡片上。
	if !strings.Contains(a.Live.Direct.Error, "已恢复原配置") {
		t.Fatalf("failure not reported: %q", a.Live.Direct.Error)
	}
}

func TestApplyDirectAccessRefusesWhenTasksAreRunning(t *testing.T) {
	a, record := directAccessFixture(t, nil, &memorySecrets{})
	a.connectLive()
	waitCoreConnected(t, a)
	a.Sessions[0].Running = true
	a.applyDirectAccess(&directAccessConfig{Enabled: true, Address: "192.0.2.10", Port: 41006}, false)
	if a.Live.Loading[directAccessLoading] || a.Live.Config.DirectAccess != nil || !strings.Contains(a.Live.Error, "请先等待或停止正在运行的任务") {
		t.Fatalf("apply started while a task was running: %q", a.Live.Error)
	}
	if args, _ := readCoreRecord(t, record); strings.Contains(args, "--also-listen") {
		t.Fatalf("core was restarted: %q", args)
	}
}

func TestDirectCandidatesPreferTailnetAndSkipUnusableAddresses(t *testing.T) {
	got := directCandidates([]interfaceAddress{
		{Name: "lo0", IP: "127.0.0.1"},
		{Name: "en0", IP: "192.168.5.23"},
		{Name: "en0", IP: "fe80::1"},
		{Name: "utun9", IP: "100.64.0.7"},
		{Name: "utun9", IP: "fd7a:115c:a1e0::7"},
		{Name: "en0", IP: "not-an-address"},
		{Name: "utun5", IP: "100.100.1.2"},
	})
	var ips []string
	for _, candidate := range got {
		ips = append(ips, candidate.IP)
	}
	// tailnet 地址在前（其中按接口名 utun5 → utun9 排序），其后是普通地址。
	if strings.Join(ips, " ") != "100.100.1.2 100.64.0.7 192.168.5.23 fd7a:115c:a1e0::7" {
		t.Fatalf("unexpected candidates: %v", ips)
	}
	if !got[0].Tailnet || !got[1].Tailnet || got[2].Tailnet {
		t.Fatalf("tailnet flag wrong: %+v", got)
	}
}

func TestCloneConfigCopiesDirectAccess(t *testing.T) {
	original := clientConfig{DirectAccess: &directAccessConfig{Enabled: true, Address: "192.0.2.10", Port: 41007}}
	copied := cloneConfig(original)
	copied.DirectAccess.Port = 1
	if original.DirectAccess.Port != 41007 {
		t.Fatalf("clone shares the direct access config: %+v", original.DirectAccess)
	}
}

func TestEnableDirectAccessRefusesAddressNotOnThisComputer(t *testing.T) {
	a, _ := directAccessFixture(t, nil, &memorySecrets{})
	a.Live.Direct = nativeDirectAccess{Loaded: true, Addresses: []directAddress{{IP: "192.0.2.10", Name: "en0"}}}
	a.Settings.DirectAddress = "192.0.2.11"
	a.enableDirectAccess()
	if a.Live.Loading[directAccessLoading] || a.Live.Config.DirectAccess != nil || !strings.Contains(a.Live.Error, "已不在本机网卡上") {
		t.Fatalf("stale address was accepted: %q", a.Live.Error)
	}
}

func TestDirectAccessSettingsCard(t *testing.T) {
	a := alignmentPreview(t)
	a.Settings.Hosts = []demoHost{{ID: "local", Name: "此 Mac", Local: true}}
	a.Settings.Host = 0
	a.Settings.Open, a.Settings.Tab = true, "remote-access"
	a.refreshDirectAccess()
	waitNative(t, a, func() bool { return a.Live.Direct.Loaded })
	tt := ui.NewTester(a.View, 1080, 1600)
	if !tt.HasText("开启直连") || tt.HasText("关闭直连") {
		t.Fatal("disabled direct access card missing")
	}
	a.Live.Config.DirectAccess = &directAccessConfig{Enabled: true, Address: "192.0.2.10", Port: 41008}
	a.Live.Direct.Token = "direct-secret-7f3a"
	touch()
	tt.Frame()
	click(t, tt, "手动连接")
	if !tt.HasText("http://192.0.2.10:41008") || !tt.HasText("关闭直连") || !tt.HasText("重新生成令牌") || tt.HasText("开启直连") {
		t.Fatal("enabled direct access card missing")
	}
	if tt.HasText("direct-secret-7f3a") {
		t.Fatal("direct token rendered as text")
	}
	a.closeSettings()
	if a.Live.Direct.Token != "" {
		t.Fatal("direct token survived closing settings")
	}
}

func TestDirectAccessSimpleChoice(t *testing.T) {
	a := alignmentPreview(t)
	a.Settings.Hosts = []demoHost{{ID: "local", Name: "此 Mac", Local: true}}
	a.Settings.Host = 0
	a.Settings.Open, a.Settings.Tab = true, "remote-access"
	d := &a.Live.Direct
	d.Loaded = true
	d.Addresses = directCandidates([]interfaceAddress{{"utun1", "100.64.0.2"}, {"en0", "192.168.5.2"}, {"utun2", "fd7a:115c:a1e0::2"}, {"utun3", "10.60.49.64"}})
	if d.selectedIP("") != "192.168.5.2" {
		t.Fatal(d.Addresses)
	}
	tt := ui.NewTester(a.View, 1150, 1150)
	if !tt.HasText("手动选择地址") || tt.HasText("100.64.0.2 · utun1") {
		t.Fatal("expected collapsed address list")
	}
	if dir := os.Getenv("EASYAGENT_PREVIEW_SNAPSHOTS"); dir != "" {
		saveSnapshot(t, tt, filepath.Join(dir, "direct-simple.png"))
	}
	click(t, tt, "手动选择地址")
	click(t, tt, "100.64.0.2 · utun1")
	if d.selectedIP(a.Settings.DirectAddress) != "100.64.0.2" {
		t.Fatal("manual selection lost")
	}
	click(t, tt, "恢复自动选择")
	if a.Settings.DirectAddress != "" {
		t.Fatal("manual override retained")
	}
	d.Addresses = append(d.Addresses, directAddress{IP: "10.1.1.2", Name: "en1"})
	if d.selectedIP("") != "" {
		t.Fatal("ambiguous LAN chosen")
	}
	d.Addresses = directCandidates([]interfaceAddress{{"utun2", "10.60.49.64"}, {"en0", "8.8.8.8"}})
	if d.selectedIP("") != "" || d.selectedIP("192.168.5.2") != "" {
		t.Fatal("unexpected fallback")
	}
}
