package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/streamforge/backend/internal/config"
	"github.com/streamforge/backend/internal/crypto"
	"github.com/streamforge/backend/internal/export"
)

// OAuthTokens holds decrypted OAuth2 tokens returned from a token exchange or refresh.
type OAuthTokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// UploadResult describes the cloud file ID and persistent direct download URL after an upload.
type UploadResult struct {
	RemoteFileID string
	PublicURL    string
}

// TargetDTO is the API representation of a cloud_sync_targets row (never exposes tokens!).
type TargetDTO struct {
	ID               uuid.UUID  `json:"id"`
	LayoutID         uuid.UUID  `json:"layout_id"`
	LayoutName       string     `json:"layout_name"`
	UserID           *uuid.UUID `json:"user_id"`
	Username         *string    `json:"username"`
	Provider         string     `json:"provider"`
	RemoteFolderPath string     `json:"remote_folder_path"`
	M3UFilename      string     `json:"m3u_filename"`
	EPGFilename      string     `json:"epg_filename"`
	M3UPublicURL     *string    `json:"m3u_public_url"`
	EPGPublicURL     *string    `json:"epg_public_url"`
	CronSchedule     string     `json:"cron_schedule"`
	IsEnabled        bool       `json:"is_enabled"`
	LastSyncedAt     *time.Time `json:"last_synced_at"`
	LastSyncStatus   *string    `json:"last_sync_status"`
	LastSyncError    *string    `json:"last_sync_error"`
	CreatedAt        time.Time  `json:"created_at"`
}

// CreateTargetInput configures a cloud sync target.
type CreateTargetInput struct {
	LayoutID         uuid.UUID  `json:"layout_id"`
	UserID           *uuid.UUID `json:"user_id"`
	Provider         string     `json:"provider"` // dropbox | google_drive
	AccessToken      string     `json:"access_token"`
	RefreshToken     string     `json:"refresh_token"`
	TokenExpiresAt   *time.Time `json:"token_expires_at"`
	RemoteFolderPath string     `json:"remote_folder_path"`
	M3UFilename      string     `json:"m3u_filename"`
	EPGFilename      string     `json:"epg_filename"`
	CronSchedule     string     `json:"cron_schedule"`
}

// PushStats summarizes a cloud sync execution.
type PushStats struct {
	ChannelsExported int    `json:"channels_exported"`
	EPGChannels      int    `json:"epg_channels"`
	EPGProgrammes    int    `json:"epg_programmes"`
	M3UPublicURL     string `json:"m3u_public_url"`
	EPGPublicURL     string `json:"epg_public_url"`
	DurationMs       int64  `json:"duration_ms"`
}

// Service manages OAuth2 flows, encrypted token refresh, and Dropbox/Google Drive uploads.
type Service struct {
	pool                 *pgxpool.Pool
	cipher               *crypto.Cipher
	exportSvc            *export.Service
	cfg                  *config.Config
	httpClient           *http.Client
	allowPrivateTestURLs bool

	// Configurable endpoints so offline tests can point to httptest servers.
	DropboxAuthBaseURL    string
	DropboxAPIBaseURL     string
	DropboxContentBaseURL string
	GoogleTokenURL        string
	GoogleAPIBaseURL      string
	GoogleUploadBaseURL   string
}

// NewService creates a cloud sync Service with production Dropbox & Google Drive endpoints.
func NewService(pool *pgxpool.Pool, cipher *crypto.Cipher, exportSvc *export.Service, cfg *config.Config) *Service {
	return &Service{
		pool:                  pool,
		cipher:                cipher,
		exportSvc:             exportSvc,
		cfg:                   cfg,
		httpClient:            newCloudHTTPClient(false),
		DropboxAuthBaseURL:    "https://www.dropbox.com/oauth2/authorize",
		DropboxAPIBaseURL:     "https://api.dropboxapi.com",
		DropboxContentBaseURL: "https://content.dropboxapi.com",
		GoogleTokenURL:        "https://oauth2.googleapis.com/token",
		GoogleAPIBaseURL:      "https://www.googleapis.com/drive/v3",
		GoogleUploadBaseURL:   "https://www.googleapis.com/upload/drive/v3",
	}
}

