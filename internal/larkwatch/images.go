package larkwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	maxImages           = 4
	maxImageBytes       = 4 << 20
	maxBatchBytes       = 8 << 20
	maxDownloadAttempts = 2
)

var (
	imageKeyPattern  = regexp.MustCompile(`^img_[A-Za-z0-9_-]{1,240}$`)
	messageIDPattern = regexp.MustCompile(`^om_[A-Za-z0-9_-]{1,240}$`)
)

func parseImageKey(raw json.RawMessage, rendered string) string {
	var key string
	rendered = strings.TrimSpace(rendered)
	if strings.HasPrefix(rendered, "[Image: ") && strings.HasSuffix(rendered, "]") {
		key = strings.TrimSuffix(strings.TrimPrefix(rendered, "[Image: "), "]")
	} else {
		if rendered != "" {
			raw = []byte(rendered)
		}
		var content struct {
			Key string `json:"image_key"`
		}
		if json.Unmarshal(raw, &content) == nil {
			key = content.Key
		}
	}
	if imageKeyPattern.MatchString(key) {
		return key
	}
	return ""
}

// A bounded, ordered work list for the outbox. No local path or image bytes survive a poll.
type pendingImage struct {
	MessageID    string `json:"message_id,omitempty"`
	Key          string `json:"image_key,omitempty"`
	Attempts     int    `json:"attempts,omitempty"`
	AttachmentID string `json:"attachment_id,omitempty"`
	Bytes        int    `json:"bytes,omitempty"`
}

func selectedImages(selected []sighting) ([]pendingImage, int) {
	var out []pendingImage
	count := 0
	for _, s := range selected {
		for _, m := range s.msgs {
			if m.MsgType != "image" {
				continue
			}
			count++
			if count <= maxImages {
				ref := pendingImage{}
				if messageIDPattern.MatchString(m.ID) && imageKeyPattern.MatchString(m.ImageKey) {
					ref.MessageID, ref.Key = m.ID, m.ImageKey
				}
				out = append(out, ref)
			}
		}
	}
	return out, count
}

// Exclude the whole typed message, not just its binary, from the observer's copy.
func withoutImages(selected []sighting) []sighting {
	var out []sighting
	for _, s := range selected {
		clean := sighting{chat: s.chat}
		for _, m := range s.msgs {
			if m.MsgType != "image" {
				clean.msgs = append(clean.msgs, m)
			}
		}
		if len(clean.msgs) > 0 {
			out = append(out, clean)
		}
	}
	return out
}

// downloadImage ignores CLI-provided paths. Empty data without an error means the
// resource was read but cannot be used (format/size); command failures get a bounded retry.
func (l *Lark) downloadImage(ctx context.Context, ref pendingImage, limit int) (data []byte, ext string, err error) {
	if !messageIDPattern.MatchString(ref.MessageID) || !imageKeyPattern.MatchString(ref.Key) || limit <= 0 {
		return nil, "", nil
	}
	dir, err := os.MkdirTemp("", "easyagent-watch-image-*")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	const name = "resource.bin"
	out, err := l.runner.OutputInDir(ctx, dir, "im", "+messages-resources-download", "--message-id", ref.MessageID, "--file-key", ref.Key, "--type", "image", "--as", "user", "--output", name)
	if err != nil {
		return nil, "", err
	}
	if _, err = decodeEnvelope(out); err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, name)
	st, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > int64(limit) {
		return nil, "", nil
	}
	f, err := os.OpenInRoot(dir, name)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, int64(limit+1)))
	if err != nil {
		return nil, "", err
	}
	if len(data) > limit {
		return nil, "", nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width) > 32*1024*1024/int64(cfg.Height) {
		return nil, "", nil
	}
	switch format {
	case "png", "gif", "jpeg":
		return data, format, nil
	}
	return nil, "", nil
}

// checkpointImages ensures a relay is never attempted with unpersisted IDs or
// other payload changes. A disk failure retries the same in-memory snapshot first.
func (w *Watch) checkpointImages() deliveryError {
	w.pendingSaved = false
	if w.saveState(w.state) != nil {
		return errState
	}
	w.pendingSaved = true
	return ""
}

func (w *Watch) prepareImages(ctx context.Context, p *pendingBatch) deliveryError {
	if p.Request.ImageCount == 0 {
		if len(p.Images) > 0 {
			return errState
		}
		return ""
	} // Pure text / pre-image-protocol outbox.
	if len(p.Images) == 0 {
		return ""
	} // Frozen: replay on the image-only endpoint without a busy-session preflight.
	supported, reason := w.inject.imageInputs(ctx, p.Request.SessionID)
	if reason != "" {
		return reason
	}
	used := 0
	for n := range p.Images {
		ref := &p.Images[n]
		if !supported {
			ref.AttachmentID = ""
			ref.Bytes = 0
		}
		used += ref.Bytes
	}
	for n := range p.Images {
		ref := &p.Images[n]
		if ref.Key == "" {
			continue
		}
		if supported && used < maxBatchBytes {
			data, ext, err := w.lark.downloadImage(ctx, *ref, min(maxImageBytes, maxBatchBytes-used))
			if ctx.Err() != nil {
				return errRelayFailed
			}
			if err != nil {
				ref.Attempts++
				if ref.Attempts < maxDownloadAttempts {
					if reason := w.checkpointImages(); reason != "" {
						return reason
					}
					return errRelayFailed
				}
			}
			if len(data) > 0 {
				// The CLI login can change while downloading. Do not expose those bytes to the core.
				self, err := w.lark.SelfOpenID(ctx)
				if err != nil {
					return errRelayFailed
				}
				if self != p.SelfID {
					return errTargetChanged
				}
				id, reason := w.inject.uploadImage(ctx, p.Request.SessionID, fmt.Sprintf("watch-image-%d.%s", n+1, ext), data)
				if reason != "" {
					return reason
				}
				if id != "" {
					ref.AttachmentID = id
					ref.Bytes = len(data)
					used += len(data)
				}
			}
		}
		ref.Key, ref.MessageID = "", ""
		if reason := w.checkpointImages(); reason != "" {
			return reason
		}
	}
	var b strings.Builder
	b.WriteString(imageMappingHeader)
	for n, ref := range p.Images {
		if ref.AttachmentID != "" {
			p.Request.AttachmentIDs = append(p.Request.AttachmentIDs, ref.AttachmentID)
			fmt.Fprintf(&b, "\n图片 %d：附件 %d。", n+1, len(p.Request.AttachmentIDs))
		} else {
			fmt.Fprintf(&b, "\n图片 %d：未能查看内容。", n+1)
		}
	}
	if p.Request.ImageCount > len(p.Images) {
		fmt.Fprintf(&b, "\n图片 %d 至 %d：未能查看内容。", len(p.Images)+1, p.Request.ImageCount)
	}
	b.WriteString(unseenGuidance)
	p.Request.Prompt += b.String()
	p.Images = nil
	return w.checkpointImages()
}

const imageMappingHeader = "\n图片对应关系（按消息中的编号）："
const unseenGuidance = "\n仅根据实际可见的附件判断；不能查看的图片只报告收到但未能查看，不要猜测图意、代为回复或断言无需回复。"

func dropImageInputs(req *RelayRequest) bool {
	n := strings.LastIndex(req.Prompt, imageMappingHeader)
	if n < 0 {
		return false
	}
	req.Prompt = req.Prompt[:n] + imageMappingHeader + "本批所有图片均未能查看内容。" + unseenGuidance
	req.AttachmentIDs = nil
	return true
}
