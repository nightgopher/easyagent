package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const researchFile = "web-research.json"
const chatHome = "https://chatgpt.com/"

type researchLink struct {
	Host, Project, Title, URL string
	Pinned, Archived          bool
}
type researchForm struct {
	Question, Title, URL, Notes, Filter string
	Archived                            bool
}
type researchState struct {
	Chat         *webChat
	Clips        []researchClip
	ClipsInvalid bool
	Links        []researchLink
	Invalid      bool
	Forms        map[string]*researchForm
}

func (r *researchState) load(dir string) {
	data, err := os.ReadFile(filepath.Join(dir, clipsFile))
	if !errors.Is(err, os.ErrNotExist) && (err != nil || json.Unmarshal(data, &r.Clips) != nil) {
		r.ClipsInvalid = true
		r.Clips = nil
	}
	data, err = os.ReadFile(filepath.Join(dir, researchFile))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || json.Unmarshal(data, &r.Links) != nil {
		r.Invalid = true
		r.Links = nil
	}
}

var chatPath = regexp.MustCompile(`^/(?:g/[\p{L}\p{N}\p{M}_-]+/)?c/[A-Za-z0-9_-]+/?$`)

func chatURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "chatgpt.com") || u.User != nil || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || !chatPath.MatchString(u.Path) {
		return ""
	}
	return "https://chatgpt.com" + strings.TrimSuffix((&url.URL{Path: u.Path}).EscapedPath(), "/")
}

func (r *researchState) list(host, project, query string, archived bool) []researchLink {
	var out []researchLink
	for _, v := range r.Links {
		if v.Host == host && v.Project == project && v.Archived == archived && strings.Contains(strings.ToLower(v.Title+" "+v.URL), strings.ToLower(strings.TrimSpace(query))) {
			out = append(out, v)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pinned && !out[j].Pinned })
	return out
}

func (l *liveState) changeResearch(v researchLink, remove bool) error {
	r := &l.Research
	if r.Invalid {
		return errors.New("本地调研列表无法读取，已保留原文件")
	}
	v.Title = strings.TrimSpace(v.Title)
	v.URL = chatURL(v.URL)
	if v.Host != l.Config.ActiveHost || v.URL == "" || v.Title == "" {
		return errors.New("请填写标题和 ChatGPT 原对话链接，例如 https://chatgpt.com/c/…")
	}
	var next []researchLink
	if !remove {
		next = append(next, v)
	}
	for _, old := range r.Links {
		if old.Host != v.Host || old.Project != v.Project || old.URL != v.URL {
			next = append(next, old)
		}
	}
	if err := atomicJSON(filepath.Join(l.Dir, researchFile), next); err != nil {
		return err
	}
	r.Links = next
	return nil
}

func egoCLI() string {
	if p, err := exec.LookPath("ego-browser"); err == nil && filepath.IsAbs(p) {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		if p, err := exec.LookPath(filepath.Join(home, ".local", "bin", "ego-browser")); err == nil {
			return p
		}
	}
	return ""
}

// Only a user-initiated handoff. No submit, response extraction or account access.
func openChat(ctx context.Context, target, question string) error {
	if target != chatHome && (target == "" || target != chatURL(target)) {
		return errors.New("请使用 ChatGPT 原对话链接")
	}
	bin := egoCLI()
	if bin == "" {
		return errors.New("未找到 ego-browser，请先安装 ego-lite 并启用命令行工具")
	}
	raw, _ := json.Marshal([]string{target, question})
	script := `const [url,question] = ` + string(raw) + `;
const task = await taskSpace("EasyAgent 网页调研 " + Date.now());
const page = task.page("p1");
try {
 await page.goto(url);
 if(question) {
   const selector = 'form .ProseMirror[contenteditable=true][role=textbox], #prompt-textarea[contenteditable=true]';
   const editor = "loc=css:" + selector;
   await page.waitForSelector(editor, {state:"visible", timeout:12000});
   const current = new URL(await page.url());
   if(current.origin !== "https://chatgpt.com" || current.pathname.replace(/\/$/, "") !== new URL(url).pathname.replace(/\/$/, "")) throw Error("unexpected chat");
   const empty = await page.evaluate(css => {
      const fields = document.querySelectorAll(css);
      return fields.length === 1 && !fields[0].textContent.trim() && !fields[0].querySelector("img");
   },selector);
   if(!empty) throw Error("existing draft");
   await page.fill(editor,question);
 }
} finally {
 await task.finish({keep:["p1"]});
}`
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "nodejs")
	cmd.Stdin = strings.NewReader(script)
	if err := cmd.Run(); err != nil {
		return errors.New("未能完成网页操作，请检查 ego-lite 和 ChatGPT 登录状态。问题仍在，可手动复制")
	}
	return nil
}

func importResearch(ctx context.Context, b *backendClient, dir, body string) error {
	if len(body) > 1024*1024 {
		return errors.New("调研成果超过知识库的 1 MiB 限制，请分段导入")
	}
	var sources struct{ Sources []struct{ ID, Path string } }
	if err := b.request(ctx, "GET", "/knowledge/sources", nil, &sources); err != nil {
		return err
	}
	folder := filepath.Join(dir, "web-research")
	if err := os.MkdirAll(folder, 0700); err != nil {
		return err
	}
	name := filepath.Join(folder, fmt.Sprintf("%x.md", sha256.Sum256([]byte(body))))
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, err = f.WriteString(body)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			_ = os.Remove(name)
			return errors.Join(err, closeErr)
		}
	} else if existing, readErr := os.ReadFile(name); !errors.Is(err, os.ErrExist) || readErr != nil || string(existing) != body {
		return err
	}
	id := ""
	for _, src := range sources.Sources {
		if src.Path == folder {
			id = src.ID
			break
		}
	}
	if id == "" {
		var saved struct{ ID string }
		if err := b.request(ctx, "POST", "/knowledge/sources", map[string]any{"name": "网页调研", "path": folder, "directories": []string{"."}}, &saved); err != nil {
			return err
		}
		id = saved.ID
	}
	if id == "" {
		return errors.New("未获得知识来源编号")
	}
	var result any
	return b.request(ctx, "POST", "/knowledge/sources/"+url.PathEscape(id)+"/reindex", nil, &result)
}