// SetHTTPClientForTests overrides the guarded outbound client for deterministic
// integration tests. Production code should always use NewService's client.
func (s *Service) SetHTTPClientForTests(client *http.Client) {
	if client != nil {
		s.httpClient = client
		s.allowPrivateTestURLs = true
	}
}

// BuildAuthURL constructs the OAuth2 authorization URL for Dropbox or Google Drive.
func (s *Service) BuildAuthURL(provider, state string) (string, error) {
	switch provider {
	case "dropbox":
		if s.cfg.DropboxClientID == "" {
			return "", fmt.Errorf("DROPBOX_CLIENT_ID is not configured in .env")
		}
		q := url.Values{}
		q.Set("client_id", s.cfg.DropboxClientID)
		q.Set("redirect_uri", s.cfg.DropboxRedirectURI)
		q.Set("response_type", "code")
		q.Set("token_access_type", "offline")
		q.Set("state", state)
		return s.DropboxAuthBaseURL + "?" + q.Encode(), nil

	case "google_drive":
		if s.cfg.GoogleClientID == "" {
			return "", fmt.Errorf("GOOGLE_CLIENT_ID is not configured in .env")
		}
		q := url.Values{}
		q.Set("client_id", s.cfg.GoogleClientID)
		q.Set("redirect_uri", s.cfg.GoogleRedirectURI)
		q.Set("response_type", "code")
		q.Set("scope", "https://www.googleapis.com/auth/drive.file")
		q.Set("access_type", "offline")
		q.Set("prompt", "consent")
		q.Set("state", state)
		return "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode(), nil

	default:
		return "", fmt.Errorf("unsupported cloud provider: %s", provider)
	}
}

// ExchangeCode exchanges an OAuth2 authorization code for access and refresh tokens.
func (s *Service) ExchangeCode(ctx context.Context, provider, code string) (*OAuthTokens, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)

	var tokenURL string
	switch provider {
	case "dropbox":
		tokenURL = s.DropboxAPIBaseURL + "/oauth2/token"
		form.Set("client_id", s.cfg.DropboxClientID)
		form.Set("client_secret", s.cfg.DropboxClientSecret)
		form.Set("redirect_uri", s.cfg.DropboxRedirectURI)
	case "google_drive":
		tokenURL = s.GoogleTokenURL
		form.Set("client_id", s.cfg.GoogleClientID)
		form.Set("client_secret", s.cfg.GoogleClientSecret)
		form.Set("redirect_uri", s.cfg.GoogleRedirectURI)
	default:
		return nil, fmt.Errorf("unsupported cloud provider: %s", provider)
	}

	return s.requestTokens(ctx, tokenURL, form)
}

// RefreshToken refreshes an expired or soon-to-expire OAuth2 access token.
func (s *Service) RefreshToken(ctx context.Context, provider, refreshToken string) (*OAuthTokens, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)

	var tokenURL string
	switch provider {
	case "dropbox":
		tokenURL = s.DropboxAPIBaseURL + "/oauth2/token"
		form.Set("client_id", s.cfg.DropboxClientID)
		form.Set("client_secret", s.cfg.DropboxClientSecret)
	case "google_drive":
		tokenURL = s.GoogleTokenURL
		form.Set("client_id", s.cfg.GoogleClientID)
		form.Set("client_secret", s.cfg.GoogleClientSecret)
	default:
		return nil, fmt.Errorf("unsupported cloud provider: %s", provider)
	}

	toks, err := s.requestTokens(ctx, tokenURL, form)
	if err != nil {
		return nil, err
	}
	if toks.RefreshToken == "" {
		toks.RefreshToken = refreshToken
	}
	return toks, nil
}

func (s *Service) requestTokens(ctx context.Context, tokenURL string, form url.Values) (*OAuthTokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oauth token request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("oauth token endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := decodeCloudJSON(resp, &parsed); err != nil {
		return nil, fmt.Errorf("decoding oauth token response: %w", err)
	}
	if parsed.ExpiresIn <= 0 {
		parsed.ExpiresIn = 3600
	}
	return &OAuthTokens{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		ExpiresAt:    time.Now().UTC().Add(time.Duration(parsed.ExpiresIn) * time.Second),
	}, nil
}

