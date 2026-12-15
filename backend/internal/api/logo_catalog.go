package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// LogoCatalogEntry represents one entry in the built-in TV network logo pack or local uploads.
type LogoCatalogEntry struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Country  string   `json:"country"`
	URL      string   `json:"url"`
	Aliases  []string `json:"aliases,omitempty"`
}

const tvLogosBase = "https://raw.githubusercontent.com/tv-logo/tv-logos/main/countries"

var builtinLogoCatalog = []LogoCatalogEntry{
	// Sports
	{ID: "espn-us", Name: "ESPN", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/espn-us.png", Aliases: []string{"espn", "espn hd", "espn 1"}},
	{ID: "espn2-us", Name: "ESPN 2", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/espn-2-us.png", Aliases: []string{"espn2", "espn 2"}},
	{ID: "espnu-us", Name: "ESPNU", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/espnu-us.png", Aliases: []string{"espnu", "espn u"}},
	{ID: "espnews-us", Name: "ESPNews", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/espnews-us.png", Aliases: []string{"espnews", "espn news"}},
	{ID: "fs1-us", Name: "FOX Sports 1 (FS1)", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/fox-sports-1-us.png", Aliases: []string{"fs1", "fox sports 1"}},
	{ID: "fs2-us", Name: "FOX Sports 2 (FS2)", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/fox-sports-2-us.png", Aliases: []string{"fs2", "fox sports 2"}},
	{ID: "nfl-network-us", Name: "NFL Network", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/nfl-network-us.png", Aliases: []string{"nfl network", "nfl net"}},
	{ID: "nfl-redzone-us", Name: "NFL RedZone", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/nfl-redzone-us.png", Aliases: []string{"nfl redzone", "redzone"}},
	{ID: "nba-tv-us", Name: "NBA TV", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/nba-tv-us.png", Aliases: []string{"nba tv", "nbatv"}},
	{ID: "mlb-network-us", Name: "MLB Network", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/mlb-network-us.png", Aliases: []string{"mlb network", "mlb net"}},
	{ID: "nhl-network-us", Name: "NHL Network", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/nhl-network-us.png", Aliases: []string{"nhl network", "nhl net"}},
	{ID: "golf-channel-us", Name: "Golf Channel", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/golf-channel-us.png", Aliases: []string{"golf channel", "golf"}},
	{ID: "tennis-channel-us", Name: "Tennis Channel", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/tennis-channel-us.png", Aliases: []string{"tennis channel"}},
	{ID: "cbs-sports-us", Name: "CBS Sports Network", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/cbs-sports-network-us.png", Aliases: []string{"cbs sports", "cbssn"}},
	{ID: "bein-sports-us", Name: "beIN SPORTS", Category: "Sports", Country: "US", URL: tvLogosBase + "/united-states/bein-sports-us.png", Aliases: []string{"bein sports", "bein"}},
	{ID: "sky-sports-main-uk", Name: "Sky Sports Main Event", Category: "Sports", Country: "UK", URL: tvLogosBase + "/united-kingdom/sky-sports-main-event-uk.png", Aliases: []string{"sky sports main event", "sky sports main"}},
	{ID: "sky-sports-pl-uk", Name: "Sky Sports Premier League", Category: "Sports", Country: "UK", URL: tvLogosBase + "/united-kingdom/sky-sports-premier-league-uk.png", Aliases: []string{"sky sports premier league", "sky sports pl"}},
	{ID: "sky-sports-f1-uk", Name: "Sky Sports F1", Category: "Sports", Country: "UK", URL: tvLogosBase + "/united-kingdom/sky-sports-f1-uk.png", Aliases: []string{"sky sports f1", "sky f1"}},
	{ID: "tnt-sports-1-uk", Name: "TNT Sports 1", Category: "Sports", Country: "UK", URL: tvLogosBase + "/united-kingdom/tnt-sports-1-uk.png", Aliases: []string{"tnt sports 1", "bt sport 1"}},
	{ID: "tsn-1-ca", Name: "TSN 1", Category: "Sports", Country: "CA", URL: tvLogosBase + "/canada/tsn-1-ca.png", Aliases: []string{"tsn 1", "tsn1", "tsn"}},
	{ID: "sportsnet-ca", Name: "Sportsnet", Category: "Sports", Country: "CA", URL: tvLogosBase + "/canada/sportsnet-ca.png", Aliases: []string{"sportsnet", "sn east", "sn ontario"}},
	{ID: "dazn-global", Name: "DAZN", Category: "PPV", Country: "INTL", URL: tvLogosBase + "/united-states/dazn-us.png", Aliases: []string{"dazn"}},
	{ID: "ufc-ppv", Name: "UFC Fight Pass / PPV", Category: "PPV", Country: "US", URL: tvLogosBase + "/united-states/ufc-fight-pass-us.png", Aliases: []string{"ufc", "ufc ppv", "ufc fight pass"}},

	// News
	{ID: "cnn-us", Name: "CNN", Category: "News", Country: "US", URL: tvLogosBase + "/united-states/cnn-us.png", Aliases: []string{"cnn", "cnn news", "cnn hd"}},
	{ID: "fox-news-us", Name: "FOX News", Category: "News", Country: "US", URL: tvLogosBase + "/united-states/fox-news-us.png", Aliases: []string{"fox news", "fnc"}},
	{ID: "msnbc-us", Name: "MSNBC", Category: "News", Country: "US", URL: tvLogosBase + "/united-states/msnbc-us.png", Aliases: []string{"msnbc"}},
	{ID: "cnbc-us", Name: "CNBC", Category: "News", Country: "US", URL: tvLogosBase + "/united-states/cnbc-us.png", Aliases: []string{"cnbc"}},
	{ID: "bloomberg-us", Name: "Bloomberg TV", Category: "News", Country: "US", URL: tvLogosBase + "/united-states/bloomberg-television-us.png", Aliases: []string{"bloomberg", "bloomberg tv"}},
	{ID: "bbc-news-uk", Name: "BBC News", Category: "News", Country: "UK", URL: tvLogosBase + "/united-kingdom/bbc-news-uk.png", Aliases: []string{"bbc news", "bbc world news"}},
	{ID: "sky-news-uk", Name: "Sky News", Category: "News", Country: "UK", URL: tvLogosBase + "/united-kingdom/sky-news-uk.png", Aliases: []string{"sky news"}},
	{ID: "al-jazeera-intl", Name: "Al Jazeera English", Category: "News", Country: "INTL", URL: tvLogosBase + "/international/al-jazeera-english-int.png", Aliases: []string{"al jazeera", "aje"}},

	// Broadcast & Entertainment
	{ID: "abc-us", Name: "ABC", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/abc-us.png", Aliases: []string{"abc", "wabc", "kabc"}},
	{ID: "nbc-us", Name: "NBC", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/nbc-us.png", Aliases: []string{"nbc", "wnbc", "knbc"}},
	{ID: "cbs-us", Name: "CBS", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/cbs-us.png", Aliases: []string{"cbs", "wcbs", "kcbs"}},
	{ID: "fox-us", Name: "FOX", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/fox-us.png", Aliases: []string{"fox", "wnyw"}},
	{ID: "tnt-us", Name: "TNT", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/tnt-us.png", Aliases: []string{"tnt", "tnt east", "tnt west"}},
	{ID: "tbs-us", Name: "TBS", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/tbs-us.png", Aliases: []string{"tbs", "tbs east"}},
	{ID: "usa-network-us", Name: "USA Network", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/usa-network-us.png", Aliases: []string{"usa network", "usa net"}},
	{ID: "fx-us", Name: "FX", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/fx-us.png", Aliases: []string{"fx", "fx east"}},
	{ID: "amc-us", Name: "AMC", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/amc-us.png", Aliases: []string{"amc", "amc east"}},
	{ID: "bravo-us", Name: "Bravo", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/bravo-us.png", Aliases: []string{"bravo"}},
	{ID: "comedy-central-us", Name: "Comedy Central", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/comedy-central-us.png", Aliases: []string{"comedy central"}},
	{ID: "syfy-us", Name: "SYFY", Category: "Entertainment", Country: "US", URL: tvLogosBase + "/united-states/syfy-us.png", Aliases: []string{"syfy", "sci fi"}},
	{ID: "bbc-one-uk", Name: "BBC One", Category: "Entertainment", Country: "UK", URL: tvLogosBase + "/united-kingdom/bbc-one-uk.png", Aliases: []string{"bbc one", "bbc 1"}},
	{ID: "itv-1-uk", Name: "ITV 1", Category: "Entertainment", Country: "UK", URL: tvLogosBase + "/united-kingdom/itv-1-uk.png", Aliases: []string{"itv 1", "itv1", "itv"}},

	// Movies & Premium
	{ID: "hbo-us", Name: "HBO", Category: "Movies", Country: "US", URL: tvLogosBase + "/united-states/hbo-us.png", Aliases: []string{"hbo", "hbo east", "hbo west", "hbo hd"}},
	{ID: "hbo2-us", Name: "HBO 2", Category: "Movies", Country: "US", URL: tvLogosBase + "/united-states/hbo-2-us.png", Aliases: []string{"hbo 2", "hbo2"}},
	{ID: "showtime-us", Name: "Showtime", Category: "Movies", Country: "US", URL: tvLogosBase + "/united-states/showtime-us.png", Aliases: []string{"showtime", "sho"}},
	{ID: "starz-us", Name: "STARZ", Category: "Movies", Country: "US", URL: tvLogosBase + "/united-states/starz-us.png", Aliases: []string{"starz", "starz east"}},
	{ID: "cinemax-us", Name: "Cinemax", Category: "Movies", Country: "US", URL: tvLogosBase + "/united-states/cinemax-us.png", Aliases: []string{"cinemax", "moremax"}},
	{ID: "paramount-us", Name: "Paramount Network", Category: "Movies", Country: "US", URL: tvLogosBase + "/united-states/paramount-network-us.png", Aliases: []string{"paramount", "paramount network"}},

	// Documentary & Kids
	{ID: "discovery-us", Name: "Discovery Channel", Category: "Documentary", Country: "US", URL: tvLogosBase + "/united-states/discovery-channel-us.png", Aliases: []string{"discovery", "discovery channel"}},
	{ID: "natgeo-us", Name: "National Geographic", Category: "Documentary", Country: "US", URL: tvLogosBase + "/united-states/national-geographic-us.png", Aliases: []string{"national geographic", "natgeo", "nat geo"}},
	{ID: "history-us", Name: "History Channel", Category: "Documentary", Country: "US", URL: tvLogosBase + "/united-states/history-us.png", Aliases: []string{"history", "history channel"}},
	{ID: "hgtv-us", Name: "HGTV", Category: "Documentary", Country: "US", URL: tvLogosBase + "/united-states/hgtv-us.png", Aliases: []string{"hgtv"}},
	{ID: "food-network-us", Name: "Food Network", Category: "Documentary", Country: "US", URL: tvLogosBase + "/united-states/food-network-us.png", Aliases: []string{"food network"}},
	{ID: "disney-us", Name: "Disney Channel", Category: "Kids", Country: "US", URL: tvLogosBase + "/united-states/disney-channel-us.png", Aliases: []string{"disney", "disney channel"}},
	{ID: "nickelodeon-us", Name: "Nickelodeon", Category: "Kids", Country: "US", URL: tvLogosBase + "/united-states/nickelodeon-us.png", Aliases: []string{"nickelodeon", "nick"}},
	{ID: "cartoon-network-us", Name: "Cartoon Network", Category: "Kids", Country: "US", URL: tvLogosBase + "/united-states/cartoon-network-us.png", Aliases: []string{"cartoon network", "cn"}},
}

var logoNoiseRegex = regexp.MustCompile(`(?i)\b(us|usa|uk|ca|can|eu|hd|fhd|uhd|4k|sd|hevc|h265|60fps|raw|vip|east|west|backup|alt|live|ppv)\b`)
var logoPunctRegex = regexp.MustCompile(`[^a-z0-9\s]+`)

func normalizeForLogoMatch(name string) string {
	s := strings.ToLower(name)
	// Strip leading country prefixes like "US | " or "UK:"
	if idx := strings.IndexAny(s, "|:"); idx > 0 && idx <= 6 {
		s = s[idx+1:]
	}
	s = logoPunctRegex.ReplaceAllString(s, " ")
	s = logoNoiseRegex.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

func matchLogoCatalogWithCustom(channelName string, custom []LogoCatalogEntry) *LogoCatalogEntry {
	norm := normalizeForLogoMatch(channelName)
	rawLower := strings.ToLower(strings.Join(strings.Fields(logoPunctRegex.ReplaceAllString(channelName, " ")), " "))
	if norm == "" && rawLower == "" {
		return nil
	}

	combined := make([]LogoCatalogEntry, 0, len(custom)+len(builtinLogoCatalog))
	combined = append(combined, custom...)
	combined = append(combined, builtinLogoCatalog...)

	// Pass 1: exact match against normalized name or raw cleaned name
	for i := range combined {
		entry := &combined[i]
		for _, alias := range entry.Aliases {
			if norm == alias || rawLower == alias {
				return entry
			}
		}
	}

	// Pass 2: longest whole-word alias contained inside normalized name
	var best *LogoCatalogEntry
	bestLen := 0
	paddedNorm := " " + norm + " "
	paddedRaw := " " + rawLower + " "
	for i := range combined {
		entry := &combined[i]
		for _, alias := range entry.Aliases {
			if len(alias) < 3 {
				continue
			}
			needle := " " + alias + " "
			if (strings.Contains(paddedNorm, needle) || strings.Contains(paddedRaw, needle)) && len(alias) > bestLen {
				best = entry
				bestLen = len(alias)
			}
		}
	}
	return best
}

// handleLogoLibrary returns searchable entries from the built-in TV logo pack + locally uploaded logos.
func (s *Server) handleLogoLibrary(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	cat := strings.TrimSpace(r.URL.Query().Get("category"))

	all := make([]LogoCatalogEntry, 0, len(builtinLogoCatalog)+16)
	catSet := make(map[string]struct{})

	// Include user's locally uploaded logos first
	uploadDir := filepath.Join(s.logosDir, "uploads")
	if entries, err := os.ReadDir(uploadDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !allowedLogoExts[ext] {
				continue
			}
			all = append(all, LogoCatalogEntry{
				ID:       "upload-" + e.Name(),
				Name:     strings.TrimSuffix(e.Name(), ext),
				Category: "Uploaded",
				Country:  "LOCAL",
				URL:      "/api/v1/logos/uploads/" + e.Name(),
			})
			catSet["Uploaded"] = struct{}{}
		}
	}

	// Include user's imported custom logo packs (higher priority than built-in pack)
	for _, item := range s.loadCustomLogos(r.Context()) {
		all = append(all, item)
		catSet[item.Category] = struct{}{}
	}

	for _, item := range builtinLogoCatalog {
		all = append(all, item)
		catSet[item.Category] = struct{}{}
	}

	filtered := make([]LogoCatalogEntry, 0, len(all))
	for _, item := range all {
		if cat != "" && !strings.EqualFold(item.Category, cat) {
			continue
		}
		if q != "" {
			matched := strings.Contains(strings.ToLower(item.Name), q) ||
				strings.Contains(strings.ToLower(item.Category), q) ||
				strings.Contains(strings.ToLower(item.Country), q)
			if !matched {
				for _, a := range item.Aliases {
					if strings.Contains(a, q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		filtered = append(filtered, item)
	}

	categories := make([]string, 0, len(catSet))
	for c := range catSet {
		categories = append(categories, c)
	}
	sort.Strings(categories)

	writeJSON(w, http.StatusOK, map[string]any{
		"logos":      filtered,
		"categories": categories,
		"total":      len(filtered),
	})
}

// handleAutoMatchLayoutLogos automatically assigns crisp network logos from the built-in logo library
// to layout channels missing logos (or all channels when overwrite_existing = true).
func (s *Server) handleAutoMatchLayoutLogos(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	var req struct {
		OverwriteExisting bool `json:"overwrite_existing"`
		CacheLocally      bool `json:"cache_locally"`
	}
	_ = decodeJSON(r, &req)

	rows, err := s.pool.Query(r.Context(), `
		SELECT lc.id, lc.custom_name, COALESCE(lc.custom_logo_url, ''), COALESCE(pc.tvg_logo, '')
		FROM layout_channels lc
		JOIN provider_channels pc ON pc.id = lc.provider_channel_id
		WHERE lc.layout_id = $1
	`, layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to load layout channels")
		return
	}

	type chRow struct {
		id         uuid.UUID
		customName string
		customLogo string
		provLogo   string
	}
	var list []chRow
	for rows.Next() {
		var c chRow
		if rows.Scan(&c.id, &c.customName, &c.customLogo, &c.provLogo) == nil {
			list = append(list, c)
		}
	}
	rows.Close()

	customLogos := s.loadCustomLogos(r.Context())
	matched := 0
	skipped := 0
	for _, c := range list {
		if !req.OverwriteExisting && (c.customLogo != "" || c.provLogo != "") {
			skipped++
			continue
		}
		hit := matchLogoCatalogWithCustom(c.customName, customLogos)
		if hit == nil {
			continue
		}
		logoURL := hit.URL
		if req.CacheLocally && strings.HasPrefix(logoURL, "http") {
			logoURL = "/api/v1/logos/proxy?url=" + logoURL
		}
		if _, err := s.pool.Exec(r.Context(), `
			UPDATE layout_channels SET custom_logo_url = $2 WHERE id = $1 AND layout_id = $3
		`, c.id, logoURL, layoutID); err == nil {
			matched++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scanned": len(list),
		"matched": matched,
		"skipped": skipped,
	})
}
