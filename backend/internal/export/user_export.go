package export

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// SwapStreamCredentials replaces upstream provider credentials inside a stream URL with a user's
// dedicated credentials. Supports Xtream Codes path URLs (/live/{u}/{p}/{id}.ts, /movie/..., /series/...),
// query-parameter URLs (?username=...&password=...), and URL basic auth (http://u:p@host/...).
func SwapStreamCredentials(rawURL, newUser, newPass string) string {
	if newUser == "" && newPass == "" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}

	swapped := false

	// 1. Xtream Codes path format: /{live|movie|series}/{user}/{pass}/{stream_id}.{ext}
	trimmedPath := strings.TrimPrefix(u.Path, "/")
	segs := strings.Split(trimmedPath, "/")
	if len(segs) >= 4 && (segs[0] == "live" || segs[0] == "movie" || segs[0] == "series") {
		segs[1] = newUser
		segs[2] = newPass
		u.Path = "/" + strings.Join(segs, "/")
		swapped = true
	} else if len(segs) == 3 && !strings.Contains(segs[0], ".") && !strings.Contains(segs[1], ".") {
		// Short XC format: /{user}/{pass}/{stream_id}
		segs[0] = newUser
		segs[1] = newPass
		u.Path = "/" + strings.Join(segs, "/")
		swapped = true
	}

	// 2. Query parameter credentials (?username=...&password=...)
	q := u.Query()
	if q.Has("username") || q.Has("password") {
		q.Set("username", newUser)
		q.Set("password", newPass)
		u.RawQuery = q.Encode()
		swapped = true
	}

	// 3. Basic Auth userinfo in URL (http://olduser:oldpass@host/...)
	if u.User != nil {
		u.User = url.UserPassword(newUser, newPass)
		swapped = true
	}

	if !swapped {
		return rawURL
	}
	return u.String()
}

type credPair struct {
	username string
	password string
}

// ResolveUserCredentials loads all decrypted per-user upstream source credentials for userID.
func (s *Service) ResolveUserCredentials(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]credPair, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT source_id, username_enc, password_enc
		FROM user_source_credentials
		WHERE user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("loading user source credentials: %w", err)
	}
	defer rows.Close()

	creds := make(map[uuid.UUID]credPair)
	for rows.Next() {
		var sid uuid.UUID
		var uEnc, pEnc []byte
		if err := rows.Scan(&sid, &uEnc, &pEnc); err != nil {
			return nil, err
		}
		uPlain, err := s.cipher.DecryptString(uEnc)
		if err != nil {
			return nil, err
		}
		pPlain, err := s.cipher.DecryptString(pEnc)
		if err != nil {
			return nil, err
		}
		creds[sid] = credPair{username: uPlain, password: pPlain}
	}
	return creds, rows.Err()
}

// StreamLayoutM3UForUser writes a trimmed M3U8 playlist with optional per-user credential swapping.
// If userID is nil, default provider credentials from the source snapshot are used.
func (s *Service) StreamLayoutM3UForUser(ctx context.Context, layoutID uuid.UUID, userID *uuid.UUID, w io.Writer) (int, error) {
	var userCreds map[uuid.UUID]credPair
	if userID != nil && *userID != uuid.Nil {
		var err error
		userCreds, err = s.ResolveUserCredentials(ctx, *userID)
		if err != nil {
			return 0, err
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			pc.source_id,
			lc.custom_name,
			lg.name,
			lc.channel_number,
			COALESCE(ec.xmltv_id, pc.tvg_id, ''),
			COALESCE(NULLIF(lc.custom_logo_url, ''), pc.tvg_logo, ''),
			pc.stream_url_enc,
			COALESCE(pc.catchup_attrs, '{}'::jsonb)
		FROM layout_channels lc
		JOIN layout_groups lg ON lg.id = lc.layout_group_id
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		LEFT JOIN epg_channels ec ON ec.id = lc.epg_channel_id
		WHERE lc.layout_id = $1
		  AND lc.is_hidden = FALSE
		  AND lg.is_hidden = FALSE
		  AND pc.is_active = TRUE
		ORDER BY lg.sort_order ASC, lc.sort_order ASC, lc.xc_stream_id ASC
	`, layoutID)
	if err != nil {
		return 0, fmt.Errorf("querying layout channels for user m3u: %w", err)
	}
	defer rows.Close()

	bw := bufio.NewWriterSize(w, 64*1024)
	if _, err := bw.WriteString("#EXTM3U\n"); err != nil {
		return 0, err
	}

	count := 0
	for rows.Next() {
		var (
			sourceID   uuid.UUID
			row        M3UChannelRow
			urlEnc     []byte
			catchupRaw []byte
		)
		if err := rows.Scan(
			&sourceID,
			&row.CustomName,
			&row.GroupName,
			&row.ChannelNumber,
			&row.TvgID,
			&row.LogoURL,
			&urlEnc,
			&catchupRaw,
		); err != nil {
			return count, err
		}
		streamURL, err := s.cipher.DecryptString(urlEnc)
		if err != nil {
			return count, fmt.Errorf("decrypting stream url: %w", err)
		}
		if cp, ok := userCreds[sourceID]; ok {
			streamURL = SwapStreamCredentials(streamURL, cp.username, cp.password)
		}
		row.StreamURL = streamURL
		if len(catchupRaw) > 0 {
			_ = json.Unmarshal(catchupRaw, &row.CatchupAttrs)
		}

		if err := WriteM3UEntry(bw, row); err != nil {
			return count, err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return count, err
	}
	return count, bw.Flush()
}
