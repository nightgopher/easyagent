package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// directAccessConfig 让同一可信网络（如 Tailscale）里的其他设备直接连接这台
// 电脑的本地核心。核心继续在回环地址服务本机界面，另在 Address 上尽力监听；
// 令牌只存钥匙串，不进 connections.json。
type directAccessConfig struct {
	Enabled bool   `json:"enabled"`
	Address string `json:"address"`
	Port    int    `json:"port"`
}

const (
	directAccessSecret  = "direct-access"
	directAccessLoading = "direct-access"
)

func (d *directAccessConfig) listen() string {
	return net.JoinHostPort(d.Address, strconv.Itoa(d.Port))
}

func (d *directAccessConfig) validate() error {
	addr, err := netip.ParseAddr(d.Address)
	if err != nil || addr.IsLoopback() || !addr.IsGlobalUnicast() {
		return errors.New("请选择这台电脑网卡上的地址")
	}
	if d.Port < 1 || d.Port > 65535 {
		return errors.New("直连端口无效，请重新开启直连")
	}
	return nil
}

// readDirectAccess 返回已启用且配置完整的直连设置；未启用、文件缺失或配置
// 无效时返回 nil，核心只服务本机。
func readDirectAccess(dir string) *directAccessConfig {
	data, err := os.ReadFile(filepath.Join(dir, "connections.json"))
	if err != nil {
		return nil
	}
	var cfg clientConfig
	if json.Unmarshal(data, &cfg) != nil || cfg.DirectAccess == nil || !cfg.DirectAccess.Enabled || cfg.DirectAccess.validate() != nil {
		return nil
	}
	return cfg.DirectAccess
}

func newDirectToken() (string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(random[:]), nil
}

// directToken 返回直连令牌；钥匙串里还没有时生成并保存。
func directToken(secrets secretStore) (string, error) {
	token, err := secrets.Get(directAccessSecret)
	if err != nil || token != "" {
		return token, err
	}
	if token, err = newDirectToken(); err != nil {
		return "", err
	}
	return token, secrets.Set(directAccessSecret, token)
}

// secretSnapshot 记录一条钥匙串条目，供应用失败时恢复。
type secretSnapshot struct {
	value  string
	exists bool
}

func readSecret(secrets secretStore, name string) (secretSnapshot, error) {
	value, err := secrets.Get(name)
	return secretSnapshot{value: value, exists: value != ""}, err
}

func (s secretSnapshot) restore(secrets secretStore, name string) error {
	if s.exists {
		return secrets.Set(name, s.value)
	}
	return secrets.Delete(name)
}

// directAddress 是本机网卡上可供直连使用的一个地址。Tailnet 标记
// 100.64.0.0/10，即 Tailscale、Headscale 等组网工具分配的地址段。
type directAddress struct {
	IP, Name string
	Tailnet  bool
}

type interfaceAddress struct{ Name, IP string }

var tailnetRange = netip.MustParsePrefix("100.64.0.0/10")

// directCandidates 从网卡地址里挑出可用于直连的地址：去掉回环与链路本地，
// tailnet 地址排在最前，其后按接口名与地址排序。
func directCandidates(all []interfaceAddress) []directAddress {
	var result []directAddress
	for _, item := range all {
		addr, err := netip.ParseAddr(item.IP)
		if err != nil || addr.IsLoopback() || !addr.IsGlobalUnicast() {
			continue
		}
		result = append(result, directAddress{IP: addr.String(), Name: item.Name, Tailnet: tailnetRange.Contains(addr)})
	}
	slices.SortStableFunc(result, func(a, b directAddress) int {
		if a.Tailnet != b.Tailnet {
			if a.Tailnet {
				return -1
			}
			return 1
		}
		if byName := strings.Compare(a.Name, b.Name); byName != 0 {
			return byName
		}
		return strings.Compare(a.IP, b.IP)
	})
	return result
}

// localInterfaceAddresses 读取已启用网卡上的全部地址。
func localInterfaceAddresses() []interfaceAddress {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var all []interfaceAddress
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if prefix, err := netip.ParsePrefix(addr.String()); err == nil {
				all = append(all, interfaceAddress{Name: iface.Name, IP: prefix.Addr().String()})
			}
		}
	}
	return all
}

// freeDirectPort 在 address 上挑一个当前空闲的端口。
func freeDirectPort(address string) (int, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(address, "0"))
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// nativeDirectAccess 是设置页展示用的本机直连状态，只存在于内存中。
// Error 是上一次应用直连设置的失败原因，保留到下一次应用。
type nativeDirectAccess struct {
	Loaded          bool
	Addresses       []directAddress
	Token, TokenErr string
	Error           string
}

// DirectStatus 返回直连未生效的原因；空字符串表示直连正常或未开启。
func (m *localBackend) DirectStatus() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.directErr
}

// refreshDirectAccess 在后台读取本机网卡地址和直连令牌，供设置页展示。
func (a *preview) refreshDirectAccess() {
	l := a.Live
	enabled := l.Config.DirectAccess != nil && l.Config.DirectAccess.Enabled
	epoch, secrets := l.epoch, l.Secrets
	keptError := l.Direct.Error
	go func() {
		state := nativeDirectAccess{Loaded: true, Addresses: directCandidates(localInterfaceAddresses()), Error: keptError}
		if enabled {
			token, err := secrets.Get(directAccessSecret)
			state.Token = token
			if err != nil {
				state.TokenErr = err.Error()
			}
		}
		a.post(epoch, func() { l.Direct = state })
	}()
}

