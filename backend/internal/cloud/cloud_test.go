package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/streamforge/backend/internal/config"
)

func TestDropboxUploadAndStaticLink(t *testing.T) {
	var uploadPath string
	var uploadMode string
	var receivedBody string

	contentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2/files/upload" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		arg := r.Header.Get("Dropbox-API-Arg")
		if strings.Contains(arg, `"mode":"overwrite"`) {
			uploadMode = "overwrite"
		}
		if strings.Contains(arg, `"/IPTV/playlist.m3u8"`) {
			uploadPath = "/IPTV/playlist.m3u8"
		}
		buf := make([]byte, 1024)
		n, _ := r.Body.Read(buf)
		receivedBody = string(buf[:n])
		_, _ = w.Write([]byte(`{"id":"id:dbx123"}`))
	}))
	defer contentSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/token":
			_, _ = w.Write([]byte(`{"access_token":"fresh-dbx-token","expires_in":14400}`))
		case "/2/sharing/create_shared_link_with_settings":
			// Simulate already existing shared link to test fallback to list_shared_links.
			w.WriteHeader(http.StatusConflict)
		case "/2/sharing/list_shared_links":
			_, _ = w.Write([]byte(`{"links":[{"url":"https://www.dropbox.com/s/abc123/playlist.m3u8?dl=0"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	svc := NewService(nil, nil, nil, &config.Config{
		DropboxClientID:     "cid",
		DropboxClientSecret: "csec",
	})
	svc.DropboxAPIBaseURL = apiSrv.URL
	svc.DropboxContentBaseURL = contentSrv.URL
	svc.SetHTTPClientForTests(apiSrv.Client())

	// Test refresh token flow.
	toks, err := svc.RefreshToken(context.Background(), "dropbox", "ref-123")
	if err != nil || toks.AccessToken != "fresh-dbx-token" {
		t.Fatalf("RefreshToken failed: toks=%+v err=%v", toks, err)
	}

	tmp, _ := os.CreateTemp("", "dbx-test-*.m3u8")
	_, _ = tmp.WriteString("#EXTM3U\n")
	_ = tmp.Close()
	defer os.Remove(tmp.Name())

	res, err := svc.UploadDropbox(context.Background(), toks.AccessToken, "/IPTV", "playlist.m3u8", tmp.Name())
	if err != nil {
		t.Fatalf("UploadDropbox failed: %v", err)
	}
	if uploadMode != "overwrite" || uploadPath != "/IPTV/playlist.m3u8" || receivedBody != "#EXTM3U\n" {
		t.Fatalf("unexpected dropbox upload: mode=%s path=%s body=%q", uploadMode, uploadPath, receivedBody)
	}
	if !strings.Contains(res.PublicURL, "dl=1") {
		t.Fatalf("expected direct download link with dl=1, got %q", res.PublicURL)
	}
}

func TestGoogleDriveCreateAndPatchInPlace(t *testing.T) {
	var createdCount, patchedCount, permCount int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"fresh-goog-token","expires_in":3600}`))
		case r.Method == http.MethodPost && r.URL.Path == "/upload/files":
			createdCount++
			_, _ = w.Write([]byte(`{"id":"gdrive-file-999"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/drive/files/gdrive-file-999/permissions":
			permCount++
			_, _ = w.Write([]byte(`{"id":"anyone"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/upload/files/gdrive-file-999":
			patchedCount++
			_, _ = w.Write([]byte(`{"id":"gdrive-file-999"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := NewService(nil, nil, nil, &config.Config{
		GoogleClientID:     "gid",
		GoogleClientSecret: "gsec",
	})
	svc.GoogleTokenURL = srv.URL + "/token"
	svc.GoogleAPIBaseURL = srv.URL + "/drive"
	svc.GoogleUploadBaseURL = srv.URL + "/upload"
	svc.SetHTTPClientForTests(srv.Client())

	toks, err := svc.RefreshToken(context.Background(), "google_drive", "g-ref")
	if err != nil || toks.AccessToken != "fresh-goog-token" {
		t.Fatalf("Google RefreshToken failed: %+v %v", toks, err)
	}

	tmp, _ := os.CreateTemp("", "gdrive-test-*.m3u8")
	_, _ = tmp.WriteString("#EXTM3U\n")
	_ = tmp.Close()
	defer os.Remove(tmp.Name())

	// First upload creates new file and sets public permission.
	res1, err := svc.UploadGoogleDrive(context.Background(), toks.AccessToken, "", "playlist.m3u8", "application/x-mpegURL", "", tmp.Name())
	if err != nil {
		t.Fatalf("Google create upload failed: %v", err)
	}
	if res1.RemoteFileID != "gdrive-file-999" || createdCount != 1 || permCount != 1 {
		t.Fatalf("unexpected first upload: res=%+v created=%d perm=%d", res1, createdCount, permCount)
	}

	// Second upload overwrites IN-PLACE via PATCH, preserving exact file ID & download link!
	res2, err := svc.UploadGoogleDrive(context.Background(), toks.AccessToken, "", "playlist.m3u8", "application/x-mpegURL", res1.RemoteFileID, tmp.Name())
	if err != nil {
		t.Fatalf("Google PATCH upload failed: %v", err)
	}
	if res2.RemoteFileID != res1.RemoteFileID || res2.PublicURL != res1.PublicURL || patchedCount != 1 {
		t.Fatalf("expected static file ID and URL on PATCH: res2=%+v patched=%d", res2, patchedCount)
	}
}
