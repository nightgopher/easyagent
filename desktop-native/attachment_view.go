package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func (a *preview) imageThumbnail(key, name string, item messageImage, sid string) {
	l := a.Live
	operation := "image/" + key
	ui.Watch(live(func() bool {
		return l.Images[key] == nil && l.ResourceErrors[operation] == "" && !l.Loading[operation]
	}), func(load, _ bool) {
		if !load {
			return
		}
		type loaded struct {
			Bitmap ui.ImageSource
			Error  error
		}
		a.run(operation, func(ctx context.Context, b *backendClient) (any, error) {
			var data []byte
			var err error
			if item.DataURL != "" {
				_, encoded, ok := stringsCutDataURL(item.DataURL)
				if !ok || len(encoded) > 8<<20 {
					return loaded{Error: errors.New("图片数据无效")}, nil
				}
				data, err = base64.StdEncoding.DecodeString(encoded)
			} else if item.AttachmentID != "" && b != nil {
				target := item.SessionID
				if target == "" {
					target = sid
				}
				data, err = b.download(ctx, sessionPath(target)+"/attachments/"+pathSegment(item.AttachmentID)+"/raw")
			} else {
				err = errors.New("图片没有可用的数据")
			}
			var image ui.ImageSource
			if err == nil {
				image, err = decodeNativeImage(data, name)
			}
			return loaded{image, err}, nil
		}, func(v any) {
			result := v.(loaded)
			if result.Error != nil {
				l.ResourceErrors[operation] = result.Error.Error()
				return
			}
			l.Images[key] = result.Bitmap
		})
	})
	ui.Show(live(func() bool { return l.Images[key] != nil }), func() {
		ui.ButtonBase().Label("预览 " + name).Style(style.MinWidth(0)).OnClick(tap(func() {
			l.ImagePreview = l.Images[key]
			l.ImageTitle = name
			l.ImageZoom = 1
		})).Children(func() {
			width := live(func() float32 {
				w, h := nativeImageSize(l.Images[key])
				return w * min(float32(1), min(360/max(w, 1), 240/max(h, 1)))
			})
			height := live(func() float32 {
				w, h := nativeImageSize(l.Images[key])
				return h * min(float32(1), min(360/max(w, 1), 240/max(h, 1)))
			})
			ui.Image(live(func() ui.ImageSource { return l.Images[key] })).Fit(ui.Contain).Style(style.Width(width), style.Height(height))
		})
	}, func() {
		ui.Show(live(func() bool { return l.ResourceErrors[operation] != "" }), func() {
			ui.Row().Style(style.Gap(8)).Children(func() {
				a.note("图片无法读取")
				a.action("重试图片").OnClick(tap(func() { delete(l.ResourceErrors, operation); delete(l.Images, key) }))
			})
		}, func() { a.note("加载图片…") })
	})
}
func stringsCutDataURL(raw string) (string, string, bool) {
	for i, r := range raw {
		if r == ',' {
			return raw[:i], raw[i+1:], true
		}
	}
	return "", "", false
}
func (a *preview) attachmentChips(s *session) {
	ui.For(indexedItems(live(func() []map[string]any { return s.Attachments })), func(entry indexed[map[string]any]) int { return entry.Index }, func(entry indexed[map[string]any]) {
		index, att := entry.Index, entry.Item

		ui.Column().Key(fmt.Sprint(index)).Style(style.Gap(4)).Children(func() {
			ui.Row().Style(style.Gap(6)).Children(func() {
				icon("file")
				ui.Text(live(func() string { return str(att["name"]) })).Style(style.FontSize(11), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				a.note(live(func() string { return marketBytes(att["size"]) }))
				iconButton("x", live(func() string { return "移除附件：" + str(att["name"]) })).Disabled(live(func() bool { return s.Sending || a.Live.Loading["queue-add/"+s.RemoteID] })).Style(style.Width(22), style.Height(22)).OnClick(tap(func() { s.Attachments = append(s.Attachments[:index], s.Attachments[index+1:]...) }))
			})
			if mime := str(att["mime_type"]); len(mime) >= 6 && mime[:6] == "image/" {
				id := derived(func() string { return str(att["id"]) })
				key := derived(func() string { return a.Live.Config.ActiveHost + "/" + s.RemoteID + "/" + id.Peek() })
				a.imageThumbnail(key.Peek(), str(att["name"]), messageImage{AttachmentID: id.Peek(), SessionID: s.RemoteID}, s.RemoteID)
			}
		})

	})
}
func (a *preview) imageLightbox() {
	l := a.Live
	size := ui.Current().Size()
	ui.DialogFor(modalFor(&l.ImagePreview, func() bool { return true }), func(image ui.ImageSource, panel ui.Element) {
		panel.Style(style.MaxWidth(func() float32 { return max(280, size.Get().Width-40) }), style.MaxHeight(func() float32 { return max(200, size.Get().Height-40) }))
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Text(live(func() string { return l.ImageTitle })).Style(style.FontSize(14), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			flatButton("", "−").Label("缩小图片").OnClick(tap(func() { l.ImageZoom = max(.25, l.ImageZoom-.25) }))
			flatButton("", live(func() string { return fmt.Sprintf("%.0f%%", l.ImageZoom*100) })).OnClick(tap(func() { l.ImageZoom = 1 }))
			flatButton("", "+").Label("放大图片").OnClick(tap(func() { l.ImageZoom = min(4, l.ImageZoom+.25) }))
			iconButton("x", "关闭图片预览").OnClick(tap(func() { l.ImagePreview = nil }))
		})
		ui.ScrollView().Style(style.Width(func() float32 { return max(200, size.Get().Width-120) }), style.Height(func() float32 { return max(180, size.Get().Height-190) })).Children(func() {
			ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX)).Children(func() {
				w, h := nativeImageSize(image)
				scale := live(func() float32 {
					window := size.Get()
					return min(max(1, window.Width-160)/max(1, w), max(1, window.Height-230)/max(1, h)) * l.ImageZoom
				})
				ui.Image(func() ui.ImageSource { return image }).Style(style.Width(func() float32 { return w * scale() }), style.Height(func() float32 { return h * scale() }))
			})
		})
	})
}

// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
func (a *preview) pasteAttachments(clipboard ui.Clipboard, s *session) bool {
	data := clipboard.Data(transfer.FileList, transfer.URIList, transfer.PNG)
	if paths, err := data.Files(); err == nil && len(paths) > 0 {
		a.attachNativeFiles(s, paths)
		return true
	}
	if image, err := data.Read(transfer.PNG); err == nil && len(image) > 0 {
		a.attachClipboardImage(s, image)
		return true
	}
	return false
}
func (a *preview) attachClipboardImage(s *session, data []byte) {
	if a.rejectExternalInput(s) {
		return
	}
	if len(data) > 4<<20 {
		a.Live.Error = "单个附件必须为 1 字节至 4 MiB"
		return
	}
	if !a.Live.Connected || s.Archived || s.Sending || a.Live.Loading["queue-add/"+s.RemoteID] {
		a.Live.Error = "当前无法添加附件"
		return
	}
	if len(s.Attachments) >= 8 {
		a.Live.Error = "最多添加 8 个附件"
		return
	}
	if s.RemoteID == "" {
		workspace := s.Workspace
		if workspace == "" {
			workspace = a.Live.workspace()
		}
		a.createLiveSessionIn("", workspace, s.Application, func(created *session) { a.attachClipboardImage(created, data) })
		return
	}
	a.run("attachments/"+s.RemoteID, func(ctx context.Context, b *backendClient) (any, error) {
		var result map[string]any
		err := b.request(ctx, "POST", sessionPath(s.RemoteID)+"/attachments", map[string]any{"name": "clipboard.png", "data": base64.StdEncoding.EncodeToString(data)}, &result)
		return result, err
	}, func(v any) { s.Attachments = append(s.Attachments, v.(map[string]any)) })
}

func nativeImageSize(src ui.ImageSource) (float32, float32) {
	switch im := src.(type) {
	case *ui.Bitmap:
		w, h := im.Size()
		return float32(w), float32(h)
	case *ui.SVG:
		return im.Size()
	}
	return 1, 1
}
