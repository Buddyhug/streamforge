package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// FlexString unmarshals JSON strings, numbers, or null into a Go string.
// Real-world Xtream Codes servers frequently mix string and int types for IDs.
type FlexString string

func (f *FlexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var unquoted string
		if err := json.Unmarshal(b, &unquoted); err != nil {
			return err
		}
		*f = FlexString(unquoted)
		return nil
	}
	*f = FlexString(s)
	return nil
}

// XCCategory represents a category item from player_api.php?action=get_live_categories.
type XCCategory struct {
	CategoryID   FlexString `json:"category_id"`
	CategoryName string     `json:"category_name"`
	ParentID     FlexString `json:"parent_id"`
}

// XCLiveStream represents a live channel item from player_api.php?action=get_live_streams.
type XCLiveStream struct {
	Num               FlexString `json:"num"`
	Name              string     `json:"name"`
	StreamType        string     `json:"stream_type"`
	StreamID          FlexString `json:"stream_id"`
	StreamIcon        string     `json:"stream_icon"`
	EPGChannelID      string     `json:"epg_channel_id"`
	CategoryID        FlexString `json:"category_id"`
	DirectSource      string     `json:"direct_source"`
	TVArchive         FlexString `json:"tv_archive"`
	TVArchiveDuration FlexString `json:"tv_archive_duration"`
}

// XCClient fetches live categories and streams from an upstream Xtream Codes server.
type XCClient struct {
	HTTPClient *http.Client
	UserAgent  string
}

// NewXCClient creates a new upstream Xtream Codes client.
func NewXCClient(userAgent string) *XCClient {
	if userAgent == "" {
		userAgent = "IPTVEditor/1.0"
	}
	return &XCClient{
		HTTPClient: &http.Client{Timeout: 2 * time.Minute},
		UserAgent:  userAgent,
	}
}

func (c *XCClient) buildAPIURL(baseURL, username, password, action string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	q := url.Values{}
	q.Set("username", username)
	q.Set("password", password)
	if action != "" {
		q.Set("action", action)
	}
	return fmt.Sprintf("%s/player_api.php?%s", base, q.Encode())
}

// FetchLiveCategories retrieves the live category map (category_id -> category_name).
func (c *XCClient) FetchLiveCategories(ctx context.Context, baseURL, username, password string) (map[string]string, error) {
	items, err := c.FetchCategoriesByAction(ctx, baseURL, username, password, "get_live_categories")
	if err != nil {
		return nil, err
	}
	cats := make(map[string]string, len(items))
	for _, it := range items {
		if id := strings.TrimSpace(string(it.CategoryID)); id != "" {
			cats[id] = strings.TrimSpace(it.CategoryName)
		}
	}
	return cats, nil
}

// FetchCategoriesByAction retrieves a category slice for get_live_categories, get_vod_categories, or get_series_categories.
func (c *XCClient) FetchCategoriesByAction(ctx context.Context, baseURL, username, password, action string) ([]XCCategory, error) {
	reqURL := c.buildAPIURL(baseURL, username, password, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating xc categories request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching xc %s: %w", action, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("xc %s returned HTTP %d", action, resp.StatusCode)
	}

	dec := json.NewDecoder(resp.Body)
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("reading xc categories json start: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return nil, fmt.Errorf("expected JSON array for xc categories")
	}

	items := make([]XCCategory, 0)
	for dec.More() {
		var item XCCategory
		if err := dec.Decode(&item); err != nil {
			return nil, fmt.Errorf("decoding xc category: %w", err)
		}
		items = append(items, item)
	}
	if err := finishXCArray(dec); err != nil {
		return nil, err
	}
	return items, nil
}

// ParseXCCategories decodes a JSON array of XCCategory from a stream.
func ParseXCCategories(r io.Reader) (map[string]string, error) {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("reading xc categories json start: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return nil, fmt.Errorf("expected JSON array for xc categories")
	}

	cats := make(map[string]string)
	for dec.More() {
		var item XCCategory
		if err := dec.Decode(&item); err != nil {
			return nil, fmt.Errorf("decoding xc category: %w", err)
		}
		id := strings.TrimSpace(string(item.CategoryID))
		if id != "" {
			cats[id] = strings.TrimSpace(item.CategoryName)
		}
	}
	if err := finishXCArray(dec); err != nil {
		return nil, err
	}
	return cats, nil
}

// StreamLiveChannels streams live channels from an upstream XC server without buffering the entire JSON payload.
func (c *XCClient) StreamLiveChannels(
	ctx context.Context,
	baseURL, username, password string,
	categories map[string]string,
	onChannel func(ch ParsedChannel) error,
) (int, error) {
	reqURL := c.buildAPIURL(baseURL, username, password, "get_live_streams")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return 0, fmt.Errorf("creating xc streams request: %w", err)
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("fetching xc live streams: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("xc live streams returned HTTP %d", resp.StatusCode)
	}

	return StreamXCLiveJSON(resp.Body, baseURL, username, password, categories, onChannel)
}

// StreamXCLiveJSON token-streams a get_live_streams JSON array into ParsedChannel items.
func StreamXCLiveJSON(
	r io.Reader,
	baseURL, username, password string,
	categories map[string]string,
	onChannel func(ch ParsedChannel) error,
) (int, error) {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return 0, fmt.Errorf("reading xc streams json start: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return 0, fmt.Errorf("expected JSON array for xc live streams")
	}

	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	count := 0

	for dec.More() {
		var item XCLiveStream
		if err := dec.Decode(&item); err != nil {
			return count, fmt.Errorf("decoding xc live stream: %w", err)
		}

		streamID := strings.TrimSpace(string(item.StreamID))
		if streamID == "" {
			continue
		}

		catID := strings.TrimSpace(string(item.CategoryID))
		catName := categories[catID]
		if catName == "" {
			catName = "Uncategorized"
			if catID == "" {
				catID = "uncategorized"
			}
		}

		streamURL := strings.TrimSpace(item.DirectSource)
		if streamURL == "" {
			streamURL = fmt.Sprintf("%s/live/%s/%s/%s.ts",
				base,
				url.PathEscape(username),
				url.PathEscape(password),
				streamID,
			)
		}

		catchup := make(map[string]string)
		if tvArch, _ := strconv.Atoi(string(item.TVArchive)); tvArch > 0 {
			catchup["catchup"] = "xc"
			if dur := strings.TrimSpace(string(item.TVArchiveDuration)); dur != "" && dur != "0" {
				catchup["catchup-days"] = dur
			}
		}

		rawName := strings.TrimSpace(item.Name)
		if rawName == "" {
			rawName = "Stream " + streamID
		}

		ch := ParsedChannel{
			ExternalID:         streamID,
			CategoryExternalID: catID,
			CategoryName:       catName,
			RawName:            rawName,
			NormalizedName:     NormalizeName(rawName),
			TvgID:              strings.TrimSpace(item.EPGChannelID),
			TvgName:            rawName,
			TvgLogo:            strings.TrimSpace(item.StreamIcon),
			StreamURL:          streamURL,
			GeneratedXC:        strings.TrimSpace(item.DirectSource) == "",
			CatchupAttrs:       catchup,
		}

		if err := onChannel(ch); err != nil {
			return count, err
		}
		count++
	}
	return count, finishXCArray(dec)
}

// More also returns false on EOF or a read error. Require the closing
// delimiter and a clean end of response before committing a partial lineup.
func finishXCArray(dec *json.Decoder) error {
	if end, err := dec.Token(); err != nil || end != json.Delim(']') {
		return fmt.Errorf("incomplete xc json array")
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data or read error after xc json array")
	}
	return nil
}
