package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
)

// File badges share the extension mapping of the original desktop UI.
var nativeFileBadges = map[string]string{
	"go":            "🐹",
	"rs":            "🦀",
	"ts":            "📘",
	"tsx":           "📘",
	"js":            "📙",
	"mjs":           "📙",
	"cjs":           "📙",
	"jsx":           "📙",
	"py":            "🐍",
	"java":          "☕",
	"kt":            "☕",
	"kts":           "☕",
	"rb":            "💎",
	"php":           "🐘",
	"swift":         "🍎",
	"c":             "🔵",
	"h":             "🔵",
	"cpp":           "🔵",
	"cc":            "🔵",
	"cxx":           "🔵",
	"hpp":           "🔵",
	"cs":            "🟣",
	"lua":           "🌙",
	"r":             "📊",
	"scala":         "🔴",
	"clj":           "🟢",
	"ex":            "💧",
	"exs":           "💧",
	"erl":           "abra",
	"json":          "🔧",
	"jsonc":         "🔧",
	"yml":           "⚙️",
	"yaml":          "⚙️",
	"toml":          "⚙️",
	"ini":           "⚙️",
	"conf":          "⚙️",
	"env":           "🔐",
	"lock":          "🔒",
	"html":          "🌐",
	"htm":           "🌐",
	"css":           "🎨",
	"scss":          "🎨",
	"less":          "🎨",
	"vue":           "💚",
	"svelte":        "🔥",
	"md":            "📝",
	"markdown":      "📝",
	"txt":           "📄",
	"pdf":           "📕",
	"png":           "🖼️",
	"jpg":           "🖼️",
	"jpeg":          "🖼️",
	"gif":           "🖼️",
	"webp":          "🖼️",
	"bmp":           "🖼️",
	"svg":           "🖼️",
	"ico":           "🖼️",
	"mp3":           "🎵",
	"wav":           "🎵",
	"flac":          "🎵",
	"ogg":           "🎵",
	"m4a":           "🎵",
	"mp4":           "🎬",
	"webm":          "🎬",
	"sql":           "🗄️",
	"graphql":       "⟡",
	"gql":           "⟡",
	"proto":         "🔧",
	"dockerfile":    "🐳",
	"sh":            "💲",
	"bash":          "💲",
	"zsh":           "💲",
	"fish":          "💲",
	"ps1":           "💲",
	"gitignore":     "🚫",
	"gitattributes": "🚫",
	"gitmodules":    "🚫",
	"makefile":      "🔨",
}

func fileBadge(name string) {
	base := derived(func() string { return strings.ToLower(portableBase(name)) })
	ext := derived(func() string {
		ext := base.Peek()
		if at := strings.LastIndex(base.Peek(), "."); at >= 0 {
			ext = base.Peek()[at+1:]
		}
		return ext
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if symbol := nativeFileBadges[ext.Peek()]; symbol != "" {
		ui.Text(symbol).Style(s.FontSize(13), s.Width(16))
	} else {
		icon("file")
	}
}
func fileButton(label string) ui.Element {
	e := ui.ButtonBase().Label(label).Style(s.Gap(6), s.Padding(5, 7), s.Radius(6), s.TextColor(s.Palette.TextMuted), s.FontSize(12)).Style(s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))

	e.Children(func() { fileBadge(label); ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0)) })
	return e
}
