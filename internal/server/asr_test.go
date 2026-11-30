package server

import (
	"bytes"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/nightgopher/easyagent/sdk/config"
)

// fixedServices is a settings source that never changes, for tests that only
// care about the request itself.
func fixedServices(svc config.ModelServices) func() config.ModelServices {
	return func() config.ModelServices { return svc }
}

// A connection saved from the settings page must reach the next recording
// without a core restart; the handler used to keep a boot-time snapshot.
func TestASRFollowsSavedConnection(t *testing.T) {
	var mu sync.Mutex
	current := config.ModelServices{ASRAPIKey: "old", ASRBaseURL: "http://old.test", ASRModel: "old"}
	handler := NewASRHandler(func() config.ModelServices { mu.Lock(); defer mu.Unlock(); return current })

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "voice.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("audio"))
	_ = form.Close()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1024)
		_, _ = io.WriteString(w, `{"text":"`+r.Header.Get("Authorization")+`@`+r.FormValue("model")+`"}`)
	}))
	defer upstream.Close()

	mu.Lock()
	current = config.ModelServices{ASRAPIKey: "new", ASRBaseURL: upstream.URL, ASRModel: "new-model"}
	mu.Unlock()
	req := httptest.NewRequest("POST", "/asr/transcribe", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	handler.transcribe(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Bearer new@new-model") {
		t.Fatalf("stale settings: %d %s", w.Code, w.Body.String())
	}
}

func TestASRDoesNotForwardCredentialsOnRedirect(t *testing.T) {
	received := false
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { received = true }))
	defer destination.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer upstream.Close()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", "voice.wav")
	_, _ = part.Write([]byte("audio"))
	_ = form.Close()
	req := httptest.NewRequest("POST", "/asr/transcribe", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	NewASRHandler(fixedServices(config.ModelServices{ASRAPIKey: "secret", ASRBaseURL: upstream.URL})).transcribe(w, req)
	if received {
		t.Fatal("redirect forwarded ASR request")
	}
}

func TestASRRejectsIncompleteConnection(t *testing.T) {
	for _, svc := range []config.ModelServices{{ASRAPIKey: "secret"}, {ASRBaseURL: "https://asr.test"}} {
		w := httptest.NewRecorder()
		NewASRHandler(fixedServices(svc)).transcribe(w, httptest.NewRequest("POST", "/asr/transcribe", nil))
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d", w.Code)
		}
	}
}

func TestASRGatewayEndpoint(t *testing.T) {
	for _, base := range []string{"", "/v1", "/v1/", "/gateway/v1"} {
		t.Run(base, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := "/v1/audio/transcriptions"
				if base == "/gateway/v1" {
					want = "/gateway/v1/audio/transcriptions"
				}
				if r.URL.Path != want || r.Header.Get("Authorization") != "Bearer qa-only" {
					t.Error("wrong endpoint/credential", r.URL.Path)
				}
				if err := r.ParseMultipartForm(1024); err != nil {
					t.Error(err)
				}
				defer func() { _ = r.MultipartForm.RemoveAll() }()
				if r.FormValue("model") != "qa-asr" {
					t.Error("lost model")
				}
				_, _ = io.WriteString(w, `{"text":"recognized"}`)
			}))
			defer upstream.Close()
			var b bytes.Buffer
			m := multipart.NewWriter(&b)
			part, _ := m.CreateFormFile("file", "qa.webm")
			if _, err := part.Write([]byte("test audio")); err != nil {
				t.Fatal(err)
			}
			m.Close()
			r := httptest.NewRequest("POST", "/asr/transcribe", &b)
			r.Header.Set("Content-Type", m.FormDataContentType())
			w := httptest.NewRecorder()
			NewASRHandler(fixedServices(config.ModelServices{ASRAPIKey: "qa-only", ASRBaseURL: upstream.URL + base, ASRModel: "qa-asr"})).transcribe(w, r)
			if w.Code != 200 || w.Body.String() != "{\"text\":\"recognized\"}\n" {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestASRDoesNotLogTranscriptOrUpstreamBody(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"text":"private spoken words","message":"private spoken words"}`)
		}))
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", "voice.wav")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("audio"))
		_ = form.Close()
		req := httptest.NewRequest("POST", "/asr/transcribe", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		NewASRHandler(fixedServices(config.ModelServices{ASRAPIKey: "qa-only", ASRBaseURL: upstream.URL})).transcribe(response, req)
		upstream.Close()
		if response.Code != status {
			t.Fatalf("status = %d, want %d", response.Code, status)
		}
	}
	if strings.Contains(logs.String(), "private spoken words") {
		t.Fatal("ASR logged sensitive speech or upstream response")
	}
}

func TestASRRejectsOversizedUpload(t *testing.T) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "voice.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(bytes.Repeat([]byte{'a'}, 25<<20))
	_ = form.Close()
	req := httptest.NewRequest("POST", "/asr/transcribe", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	NewASRHandler(fixedServices(config.ModelServices{ASRAPIKey: "qa-only", ASRBaseURL: "https://asr.test"})).transcribe(response, req)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload: got %d", response.Code)
	}
}

func TestASRCleansMultipartTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"text":"ok"}`)
	}))
	defer upstream.Close()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "voice.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(bytes.Repeat([]byte{'a'}, 9<<20))
	_ = form.Close()
	req := httptest.NewRequest("POST", "/asr/transcribe", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	NewASRHandler(fixedServices(config.ModelServices{ASRAPIKey: "qa-only", ASRBaseURL: upstream.URL})).transcribe(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary uploads remain: %v %v", files, err)
	}
}
