package larkwatch

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testAttachmentID = "att_123456789abcdef0123456789abcdef0"

func pngFixture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	return b.Bytes()
}
func imageMsg(id string, pos int, content string) string {
	return strings.Replace(msgJSON(id, pos, fmt.Sprintf("%02d:00", pos), "ou_peer", "sender-"+id, content), `"msg_type":"text"`, `"msg_type":"image"`, 1)
}
func imageWatch(t *testing.T, server *httptest.Server, source *fakeLark, state string) *Watch {
	t.Helper()
	w, e := New(Config{CoreURL: server.URL, APIKey: "key", SessionID: testSession}, source, &Injector{BaseURL: server.URL, APIKey: "key"}, state, nil)
	require.NoError(t, e)
	require.NoError(t, w.init(context.Background()))
	return w
}
func checkDownload(t *testing.T, dir string, args []string, msg, key string) {
	t.Helper()
	require.Equal(t, []string{"im", "+messages-resources-download", "--message-id", msg, "--file-key", key, "--type", "image", "--as", "user", "--output", "resource.bin"}, args)
	st, e := os.Stat(dir)
	require.NoError(t, e)
	require.Equal(t, os.FileMode(0700), st.Mode().Perm())
	entries, e := os.ReadDir(dir)
	require.NoError(t, e)
	require.Empty(t, entries)
}
func writeDownload(t *testing.T, dir string, data []byte) ([]byte, error) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "resource.bin"), data, 0600))
	return []byte(`{"ok":true,"data":{"saved_path":"/untrusted/other"}}`), nil
}

