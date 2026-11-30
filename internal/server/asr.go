package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/nightgopher/easyagent/sdk/config"
)

// ASRHandler proxies audio files to SiliconFlow's speech-to-text API.
// This avoids exposing the API key to the frontend.
type ASRHandler struct {
	// current yields the live service settings, so a connection saved from the
	// settings page applies to the next recording without a core restart.
	current func() config.ModelServices
}

func NewASRHandler(current func() config.ModelServices) *ASRHandler {
	return &ASRHandler{current: current}
}

func (h *ASRHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /asr/transcribe", h.transcribe)
}

type asrResponse struct {
	Text string `json:"text"`
}

func (h *ASRHandler) transcribe(w http.ResponseWriter, r *http.Request) {
	svc := h.current()
	if svc.ASRAPIKey == "" || svc.ASRBaseURL == "" {
		writeError(w, http.StatusServiceUnavailable, "speech-to-text is not configured on this host")
		return
	}

	// Limit the complete request; ParseMultipartForm's argument alone is only
	// the in-memory threshold and would spill larger recordings to disk.
	r.Body = http.MaxBytesReader(w, r.Body, 25<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "audio upload exceeds 25 MiB")
			return
		}
		writeError(w, http.StatusBadRequest, "failed to parse audio upload: "+err.Error())
		return
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			slog.Warn("failed to remove temporary ASR upload", "error", err)
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "no 'file' field in upload")
		return
	}
	defer file.Close()

	// Build SiliconFlow multipart request using a byte buffer
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("model", svc.ASRModel)

	// Ensure filename has an extension (SiliconFlow may require it)
	filename := header.Filename
	if ext := filepath.Ext(filename); ext == "" {
		filename += extFromMIME(header.Header.Get("Content-Type"))
	}

	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create form file: "+err.Error())
		return
	}
	if _, err := io.Copy(part, file); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to copy audio data: "+err.Error())
		return
	}
	mw.Close()

	// Build upstream request
	baseURL := strings.TrimRight(svc.ASRBaseURL, "/")
	if !strings.HasSuffix(baseURL, "/v1") {
		baseURL += "/v1"
	}

	sfReq, err := http.NewRequestWithContext(r.Context(), "POST",
		baseURL+"/audio/transcriptions",
		&buf)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create upstream request")
		return
	}
	sfReq.Header.Set("Authorization", "Bearer "+svc.ASRAPIKey)
	sfReq.Header.Set("Content-Type", mw.FormDataContentType())

	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(sfReq)
	if err != nil {
		slog.Error("ASR upstream request failed", "error", err)
		writeError(w, http.StatusBadGateway, "speech-to-text service unreachable: "+err.Error())
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil || len(respBody) > 1<<20 {
		writeError(w, http.StatusBadGateway, "invalid speech-to-text service response")
		return
	}

	if resp.StatusCode != http.StatusOK {
		slog.Error("ASR upstream returned error", "status", resp.StatusCode)

		// Parse SiliconFlow error message
		var sfErr struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		errDetail := "speech-to-text service error"
		if json.Unmarshal(respBody, &sfErr) == nil {
			if sfErr.Message != "" {
				errDetail = sfErr.Message
			} else if sfErr.Error != "" {
				errDetail = sfErr.Error
			}
		}
		writeError(w, resp.StatusCode, errDetail)
		return
	}

	// SiliconFlow returns { "text": "..." } or { "data": { "text": "..." } }
	result := asrResponse{}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(respBody, &raw); err == nil {
		if dataRaw, ok := raw["data"]; ok {
			var inner asrResponse
			if json.Unmarshal(dataRaw, &inner) == nil && inner.Text != "" {
				result.Text = inner.Text
			}
		}
		if result.Text == "" {
			if textRaw, ok := raw["text"]; ok {
				var textStr string
				if json.Unmarshal(textRaw, &textStr) == nil {
					result.Text = textStr
				}
			}
		}
	}

	slog.Info("ASR result",
		"text_len", len(result.Text),
		"audio_mime", header.Header.Get("Content-Type"),
		"audio_size", header.Size)

	result.Text = strings.TrimSpace(result.Text)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

// extFromMIME guesses file extension from MIME type for multipart upload.
func extFromMIME(mime string) string {
	switch mime {
	case "audio/webm", "audio/webm;codecs=opus":
		return ".webm"
	case "audio/ogg", "audio/ogg;codecs=opus":
		return ".ogg"
	case "audio/wav", "audio/wave", "audio/x-wav":
		return ".wav"
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4":
		return ".m4a"
	case "audio/aac":
		return ".aac"
	case "audio/flac":
		return ".flac"
	default:
		return ".webm"
	}
}
