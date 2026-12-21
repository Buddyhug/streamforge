package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadAtMostRejectsOversizedPayload(t *testing.T) {
	if _, err := readAtMost(strings.NewReader("123456"), 5); !isPayloadTooLarge(err) {
		t.Fatalf("expected oversized payload error, got %v", err)
	}

	got, err := readAtMost(strings.NewReader("12345"), 5)
	if err != nil {
		t.Fatalf("expected payload at limit to succeed, got %v", err)
	}
	if string(got) != "12345" {
		t.Fatalf("unexpected payload %q", got)
	}
}

func TestDecodeJSONWithLimitRejectsTrailingData(t *testing.T) {
	var dst struct {
		Name string `json:"name"`
	}
	payload := `{"name":"ok"}` + strings.Repeat(" ", 32)
	if err := decodeJSONWithLimit(strings.NewReader(payload), &dst, 16); !isPayloadTooLarge(err) {
		t.Fatalf("expected oversized JSON error after valid first value, got %v", err)
	}

	if err := decodeJSONWithLimit(strings.NewReader(`{"name":"ok"}`), &dst, 16); err != nil {
		t.Fatalf("expected valid JSON at limit to succeed, got %v", err)
	}
	if dst.Name != "ok" {
		t.Fatalf("unexpected decoded name %q", dst.Name)
	}
}

func TestDecodeJSONWithLimitRejectsMultipleValues(t *testing.T) {
	var dst map[string]string
	if err := decodeJSONWithLimit(strings.NewReader(`{"name":"one"}{"name":"two"}`), &dst, 128); err == nil {
		t.Fatal("expected multiple JSON values to be rejected")
	}
}

func TestLimitRequestBodyReturnsMaxBytesError(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("123456"))
	limitRequestBody(rec, req, 5)
	if _, err := io.ReadAll(req.Body); !isPayloadTooLarge(err) {
		t.Fatalf("expected MaxBytesError, got %v", err)
	}
}

func TestUploadLogoRejectsFileBeyondFileLimit(t *testing.T) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "oversized.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = io.Copy(file, strings.NewReader(strings.Repeat("x", int(maxLogoBytes)+1)))
	if err := form.Close(); err != nil {
		t.Fatalf("form.Close: %v", err)
	}

	srv := &Server{logosDir: t.TempDir()}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/logos/upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.handleUploadLogo(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
	var envelope errorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if envelope.Error.Code != "file_too_large" {
		t.Fatalf("expected file_too_large, got %q", envelope.Error.Code)
	}
}