// UploadDropbox streams a local file to Dropbox in overwrite mode and ensures a persistent ?dl=1 shared link.
func (s *Service) UploadDropbox(ctx context.Context, accessToken, folderPath, filename, localFilePath string) (*UploadResult, error) {
	f, err := os.Open(localFilePath)
	if err != nil {
		return nil, fmt.Errorf("opening file for dropbox upload: %w", err)
	}
	defer f.Close()

	cleanFolder := "/" + strings.Trim(strings.TrimSpace(folderPath), "/")
	remotePath := path.Join(cleanFolder, filename)
	if !strings.HasPrefix(remotePath, "/") {
		remotePath = "/" + remotePath
	}

	apiArg, _ := json.Marshal(map[string]any{
		"path":       remotePath,
		"mode":       "overwrite",
		"autorename": false,
		"mute":       true,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.DropboxContentBaseURL+"/2/files/upload", f)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Dropbox-API-Arg", string(apiArg))

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("dropbox upload failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("dropbox upload returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var meta struct {
		ID string `json:"id"`
	}
	if err := decodeCloudJSON(resp, &meta); err != nil {
		return nil, fmt.Errorf("decoding dropbox upload response: %w", err)
	}

	publicURL, err := s.ensureDropboxDirectLink(ctx, accessToken, remotePath)
	if err != nil {
		return nil, err
	}
	return &UploadResult{
		RemoteFileID: meta.ID,
		PublicURL:    publicURL,
	}, nil
}

func (s *Service) ensureDropboxDirectLink(ctx context.Context, accessToken, remotePath string) (string, error) {
	createBody, _ := json.Marshal(map[string]any{
		"path":     remotePath,
		"settings": map[string]string{"requested_visibility": "public"},
	})
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		s.DropboxAPIBaseURL+"/2/sharing/create_shared_link_with_settings",
		bytes.NewReader(createBody),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("creating dropbox shared link: %w", err)
	}
	if resp.StatusCode == http.StatusOK {
		var linkResp struct {
			URL string `json:"url"`
		}
		if err := decodeCloudJSON(resp, &linkResp); err == nil && linkResp.URL != "" {
			return toDropboxDirectURL(linkResp.URL), nil
		}
	} else {
		_ = resp.Body.Close()
	}

	// Fallback: shared link already exists — fetch existing link so URL stays static.
	listBody, _ := json.Marshal(map[string]any{"path": remotePath, "direct_only": true})
	listReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		s.DropboxAPIBaseURL+"/2/sharing/list_shared_links",
		bytes.NewReader(listBody),
	)
	if err != nil {
		return "", err
	}
	listReq.Header.Set("Authorization", "Bearer "+accessToken)
	listReq.Header.Set("Content-Type", "application/json")

	listResp, err := s.httpClient.Do(listReq)
	if err != nil {
		return "", fmt.Errorf("listing dropbox shared links: %w", err)
	}
	if listResp.StatusCode != http.StatusOK {
		_ = listResp.Body.Close()
		return "", fmt.Errorf("dropbox list_shared_links returned HTTP %d", listResp.StatusCode)
	}

	var parsed struct {
		Links []struct {
			URL string `json:"url"`
		} `json:"links"`
	}
	if err := decodeCloudJSON(listResp, &parsed); err != nil || len(parsed.Links) == 0 {
		return "", fmt.Errorf("no dropbox shared link found for %s", remotePath)
	}
	return toDropboxDirectURL(parsed.Links[0].URL), nil
}

func toDropboxDirectURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set("dl", "1")
	u.RawQuery = q.Encode()
	return u.String()
}

