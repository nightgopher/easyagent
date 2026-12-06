package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/nightgopher/easyagent/internal/codex"
	"github.com/nightgopher/easyagent/internal/feishu"
)

// Codex 模型清单对齐 ChatGPT 订阅通道实际可用模型（2026-11 实测：
// gpt-5.2/5.1-codex 系在订阅 /codex/responses 返回 400 model not supported；
// gpt-6.2-sol/gpt-6.1-sol/gpt-5.6-sol 实测可用）。与官方 Codex
// models-manager bundled 目录（visibility=list）保持一致。
var codexModels = []codex.Model{
	{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol", ContextWindow: 500000},
	{ID: "gpt-6.2-astra", Name: "GPT-6.2-Astra", ContextWindow: 272000},
	{ID: "gpt-6.1-sol", Name: "GPT-6.1 Sol", ContextWindow: 272000},
	{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", ContextWindow: 500000},
	{ID: "gpt-6-sol", Name: "GPT-6 Sol", ContextWindow: 272000},
	{ID: "gpt-6-luna", Name: "GPT-6 Luna", ContextWindow: 272000},
	{ID: "gpt-6-astra", Name: "GPT-6 Astra", ContextWindow: 272000},
	{ID: "gpt-5.6-sol", Name: "GPT-5.6 Sol", ContextWindow: 272000},
	{ID: "gpt-5.6-terra", Name: "GPT-5.6 Terra", ContextWindow: 272000},
	{ID: "gpt-5.6-luna", Name: "GPT-5.6 Luna", ContextWindow: 272000},
	{ID: "gpt-5.5", Name: "GPT-5.5", ContextWindow: 272000},
}

// runCodexCommand implements `easyagent codex login|status|models|logout`.
// JSON lines keep only the loopback authorize URL, account name and model
// metadata, mirroring the easycode helper contract.
func runCodexCommand(ctx context.Context, args []string, home string, out io.Writer) error {
	if len(args) == 0 || len(args) > 2 {
		return errors.New("usage: easyagent codex login|status|models|logout")
	}
	machine := len(args) == 2 && args[1] == "--machine"
	if len(args) == 2 && !machine {
		return errors.New("usage: easyagent codex login|status|models|logout")
	}
	manager, err := codex.NewManager(home, "")
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	switch args[0] {
	case "login":
		if _, loggedIn, statusErr := manager.Status(ctx); statusErr != nil {
			return statusErr
		} else if loggedIn {
			return errors.New("当前 ChatGPT 账号已登录；请先退出或选择其他已有账号")
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		session, err := manager.StartLogin(ctx)
		if err != nil {
			return err
		}
		defer session.Close()
		if machine {
			err = encoder.Encode(map[string]any{"type": "browser", "url": session.URL})
		} else {
			_, err = fmt.Fprintf(out, "请在浏览器中完成 ChatGPT 登录：%s\n", session.URL)
			if err == nil {
				_ = feishu.OpenBrowserContext(ctx, session.URL)
			}
		}
		if err != nil {
			return err
		}
		if err := session.Wait(ctx); err != nil {
			if errors.Is(err, codex.ErrPortBusy) {
				if machine {
					_ = encoder.Encode(map[string]any{"type": "paste_required"})
					return errors.New("回调端口被占用：完成浏览器登录后，把回调地址粘贴到 `easyagent codex login-paste`")
				}
				_, err = fmt.Fprintln(out, "回调端口被占用：完成浏览器登录后，把浏览器跳转的回调地址原样粘贴到这里（回车确认）：")
				if err != nil {
					return err
				}
				var input string
				if _, err = fmt.Scanln(&input); err != nil {
					return errors.New("读取粘贴内容失败")
				}
				return session.CompleteManual(ctx, input)
			}
			return err
		}
		return printCodexLoginDone(ctx, manager, machine, out, encoder)
	case "status":
		user, loggedIn, err := manager.Status(ctx)
		if err != nil {
			return err
		}
		if machine {
			return encoder.Encode(map[string]any{"type": "status", "logged_in": loggedIn, "user": user})
		}
		if loggedIn {
			_, err = fmt.Fprintln(out, "已登录 Codex（ChatGPT 账号）")
		} else {
			_, err = fmt.Fprintln(out, "尚未登录 Codex 账号")
		}
		return err
	case "models":
		if machine {
			return encoder.Encode(map[string]any{"type": "models", "models": codexModels})
		}
		for _, model := range codexModels {
			if _, err = fmt.Fprintln(out, model.ID); err != nil {
				return err
			}
		}
		return nil
	case "logout":
		if err := manager.Logout(ctx); err != nil {
			return err
		}
		if machine {
			return encoder.Encode(map[string]any{"type": "logout", "ok": true})
		}
		_, err = fmt.Fprintln(out, "已退出 Codex（ChatGPT）账号。")
		return err
	default:
		return errors.New("usage: easyagent codex login|status|models|logout")
	}
}

func printCodexLoginDone(ctx context.Context, manager *codex.Manager, machine bool, out io.Writer, encoder *json.Encoder) error {
	cred, err := manager.CurrentCredentials(ctx)
	if err != nil {
		return err
	}
	if machine {
		return encoder.Encode(map[string]any{"type": "complete", "user": cred.User, "models": codexModels})
	}
	_, err = fmt.Fprintf(out, "登录成功，可用模型 %d 个。\n", len(codexModels))
	return err
}