func TestSelectedImageDeliveryRecoveryAndExplicitDowngrade(t *testing.T) {
	ctx := context.Background()
	pngData := pngFixture(t)
	var dirs []string
	var keys []string
	// Selected: good rendered key, missing resource in raw JSON, ordinary text.
	// The older image, the self image and the deleted image must never be requested.
	source := standardLark(strings.Join([]string{
		strings.Replace(imageMsg("om_deleted", 10, "[Image: img_deleted]"), `"deleted":false`, `"deleted":true`, 1),
		strings.Replace(imageMsg("om_self", 9, "[Image: img_self]"), "ou_peer", testSelfID, 1),
		msgJSON("om_text", 8, "08:00", "ou_peer", "text sender", "[Image: img_text]"),
		strings.Replace(imageMsg("om_bad", 7, "X"), `"content":"X"`, `"content":{"image_key":"img_bad"}`, 1),
		imageMsg("om_good", 6, "[Image: img_good]"), imageMsg("om_trimmed", 5, "[Image: img_trimmed]")}, ","), 10)
	source.download = func(_ context.Context, dir string, args []string) ([]byte, error) {
		key := args[5]
		keys = append(keys, key)
		dirs = append(dirs, dir)
		switch key {
		case "img_good":
			checkDownload(t, dir, args, "om_good", key)
			return writeDownload(t, dir, pngData)
		case "img_bad":
			checkDownload(t, dir, args, "om_bad", key)
			return nil, errors.New("private upstream error")
		}
		t.Fatal("unselected download", key)
		return nil, nil
	}
	var relays []RelayRequest
	uploads, probes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer key", r.Header.Get("Authorization"))
		switch r.Method + " " + r.URL.Path {
		case "GET /feishu/relay/capabilities":
			probes++
			assert.Equal(t, testSession, r.URL.Query().Get("session_id"))
			fmt.Fprint(w, `{"image_inputs":true}`)
		case "POST /sessions/" + testSession + "/attachments":
			uploads++
			var u struct {
				Name string
				Data []byte
			}
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&u))
			assert.Equal(t, "watch-image-1.png", u.Name)
			assert.Equal(t, pngData, u.Data)
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"id":%q,"path":"/should/not/persist"}`, testAttachmentID)
		case "POST /feishu/relay/images":
			var req RelayRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			relays = append(relays, req)
			switch len(relays) {
			case 1:
				w.WriteHeader(409)
				fmt.Fprint(w, `{"code":"not_admitted"}`)
			case 2:
				w.WriteHeader(409)
				fmt.Fprint(w, `{"code":"image_inputs_unavailable"}`)
			default:
				fmt.Fprint(w, `{"status":"accepted"}`)
			}
		default:
			t.Errorf("unexpected HTTP %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	w := imageWatch(t, server, source, path)
	w.cfg.MaxPerWake = 3
	rewind(w, testPeerChat, 4)
	require.ErrorIs(t, w.poll(ctx, ctx), errRelayFailed)
	require.Len(t, w.pendingObservation, 1)
	require.Len(t, w.pendingObservation[0].msgs, 1)
	require.Equal(t, "om_text", w.pendingObservation[0].msgs[0].ID)
	inspect := func() {
		for _, d := range dirs {
			_, err := os.Stat(d)
			require.ErrorIs(t, err, os.ErrNotExist)
		}
		raw, e := os.ReadFile(path)
		require.NoError(t, e)
		for _, secret := range append([]string{base64.StdEncoding.EncodeToString(pngData), "/should/not/persist", "/untrusted", "img_good", "img_trimmed", "private upstream error"}, dirs...) {
			require.NotContains(t, string(raw), secret)
		}
	}
	inspect()
	p, e := LoadState(path)
	require.NoError(t, e)
	require.Equal(t, testAttachmentID, p.Pending.Images[0].AttachmentID)
	require.Equal(t, "img_bad", p.Pending.Images[1].Key)
	id := p.Pending.Request.RequestID
	require.Equal(t, int64(4), p.Position(testPeerChat))
	require.Empty(t, relays)
	w = imageWatch(t, server, source, path)
	require.ErrorIs(t, w.Poll(ctx), errNotAdmitted)
	require.Len(t, relays, 1)
	first := relays[0]
	require.Equal(t, []string{testAttachmentID}, first.AttachmentIDs)
	require.Equal(t, id, first.RequestID)
	require.Equal(t, 2, first.ImageCount)
	require.False(t, first.ImageOnly)
	for _, needle := range []string{"sender-om_good", "sender-om_bad", "[图片 1]", "[图片 2]", "图片 1：附件 1", "图片 2：未能查看内容", "[Image: img_text]"} {
		require.Contains(t, first.Prompt, needle)
	}
	require.NotContains(t, first.Prompt, "img_good")
	require.NotContains(t, first.Preview, "img_bad")
	inspect()
	w = imageWatch(t, server, source, path)
	require.ErrorIs(t, w.Poll(ctx), errNotAdmitted)
	require.Equal(t, first, relays[1])
	w = imageWatch(t, server, source, path)
	require.NoError(t, w.Poll(ctx))
	last := relays[2]
	require.Empty(t, last.AttachmentIDs)
	require.Equal(t, id, last.RequestID)
	require.Equal(t, first.ImageCount, last.ImageCount)
	require.Equal(t, first.ImageOnly, last.ImageOnly)
	require.NotContains(t, last.Prompt, "附件 1")
	require.Contains(t, last.Prompt, "所有图片均未能查看")
	require.Equal(t, 1, uploads)
	require.Equal(t, 2, probes)
	require.Equal(t, []string{"img_good", "img_bad", "img_bad"}, keys)
	require.Equal(t, int64(10), w.state.Position(testPeerChat))
	inspect()
}

func TestImageCapabilitiesGatePrivacyAndRetry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		code   int
		body   string
		reason deliveryError
	}{{"false", 200, `{"image_inputs":false}`, ""}, {"old", 404, "missing", errUnsupportedCore}, {"old-method", 405, "", errUnsupportedCore}, {"busy", 409, `{"code":"not_admitted"}`, errNotAdmitted}, {"unpaired", 503, "", ErrRelayUnavailable}, {"bad", 200, `{}`, errUnsupportedCore}, {"html", 200, "<html>旧核心</html>", errUnsupportedCore}, {"unauthorized", 401, "", errRelayFailed}} {
		t.Run(tc.name, func(t *testing.T) {
			var relays int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/feishu/relay/capabilities":
					w.WriteHeader(tc.code)
					fmt.Fprint(w, tc.body)
				case "/feishu/relay/images":
					var req RelayRequest
					assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
					assert.True(t, req.ImageOnly)
					assert.Equal(t, 1, req.ImageCount)
					assert.Empty(t, req.AttachmentIDs)
					assert.Contains(t, req.Prompt, "未能查看内容")
					assert.NotContains(t, req.Prompt, "img_x")
					relays++
					fmt.Fprint(w, `{"status":"accepted"}`)
				default:
					t.Errorf("unexpected upload or triage: %s", r.URL.Path)
				}
			}))
			defer server.Close()
			source := standardLark(imageMsg("om_x", 2, `{"image_key":"img_x"}`), 2)
			w := imageWatch(t, server, source, "")
			rewind(w, testPeerChat, 1)
			e := w.poll(context.Background(), context.Background())
			w.waitObservation()
			if tc.reason == "" {
				require.NoError(t, e)
				require.Equal(t, 1, relays)
			} else {
				require.ErrorIs(t, e, tc.reason)
				require.Zero(t, relays)
				require.NotNil(t, w.state.Pending)
				require.Equal(t, int64(1), w.state.Position(testPeerChat))
			}
		})
	}
}

func TestImageRequestsRefuseRedirects(t *testing.T) {
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("redirect disclosed private request") }))
	defer receiver.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, receiver.URL, http.StatusTemporaryRedirect) }))
	defer server.Close()
	i := Injector{BaseURL: server.URL, APIKey: "key"}
	ok, e := i.imageInputs(context.Background(), testSession)
	require.False(t, ok)
	require.Equal(t, errRelayFailed, e)
	id, e := i.uploadImage(context.Background(), testSession, "test.png", []byte("private"))
	require.Empty(t, id)
	require.Equal(t, errRelayFailed, e)
}

func TestDownloadedImageRejectsInvalidFilesAndLimits(t *testing.T) {
	pngData := pngFixture(t)
	for _, tc := range []string{"valid", "too-large", "remaining-budget", "not-image", "symlink", "oversize-dimensions"} {
		t.Run(tc, func(t *testing.T) {
			var usedDir string
			source := &fakeLark{download: func(_ context.Context, dir string, args []string) ([]byte, error) {
				usedDir = dir
				switch tc {
				case "symlink":
					target := filepath.Join(t.TempDir(), "external")
					require.NoError(t, os.WriteFile(target, pngData, 0600))
					require.NoError(t, os.Symlink(target, filepath.Join(dir, "resource.bin")))
				case "too-large":
					f, e := os.Create(filepath.Join(dir, "resource.bin"))
					require.NoError(t, e)
					require.NoError(t, f.Truncate(maxImageBytes+1))
					require.NoError(t, f.Close())
				case "not-image":
					return writeDownload(t, dir, []byte("unknown"))
				case "oversize-dimensions":
					return writeDownload(t, dir, []byte("GIF89a\xff\xff\xff\xff\x00\x00\x00"))
				default:
					return writeDownload(t, dir, pngData)
				}
				return []byte(`{"ok":true}`), nil
			}}
			limit := maxImageBytes
			if tc == "remaining-budget" {
				limit = len(pngData) - 1
			}
			data, ext, e := NewLark(source).downloadImage(context.Background(), pendingImage{MessageID: "om_a", Key: "img_a"}, limit)
			require.NoError(t, e)
			if tc == "valid" {
				require.Equal(t, pngData, data)
				require.Equal(t, "png", ext)
			} else {
				require.Empty(t, data)
				require.Empty(t, ext)
			}
			_, e = os.Stat(usedDir)
			require.ErrorIs(t, e, os.ErrNotExist)
		})
	}
}

func TestImageCountAndBudget(t *testing.T) {
	var msgs []Message
	for i := 0; i < 6; i++ {
		msgs = append(msgs, Message{ID: fmt.Sprintf("om_%d", i), MsgType: "image", ImageKey: fmt.Sprintf("img_%d", i)})
	}
	images, count := selectedImages([]sighting{{msgs: msgs}})
	require.Len(t, images, maxImages)
	require.Equal(t, 6, count)
	data := make([]byte, maxImageBytes)
	copy(data, pngFixture(t))
	var downloads, uploads int
	source := standardLark("", 0)
	source.download = func(_ context.Context, dir string, _ []string) ([]byte, error) {
		downloads++
		return writeDownload(t, dir, data)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"image_inputs":true}`)
			return
		}
		uploads++
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(201)
		fmt.Fprintf(w, `{"id":"att_%032x"}`, uploads)
	}))
	defer server.Close()
	watch, e := New(Config{CoreURL: server.URL, SessionID: testSession}, source, &Injector{BaseURL: server.URL, APIKey: "key"}, "", nil)
	require.NoError(t, e)
	p := &pendingBatch{Images: images, SelfID: testSelfID, Request: RelayRequest{ImageCount: count, SessionID: testSession}}
	require.Empty(t, watch.prepareImages(context.Background(), p))
	require.Equal(t, 2, downloads)
	require.Equal(t, 2, uploads)
	require.Contains(t, p.Request.Prompt, "图片 3：未能查看")
	require.Contains(t, p.Request.Prompt, "图片 5 至 6：未能查看")
}