// UploadGoogleDrive creates a new file on first sync (and shares it publicly) or updates the existing
// remoteFileID in-place via PATCH so the static download URL never breaks.
func (s *Service) UploadGoogleDrive(
	ctx context.Context,
	accessToken, folderID, filename, contentType, existingFileID, localFilePath string,
) (*UploadResult, error) {
	f, err := os.Open(localFilePath)
	if err != nil {
		return nil, fmt.Errorf("opening file for google drive upload: %w", err)
	}
	defer f.Close()

	// Overwrite existing file in-place via PATCH /upload/drive/v3/files/{fileId}?uploadType=media
	if strings.TrimSpace(existingFileID) != "" {
		patchURL := fmt.Sprintf("%s/files/%s?uploadType=media", s.GoogleUploadBaseURL, url.PathEscape(existingFileID))
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, patchURL, f)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
		req.Header.Set("Content-Type", contentType)

		resp, err := s.httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("google drive patch failed: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return &UploadResult{
				RemoteFileID: existingFileID,
				PublicURL:    fmt.Sprintf("https://drive.google.com/uc?export=download&id=%s", existingFileID),
			}, nil
		}
		// If the old file was manually deleted (404), fall through to recreate it.
		if resp.StatusCode != http.StatusNotFound {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			return nil, fmt.Errorf("google drive patch returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		}
		_, _ = f.Seek(0, io.SeekStart)
	}

	// Create new file via multipart upload.
	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)

	metaHeader := make(textproto.MIMEHeader)
	metaHeader.Set("Content-Type", "application/json; charset=UTF-8")
	metaPart, err := mw.CreatePart(metaHeader)
	if err != nil {
		return nil, err
	}
	metaObj := map[string]any{"name": filename}
	if folderID != "" && folderID != "/" {
		metaObj["parents"] = []string{folderID}
	}
	_ = json.NewEncoder(metaPart).Encode(metaObj)

	mediaHeader := make(textproto.MIMEHeader)
	mediaHeader.Set("Content-Type", contentType)
	mediaPart, err := mw.CreatePart(mediaHeader)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(mediaPart, f); err != nil {
		return nil, err
	}
	_ = mw.Close()

	createURL := fmt.Sprintf("%s/files?uploadType=multipart&fields=id", s.GoogleUploadBaseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, createURL, &bodyBuf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "multipart/related; boundary="+mw.Boundary())

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google drive create failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("google drive create returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := decodeCloudJSON(resp, &created); err != nil || created.ID == "" {
		return nil, fmt.Errorf("google drive did not return a file id")
	}

	// Grant read-only public link access so IPTV players can fetch without OAuth.
	permBody := `{"role":"reader","type":"anyone"}`
	permURL := fmt.Sprintf("%s/files/%s/permissions", s.GoogleAPIBaseURL, url.PathEscape(created.ID))
	permReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, permURL, strings.NewReader(permBody))
	permReq.Header.Set("Authorization", "Bearer "+accessToken)
	permReq.Header.Set("Content-Type", "application/json")
	if permResp, err := s.httpClient.Do(permReq); err == nil {
		_ = permResp.Body.Close()
	}

	return &UploadResult{
		RemoteFileID: created.ID,
		PublicURL:    fmt.Sprintf("https://drive.google.com/uc?export=download&id=%s", created.ID),
	}, nil
}