// applyDirectAccess 开启（next 非空）、轮换令牌（rotate）或关闭（next 为 nil）
// 直连。先确认核心空闲，再落盘并重启核心；失败时恢复原配置与令牌。
func (a *preview) applyDirectAccess(next *directAccessConfig, rotate bool) {
	l := a.Live
	if !a.Settings.host().Local {
		l.Error = "请在运行 EasyAgent 的那台电脑上管理直连"
		return
	}
	if l.configBusy() {
		l.Error = "正在保存配置，请稍后再试"
		return
	}
	for _, s := range a.Sessions {
		if s.Running || s.Pending || s.Sending {
			l.Error = "请先等待或停止正在运行的任务"
			return
		}
	}
	if next != nil {
		if err := next.validate(); err != nil {
			l.Error = err.Error()
			return
		}
	}
	a.cancelDirectPair()
	notice := "直连已关闭，之前分享的地址和令牌已失效。"
	if next != nil {
		notice = "直连已开启：其他设备填写地址和令牌即可连接这台电脑。"
		if rotate {
			notice = "直连令牌已更新，之前分享的令牌立即失效。"
		}
	}
	l.Loading[directAccessLoading] = true
	epoch, ctx, secrets, dir := l.epoch, l.ctx, l.Secrets, l.Dir
	model := l.Config.Model
	old := cloneConfig(l.Config)
	updated := cloneConfig(old)
	updated.DirectAccess = next
	go func() {
		var err, rollbackErr error
		var previous secretSnapshot
		var configWritten, coreStopped, tokenWritten bool
		if err = l.Core.ensureIdle(ctx); err == nil && next != nil {
			previous, err = readSecret(secrets, directAccessSecret)
			if err == nil && (rotate || !previous.exists) {
				var token string
				if token, err = newDirectToken(); err == nil {
					tokenWritten = true // Set 可能写入成功后才报错
					err = secrets.Set(directAccessSecret, token)
				}
			}
		}
		if err == nil {
			err = atomicJSON(filepath.Join(dir, "connections.json"), updated)
			configWritten = err == nil
		}
		if err == nil {
			l.Core.stop()
			coreStopped = true
			_, err = l.Core.start(ctx, dir, model, secrets)
		}
		var cleanupErr error
		if err == nil && next == nil {
			// 核心已换成随机令牌，旧令牌只是钥匙串里的残留；清理失败不影响本机使用。
			cleanupErr = secrets.Delete(directAccessSecret)
		}
		if err != nil {
			if tokenWritten {
				rollbackErr = errors.Join(rollbackErr, previous.restore(secrets, directAccessSecret))
			}
			if configWritten {
				rollbackErr = errors.Join(rollbackErr, atomicJSON(filepath.Join(dir, "connections.json"), old))
			}
			if coreStopped {
				l.Core.stop()
				_, restartErr := l.Core.start(ctx, dir, model, secrets)
				rollbackErr = errors.Join(rollbackErr, restartErr)
			}
		}
		a.post(epoch, func() {
			l.Loading[directAccessLoading] = false
			l.Direct.Error = ""
			if err != nil {
				// 重连会清空全局错误，失败原因同时留在直连卡片上。
				message := "应用失败，已恢复原配置：" + err.Error()
				if rollbackErr != nil {
					message = "应用失败：" + err.Error() + "；恢复原配置失败，请检查连接设置：" + rollbackErr.Error()
				}
				l.Error, l.Direct.Error = message, message
				a.connectLive()
				return
			}
			l.Config = updated
			l.Notice = notice
			if cleanupErr != nil {
				l.Direct.Error = "直连已关闭，但钥匙串里的旧令牌未能清理：" + cleanupErr.Error()
			}
			a.connectLive()
		})
	}()
}

// Only suggest a single private IPv4 on a common LAN interface. Interface
// names are hints, not evidence of trust or reachability from the phone.
func (d nativeDirectAccess) localChoice() string {
	var ip string
	for _, c := range d.Addresses {
		addr, err := netip.ParseAddr(c.IP)
		if err != nil || !addr.Is4() || !addr.IsPrivate() {
			continue
		}
		name := strings.ToLower(c.Name)
		if !(strings.HasPrefix(name, "en") || strings.HasPrefix(name, "eth") || strings.HasPrefix(name, "wl") || strings.HasPrefix(name, "wi-fi") || strings.HasPrefix(name, "以太网")) {
			continue
		}
		if ip != "" && ip != c.IP {
			return ""
		}
		ip = c.IP
	}
	return ip
}

func (d nativeDirectAccess) selectedIP(manual string) string {
	if manual == "" {
		return d.localChoice()
	}
	for _, c := range d.Addresses {
		if c.IP == manual {
			return manual
		}
	}
	return ""
}

// enableDirectAccess 用当前选中的网卡地址开启直连。
func (a *preview) enableDirectAccess() {
	l := a.Live
	address := l.Direct.selectedIP(a.Settings.DirectAddress)
	if address == "" {
		l.Error = "请先选择连接地址"
		if a.Settings.DirectAddress != "" {
			l.Error = "所选地址已不在本机网卡上，请重新选择"
		}
		return
	}
	port, err := freeDirectPort(address)
	if err != nil {
		l.Error = "无法在所选地址上分配端口：" + err.Error()
		return
	}
	a.applyDirectAccess(&directAccessConfig{Enabled: true, Address: address, Port: port}, false)
}