func TestImageMissingKeyAndFrozenLegacyCore(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		w.WriteHeader(404)
	}))
	defer srv.Close()
	w := imageWatch(t, srv, standardLark(imageMsg("om_no_key", 2, "not an image key"), 2), "")
	rewind(w, testPeerChat, 1)
	ctx := context.Background()
	w.inject.APIKey = ""
	require.ErrorIs(t, w.Poll(ctx), errUnsupportedCore)
	require.Empty(t, seen)
	w.inject.APIKey = "key"
	require.ErrorIs(t, w.Poll(ctx), errUnsupportedCore)
	require.Equal(t, []string{"GET /feishu/relay/capabilities"}, seen)
	p := w.state.Pending
	require.Len(t, p.Images, 1)
	require.Empty(t, p.Images[0].Key)
	// A dedicated endpoint fails closed even after a downgrade between retries.
	p.Images = nil
	w.inject.APIKey = ""
	require.ErrorIs(t, w.Poll(ctx), errUnsupportedCore)
	require.Len(t, seen, 1)
	w.inject.APIKey = "key"
	require.ErrorIs(t, w.Poll(ctx), errUnsupportedCore)
	require.Equal(t, []string{"GET /feishu/relay/capabilities", "POST /feishu/relay/images"}, seen)
	require.NotNil(t, w.state.Pending)
}

func TestImageDownloadLoginSwitchBeforeUpload(t *testing.T) {
	var probes int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feishu/relay/capabilities" {
			t.Errorf("bytes or relay sent after login switch: %s", r.URL.Path)
			return
		}
		probes++
		fmt.Fprint(w, `{"image_inputs":true}`)
	}))
	defer srv.Close()
	source := standardLark(imageMsg("om_x", 2, `{"image_key":"img_x"}`), 2)
	source.download = func(_ context.Context, dir string, args []string) ([]byte, error) {
		checkDownload(t, dir, args, "om_x", "img_x")
		source.handler = func(args []string) (string, error) {
			require.Equal(t, "contact", args[0])
			return `{"ok":true,"data":{"user":{"open_id":"other"}}}`, nil
		}
		return writeDownload(t, dir, pngFixture(t))
	}
	w := imageWatch(t, srv, source, "")
	rewind(w, testPeerChat, 1)
	require.ErrorIs(t, w.Poll(context.Background()), errTargetChanged)
	require.NotNil(t, w.state.Pending)
	require.Equal(t, int64(1), w.state.Position(testPeerChat))
	require.ErrorIs(t, w.Poll(context.Background()), errTargetChanged)
	require.Equal(t, 1, probes)
}