// ListTargets returns all configured cloud sync targets (with encrypted tokens omitted).
func (s *Service) ListTargets(ctx context.Context) ([]TargetDTO, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			t.id, t.layout_id, l.name, t.user_id, u.username,
			t.provider, t.remote_folder_path, t.m3u_filename, t.epg_filename,
			t.m3u_public_url, t.epg_public_url, t.cron_schedule, t.is_enabled,
			t.last_synced_at, t.last_sync_status, t.last_sync_error, t.created_at
		FROM cloud_sync_targets t
		JOIN layouts l ON l.id = t.layout_id
		LEFT JOIN users u ON u.id = t.user_id
		ORDER BY t.created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("listing cloud targets: %w", err)
	}
	defer rows.Close()

	out := make([]TargetDTO, 0)
	for rows.Next() {
		var item TargetDTO
		if err := rows.Scan(
			&item.ID, &item.LayoutID, &item.LayoutName, &item.UserID, &item.Username,
			&item.Provider, &item.RemoteFolderPath, &item.M3UFilename, &item.EPGFilename,
			&item.M3UPublicURL, &item.EPGPublicURL, &item.CronSchedule, &item.IsEnabled,
			&item.LastSyncedAt, &item.LastSyncStatus, &item.LastSyncError, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// CreateTarget persists a new cloud_sync_targets row with AES-256-GCM encrypted OAuth tokens.
func (s *Service) CreateTarget(ctx context.Context, in CreateTargetInput) (uuid.UUID, error) {
	if in.Provider != "dropbox" && in.Provider != "google_drive" {
		return uuid.Nil, fmt.Errorf("provider must be dropbox or google_drive")
	}
	if in.RemoteFolderPath == "" {
		in.RemoteFolderPath = "/StreamForge"
	}
	if in.M3UFilename == "" {
		in.M3UFilename = "playlist.m3u8"
	}
	if in.EPGFilename == "" {
		in.EPGFilename = "guide.xml.gz"
	}
	if in.CronSchedule == "" {
		in.CronSchedule = "0 4 * * *"
	}

	accessEnc, err := s.cipher.EncryptString(in.AccessToken)
	if err != nil {
		return uuid.Nil, err
	}
	refreshEnc, err := s.cipher.EncryptString(in.RefreshToken)
	if err != nil {
		return uuid.Nil, err
	}

	var id uuid.UUID
	err = s.pool.QueryRow(ctx, `
		INSERT INTO cloud_sync_targets (
			layout_id, user_id, provider, access_token_enc, refresh_token_enc,
			token_expires_at, remote_folder_path, m3u_filename, epg_filename, cron_schedule
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id
	`, in.LayoutID, in.UserID, in.Provider, accessEnc, refreshEnc,
		in.TokenExpiresAt, in.RemoteFolderPath, in.M3UFilename, in.EPGFilename, in.CronSchedule,
	).Scan(&id)
	return id, err
}

func (s *Service) DeleteTarget(ctx context.Context, targetID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM cloud_sync_targets WHERE id = $1`, targetID)
	return err
}

// ExecuteTarget builds trimmed M3U8 & .xml.gz files for the target's layout/user,
// automatically refreshes OAuth2 tokens if needed, uploads/overwrites both files, and stores static links.
func (s *Service) ExecuteTarget(ctx context.Context, targetID uuid.UUID) (*PushStats, error) {
	started := time.Now().UTC()

	var (
		layoutID        uuid.UUID
		userID          *uuid.UUID
		provider        string
		accessEnc       []byte
		refreshEnc      []byte
		tokenExpiresAt  *time.Time
		remoteFolder    string
		m3uName         string
		epgName         string
		m3uRemoteFileID *string
		epgRemoteFileID *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT
			layout_id, user_id, provider, access_token_enc, refresh_token_enc,
			token_expires_at, remote_folder_path, m3u_filename, epg_filename,
			m3u_remote_file_id, epg_remote_file_id
		FROM cloud_sync_targets
		WHERE id = $1
	`, targetID).Scan(
		&layoutID, &userID, &provider, &accessEnc, &refreshEnc,
		&tokenExpiresAt, &remoteFolder, &m3uName, &epgName,
		&m3uRemoteFileID, &epgRemoteFileID,
	)
	if err != nil {
		return nil, fmt.Errorf("loading cloud sync target %s: %w", targetID, err)
	}

	fail := func(e error) (*PushStats, error) {
		msg := e.Error()
		_, _ = s.pool.Exec(ctx, `
			UPDATE cloud_sync_targets
			SET last_synced_at = NOW(), last_sync_status = 'failed', last_sync_error = $2
			WHERE id = $1
		`, targetID, msg)
		return nil, e
	}

	accessToken, err := s.cipher.DecryptString(accessEnc)
	if err != nil {
		return fail(fmt.Errorf("decrypting access token: %w", err))
	}
	refreshToken, err := s.cipher.DecryptString(refreshEnc)
	if err != nil {
		return fail(fmt.Errorf("decrypting refresh token: %w", err))
	}

	// Auto-refresh OAuth2 token when expired or expiring within 5 minutes.
	needsRefresh := refreshToken != "" && (accessToken == "" || (tokenExpiresAt != nil && time.Until(*tokenExpiresAt) < 5*time.Minute))
	if needsRefresh {
		newToks, err := s.RefreshToken(ctx, provider, refreshToken)
		if err != nil {
			return fail(fmt.Errorf("refreshing %s oauth token: %w", provider, err))
		}
		accessToken = newToks.AccessToken
		newAccessEnc, _ := s.cipher.EncryptString(newToks.AccessToken)
		newRefreshEnc, _ := s.cipher.EncryptString(newToks.RefreshToken)
		_, _ = s.pool.Exec(ctx, `
			UPDATE cloud_sync_targets
			SET access_token_enc = $2, refresh_token_enc = $3, token_expires_at = $4
			WHERE id = $1
		`, targetID, newAccessEnc, newRefreshEnc, newToks.ExpiresAt)
	}

	// Stream trimmed M3U8 & .xml.gz to temp files (zero RAM bloat).
	m3uTmp, err := os.CreateTemp("", "streamforge-cloud-*.m3u8")
	if err != nil {
		return fail(err)
	}
	m3uTmpPath := m3uTmp.Name()
	defer os.Remove(m3uTmpPath)

	chCount, err := s.exportSvc.StreamLayoutM3UForUser(ctx, layoutID, userID, m3uTmp)
	_ = m3uTmp.Close()
	if err != nil {
		return fail(fmt.Errorf("exporting m3u for cloud sync: %w", err))
	}

	epgTmp, err := os.CreateTemp("", "streamforge-cloud-*.xml.gz")
	if err != nil {
		return fail(err)
	}
	epgTmpPath := epgTmp.Name()
	defer os.Remove(epgTmpPath)

	epgChans, epgProgs, err := s.exportSvc.StreamLayoutXMLTV(ctx, layoutID, epgTmp, true)
	_ = epgTmp.Close()
	if err != nil {
		return fail(fmt.Errorf("exporting xmltv for cloud sync: %w", err))
	}

	var m3uRes, epgRes *UploadResult
	switch provider {
	case "dropbox":
		m3uRes, err = s.UploadDropbox(ctx, accessToken, remoteFolder, m3uName, m3uTmpPath)
		if err != nil {
			return fail(err)
		}
		epgRes, err = s.UploadDropbox(ctx, accessToken, remoteFolder, epgName, epgTmpPath)
		if err != nil {
			return fail(err)
		}
	case "google_drive":
		existingM3U := ""
		if m3uRemoteFileID != nil {
			existingM3U = *m3uRemoteFileID
		}
		existingEPG := ""
		if epgRemoteFileID != nil {
			existingEPG = *epgRemoteFileID
		}
		m3uRes, err = s.UploadGoogleDrive(ctx, accessToken, remoteFolder, m3uName, "application/x-mpegURL", existingM3U, m3uTmpPath)
		if err != nil {
			return fail(err)
		}
		epgRes, err = s.UploadGoogleDrive(ctx, accessToken, remoteFolder, epgName, "application/gzip", existingEPG, epgTmpPath)
		if err != nil {
			return fail(err)
		}
	default:
		return fail(fmt.Errorf("unsupported provider: %s", provider))
	}

	_, _ = s.pool.Exec(ctx, `
		UPDATE cloud_sync_targets
		SET
			m3u_remote_file_id = $2,
			epg_remote_file_id = $3,
			m3u_public_url     = $4,
			epg_public_url     = $5,
			last_synced_at     = NOW(),
			last_sync_status   = 'completed',
			last_sync_error    = NULL
		WHERE id = $1
	`, targetID, m3uRes.RemoteFileID, epgRes.RemoteFileID, m3uRes.PublicURL, epgRes.PublicURL)

	return &PushStats{
		ChannelsExported: chCount,
		EPGChannels:      epgChans,
		EPGProgrammes:    epgProgs,
		M3UPublicURL:     m3uRes.PublicURL,
		EPGPublicURL:     epgRes.PublicURL,
		DurationMs:       time.Since(started).Milliseconds(),
	}, nil
}
