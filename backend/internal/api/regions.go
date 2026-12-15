package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/layout"
)

// RegionOption describes a selectable US Region or US State preset for regional TV programming.
type RegionOption struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"` // region | state
	States        []string `json:"states"`
	Description   string   `json:"description"`
	SportsHint    string   `json:"sports_hint,omitempty"`
	IncludeRegex  string   `json:"include_regex"`
	SportsRegex   string   `json:"sports_regex,omitempty"`
}

type usStateMeta struct {
	Code        string
	Name        string
	SportsRegex string
}

var allUSStates = []usStateMeta{
	{"AL", "Alabama", ""},
	{"AK", "Alaska", ""},
	{"AZ", "Arizona", `\b(?:Arizona Sports|Bally Sports Arizona|FanDuel Sports.*Arizona)\b`},
	{"AR", "Arkansas", ""},
	{"CA", "California", `\b(?:Spectrum SportsNet|NBC Sports Bay Area|NBC Sports California|Bally Sports West|Bally Sports SoCal|FanDuel Sports.*West|FanDuel Sports.*SoCal)\b`},
	{"CO", "Colorado", `\b(?:Altitude Sports)\b`},
	{"CT", "Connecticut", `\b(?:NESN|SNY|YES Network|MSG|MSGSN)\b`},
	{"DE", "Delaware", `\b(?:NBC Sports Philadelphia)\b`},
	{"DC", "Washington, D.C.", `\b(?:MASN|Monumental Sports|NBC Sports Washington)\b`},
	{"FL", "Florida", `\b(?:Bally Sports Sun|Bally Sports Florida|FanDuel Sports.*Sun|FanDuel Sports.*Florida|Spectrum Bay News)\b`},
	{"GA", "Georgia", `\b(?:Bally Sports South|Bally Sports Southeast|FanDuel Sports.*South)\b`},
	{"HI", "Hawaii", ""},
	{"ID", "Idaho", ""},
	{"IL", "Illinois", `\b(?:Marquee Sports|CHSN|Chicago Sports Network|NBC Sports Chicago)\b`},
	{"IN", "Indiana", `\b(?:Bally Sports Indiana|FanDuel Sports.*Indiana)\b`},
	{"IA", "Iowa", ""},
	{"KS", "Kansas", `\b(?:Bally Sports Kansas City|FanDuel Sports.*Kansas)\b`},
	{"KY", "Kentucky", ""},
	{"LA", "Louisiana", `\b(?:Gulf Coast Sports|Bally Sports New Orleans)\b`},
	{"ME", "Maine", `\b(?:NESN|NBC Sports Boston)\b`},
	{"MD", "Maryland", `\b(?:MASN|Monumental Sports|NBC Sports Washington)\b`},
	{"MA", "Massachusetts", `\b(?:NESN|NBC Sports Boston)\b`},
	{"MI", "Michigan", `\b(?:Bally Sports Detroit|FanDuel Sports.*Detroit)\b`},
	{"MN", "Minnesota", `\b(?:Bally Sports North|FanDuel Sports.*North)\b`},
	{"MS", "Mississippi", ""},
	{"MO", "Missouri", `\b(?:Bally Sports Midwest|FanDuel Sports.*Midwest)\b`},
	{"MT", "Montana", ""},
	{"NE", "Nebraska", ""},
	{"NV", "Nevada", ""},
	{"NH", "New Hampshire", `\b(?:NESN|NBC Sports Boston)\b`},
	{"NJ", "New Jersey", `\b(?:MSG|MSGSN|SNY|YES Network|NBC Sports Philadelphia|News 12)\b`},
	{"NM", "New Mexico", ""},
	{"NY", "New York", `\b(?:MSG|MSGSN|SNY|YES Network|NY1|News 12|PIX\s*11)\b`},
	{"NC", "North Carolina", `\b(?:Bally Sports South|FanDuel Sports.*South)\b`},
	{"ND", "North Dakota", ""},
	{"OH", "Ohio", `\b(?:Bally Sports Ohio|Bally Sports Great Lakes|FanDuel Sports.*Ohio)\b`},
	{"OK", "Oklahoma", `\b(?:Bally Sports Oklahoma|FanDuel Sports.*Oklahoma)\b`},
	{"OR", "Oregon", `\b(?:ROOT Sports)\b`},
	{"PA", "Pennsylvania", `\b(?:NBC Sports Philadelphia|SportsNet Pittsburgh)\b`},
	{"RI", "Rhode Island", `\b(?:NESN|NBC Sports Boston)\b`},
	{"SC", "South Carolina", `\b(?:Bally Sports South|FanDuel Sports.*South)\b`},
	{"SD", "South Dakota", ""},
	{"TN", "Tennessee", `\b(?:Bally Sports South|FanDuel Sports.*South)\b`},
	{"TX", "Texas", `\b(?:Space City Home Network|Bally Sports Southwest|FanDuel Sports.*Southwest|Longhorn Network)\b`},
	{"UT", "Utah", `\b(?:Utah Jazz|KJZZ)\b`},
	{"VT", "Vermont", `\b(?:NESN|NBC Sports Boston)\b`},
	{"VA", "Virginia", `\b(?:MASN|Monumental Sports|NBC Sports Washington)\b`},
	{"WA", "Washington", `\b(?:ROOT Sports)\b`},
	{"WV", "West Virginia", `\b(?:SportsNet Pittsburgh)\b`},
	{"WI", "Wisconsin", `\b(?:Bally Sports Wisconsin|FanDuel Sports.*Wisconsin)\b`},
	{"WY", "Wyoming", ""},
}

var stateMetaByCode = func() map[string]usStateMeta {
	m := make(map[string]usStateMeta, len(allUSStates))
	for _, st := range allUSStates {
		m[st.Code] = st
	}
	return m
}()

func buildStatesIncludeRegex(codes []string) string {
	cleanCodes := make([]string, 0, len(codes))
	fullNames := make([]string, 0, len(codes))
	seen := make(map[string]struct{}, len(codes))
	for _, c := range codes {
		up := strings.ToUpper(strings.TrimSpace(c))
		if up == "" {
			continue
		}
		if _, dup := seen[up]; dup {
			continue
		}
		if meta, ok := stateMetaByCode[up]; ok {
			seen[up] = struct{}{}
			cleanCodes = append(cleanCodes, up)
			fullNames = append(fullNames, regexp.QuoteMeta(meta.Name))
		}
	}
	if len(cleanCodes) == 0 {
		return ""
	}
	codeAlt := strings.Join(cleanCodes, "|")
	nameAlt := strings.Join(fullNames, "|")
	// Matches:
	//  - "NY | New York | ABC 7 WABC" or "CT | Hartford | CBS 3"
	//  - "USA: NY | ..." or "US: NJ - ..."
	//  - "NY | NYC-Paterson, NJ | Univision 41"
	//  - "USA: SPECTRUM NEWS - (NEW YORK) ROCHESTER" or "New Jersey PBS"
	return fmt.Sprintf(`(?i)(?:^(?:(?:US|USA)\s*[\|:\-]\s*)?(?:%s)\s*[\|:\-]|,\s*(?:%s)\b|\((?:%s)\)|spectrum\s+news.*(?:%s))`,
		codeAlt, codeAlt, nameAlt, nameAlt)
}

func buildStatesSportsRegex(codes []string) string {
	parts := make([]string, 0)
	seen := make(map[string]struct{})
	for _, c := range codes {
		up := strings.ToUpper(strings.TrimSpace(c))
		if meta, ok := stateMetaByCode[up]; ok && meta.SportsRegex != "" {
			if _, dup := seen[meta.SportsRegex]; !dup {
				seen[meta.SportsRegex] = struct{}{}
				parts = append(parts, meta.SportsRegex)
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "(?i)(?:" + strings.Join(parts, "|") + ")"
}

var builtInRegions = func() []RegionOption {
	regions := []RegionOption{
		{
			ID:           "tristate",
			Name:         "Tri-State Area (NY, NJ, CT)",
			Kind:         "region",
			States:       []string{"NY", "NJ", "CT"},
			Description:  "New York, New Jersey & Connecticut local ABC/CBS/FOX/NBC/CW/PBS stations + NYC area feeds",
			SportsHint:   "MSG, MSGSN, SNY, YES Network, NY1, News 12",
			IncludeRegex: buildStatesIncludeRegex([]string{"NY", "NJ", "CT"}),
			SportsRegex:  `(?i)\b(?:MSG(?:\s*2|\s*Plus|\s*Zone)?|MSGSN2?|SNY|YES\s+Network|NY1|News\s*12)\b`,
		},
		{
			ID:           "east_coast",
			Name:         "East Coast (ME to FL)",
			Kind:         "region",
			States:       []string{"ME", "NH", "VT", "MA", "RI", "CT", "NY", "NJ", "PA", "DE", "MD", "DC", "VA", "NC", "SC", "GA", "FL"},
			Description:  "All 17 East Coast states & D.C. local broadcast networks (Eastern Time)",
			SportsHint:   "MSG, SNY, YES, NESN, MASN, NBC Sports Boston/Philly/DC, FanDuel/Bally South & Sun",
			IncludeRegex: buildStatesIncludeRegex([]string{"ME", "NH", "VT", "MA", "RI", "CT", "NY", "NJ", "PA", "DE", "MD", "DC", "VA", "NC", "SC", "GA", "FL"}),
			SportsRegex:  buildStatesSportsRegex([]string{"ME", "MA", "CT", "NY", "NJ", "PA", "MD", "DC", "FL", "GA"}),
		},
		{
			ID:           "northeast",
			Name:         "Northeast & New England",
			Kind:         "region",
			States:       []string{"ME", "NH", "VT", "MA", "RI", "CT", "NY", "NJ", "PA"},
			Description:  "New England + NY, NJ & Pennsylvania local stations",
			SportsHint:   "NESN, NBC Sports Boston/Philly, MSG, SNY, YES, SportsNet Pittsburgh",
			IncludeRegex: buildStatesIncludeRegex([]string{"ME", "NH", "VT", "MA", "RI", "CT", "NY", "NJ", "PA"}),
			SportsRegex:  buildStatesSportsRegex([]string{"MA", "CT", "NY", "NJ", "PA"}),
		},
		{
			ID:           "midwest",
			Name:         "Midwest",
			Kind:         "region",
			States:       []string{"IL", "IN", "IA", "KS", "MI", "MN", "MO", "NE", "ND", "OH", "SD", "WI"},
			Description:  "Great Lakes & Plains local stations (Chicago, Detroit, Ohio, Minnesota, Missouri, etc.)",
			SportsHint:   "Marquee Sports, CHSN, FanDuel/Bally Detroit, Ohio, North, Midwest, Wisconsin",
			IncludeRegex: buildStatesIncludeRegex([]string{"IL", "IN", "IA", "KS", "MI", "MN", "MO", "NE", "ND", "OH", "SD", "WI"}),
			SportsRegex:  buildStatesSportsRegex([]string{"IL", "IN", "MI", "MN", "MO", "OH", "WI"}),
		},
		{
			ID:           "south",
			Name:         "South & Southeast",
			Kind:         "region",
			States:       []string{"AL", "AR", "DE", "FL", "GA", "KY", "LA", "MD", "MS", "NC", "OK", "SC", "TN", "TX", "VA", "WV", "DC"},
			Description:  "Southern US local stations (Florida, Georgia, Texas, Carolinas, Tennessee, DC/VA)",
			SportsHint:   "FanDuel/Bally South, Sun, Southwest, Space City Home Network, MASN",
			IncludeRegex: buildStatesIncludeRegex([]string{"AL", "AR", "DE", "FL", "GA", "KY", "LA", "MD", "MS", "NC", "OK", "SC", "TN", "TX", "VA", "WV", "DC"}),
			SportsRegex:  buildStatesSportsRegex([]string{"FL", "GA", "TX", "MD", "LA", "OK"}),
		},
		{
			ID:           "west_coast",
			Name:         "West Coast & Mountain",
			Kind:         "region",
			States:       []string{"CA", "OR", "WA", "NV", "AZ", "CO", "UT", "ID", "MT", "WY", "NM", "AK", "HI"},
			Description:  "Pacific & Mountain Time local stations (California, Washington, Oregon, Arizona, Colorado, Nevada)",
			SportsHint:   "Spectrum SportsNet, NBC Sports Bay Area/CA, ROOT Sports, Altitude Sports",
			IncludeRegex: buildStatesIncludeRegex([]string{"CA", "OR", "WA", "NV", "AZ", "CO", "UT", "ID", "MT", "WY", "NM", "AK", "HI"}),
			SportsRegex:  buildStatesSportsRegex([]string{"CA", "WA", "CO", "AZ", "UT"}),
		},
	}

	for _, st := range allUSStates {
		regions = append(regions, RegionOption{
			ID:           "state_" + strings.ToLower(st.Code),
			Name:         fmt.Sprintf("%s (%s)", st.Name, st.Code),
			Kind:         "state",
			States:       []string{st.Code},
			Description:  fmt.Sprintf("All local ABC, CBS, FOX, NBC, CW & PBS stations in %s", st.Name),
			IncludeRegex: buildStatesIncludeRegex([]string{st.Code}),
			SportsRegex:  st.SportsRegex,
		})
	}
	return regions
}()

var regionByID = func() map[string]RegionOption {
	m := make(map[string]RegionOption, len(builtInRegions))
	for _, r := range builtInRegions {
		m[r.ID] = r
	}
	return m
}()

// handleListRegions returns all built-in US Regions (Tri-State, East Coast, etc.) and all 50 US States + DC.
func (s *Server) handleListRegions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"regions": builtInRegions,
	})
}

type createRegionalGroupRequest struct {
	RegionID              string   `json:"region_id"`              // e.g. "tristate", "east_coast", "state_ny"
	States                []string `json:"states"`                 // optional custom list e.g. ["NY","NJ","CT"]
	SourceID              string   `json:"source_id"`              // optional filter to one source UUID
	GroupName             string   `json:"group_name"`             // optional custom group title
	StartingNumber        *int     `json:"starting_number"`        // optional starting channel number (e.g. 2)
	IncludeLocals         *bool    `json:"include_locals"`         // default true
	IncludeRegionalSports bool     `json:"include_regional_sports"`
	AutoMapEPG            *bool    `json:"auto_map_epg"`           // default true
	DryRun                bool     `json:"dry_run"`
}

// handleCreateRegionalGroup previews or creates an auto-syncing Regional/State local broadcast group
// (and optionally adds matching regional sports networks) in one click.
func (s *Server) handleCreateRegionalGroup(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}

	var req createRegionalGroupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}

	var (
		resolvedName string
		states       []string
		includeRegex string
		sportsRegex  string
	)
	if len(req.States) > 0 {
		for _, st := range req.States {
			up := strings.ToUpper(strings.TrimSpace(st))
			if _, ok := stateMetaByCode[up]; ok {
				states = append(states, up)
			}
		}
		if len(states) == 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "no valid US state codes provided")
			return
		}
		resolvedName = fmt.Sprintf("Local TV (%s)", strings.Join(states, "/"))
		includeRegex = buildStatesIncludeRegex(states)
		sportsRegex = buildStatesSportsRegex(states)
	} else {
		opt, ok := regionByID[strings.ToLower(strings.TrimSpace(req.RegionID))]
		if !ok {
			writeError(w, http.StatusBadRequest, "validation_error", "invalid region_id (use e.g. tristate, east_coast, state_ny)")
			return
		}
		resolvedName = opt.Name + " Local TV"
		if opt.ID == "tristate" {
			resolvedName = "Tri-State Local TV (NY/NJ/CT)"
		}
		states = opt.States
		includeRegex = opt.IncludeRegex
		sportsRegex = opt.SportsRegex
	}

	groupName := strings.TrimSpace(req.GroupName)
	if groupName == "" {
		groupName = resolvedName
	}

	includeLocals := true
	if req.IncludeLocals != nil {
		includeLocals = *req.IncludeLocals
	}
	autoMapEPG := true
	if req.AutoMapEPG != nil {
		autoMapEPG = *req.AutoMapEPG
	}

	var sourceFilter *uuid.UUID
	if strings.TrimSpace(req.SourceID) != "" {
		sid, err := uuid.Parse(strings.TrimSpace(req.SourceID))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_source_id", "invalid source_id")
			return
		}
		sourceFilter = &sid
	}

	ctx := r.Context()

	// 1. Discover local broadcast categories across configured IPTV sources (ABC, CBS, FOX, NBC, CW, PBS, Spectrum, Local)
	catRows, err := s.pool.Query(ctx, `
		SELECT id, name
		FROM provider_categories
		WHERE category_type = 'live'
		  AND is_active = TRUE
		  AND ($1::uuid IS NULL OR source_id = $1)
		  AND (
		      name ~* '(?:^|\b)(?:local|locals|abc|cbs|fox|nbc|cw|pbs|spectrum)(?:\b|$)'
		  )
		  AND name !~* '(?:fox\s+one|fox\s+sports|nbc\s+sports|cbs\s+sports|24/7|latino|latin)'
		ORDER BY name ASC
	`, sourceFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to query local provider categories")
		return
	}
	linkedCatIDs := make([]uuid.UUID, 0)
	linkedCatNames := make([]string, 0)
	for catRows.Next() {
		var cid uuid.UUID
		var cname string
		if catRows.Scan(&cid, &cname) == nil {
			linkedCatIDs = append(linkedCatIDs, cid)
			linkedCatNames = append(linkedCatNames, cname)
		}
	}
	catRows.Close()

	// 2. Preview matching local stations using Go regexp (same engine as AutoSyncLayout)
	reInclude, err := regexp.Compile(includeRegex)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "regex_error", "failed to compile region regex")
		return
	}

	type matchedChannel struct {
		ID       uuid.UUID `json:"id"`
		RawName  string    `json:"raw_name"`
		Category string    `json:"category"`
		Kind     string    `json:"kind"` // local | regional_sports
	}
	matchedLocals := make([]matchedChannel, 0)
	if includeLocals && len(linkedCatIDs) > 0 {
		chRows, qErr := s.pool.Query(ctx, `
			SELECT pc.id, pc.raw_name, COALESCE(cat.name, '')
			FROM provider_channels pc
			LEFT JOIN provider_categories cat ON cat.id = pc.category_id
			WHERE pc.is_active = TRUE
			  AND pc.category_id = ANY($1)
			ORDER BY pc.raw_name ASC
		`, linkedCatIDs)
		if qErr == nil {
			for chRows.Next() {
				var mc matchedChannel
				if chRows.Scan(&mc.ID, &mc.RawName, &mc.Category) == nil {
					if reInclude.MatchString(mc.RawName) {
						mc.Kind = "local"
						matchedLocals = append(matchedLocals, mc)
					}
				}
			}
			chRows.Close()
		}
	}

	// 3. Optionally find matching regional sports networks (MSG, SNY, YES, NESN, MASN, etc.)
	matchedSports := make([]matchedChannel, 0)
	if req.IncludeRegionalSports && sportsRegex != "" {
		if reSports, sErr := regexp.Compile(sportsRegex); sErr == nil {
			spRows, qErr := s.pool.Query(ctx, `
				SELECT pc.id, pc.raw_name, COALESCE(cat.name, '')
				FROM provider_channels pc
				LEFT JOIN provider_categories cat ON cat.id = pc.category_id
				WHERE pc.is_active = TRUE
				  AND ($1::uuid IS NULL OR pc.source_id = $1)
				  AND COALESCE(cat.name, '') ~* '(?:sports|news|entertainment)'
				  AND COALESCE(cat.name, '') !~* '(?:24/7|nfhs|flo\s|ncaa|replay|uk\s*\||ca\s*\||de\s*\|)'
				ORDER BY pc.raw_name ASC
			`, sourceFilter)
			if qErr == nil {
				seenIDs := make(map[uuid.UUID]struct{}, len(matchedLocals))
				for _, m := range matchedLocals {
					seenIDs[m.ID] = struct{}{}
				}
				for spRows.Next() {
					var mc matchedChannel
					if spRows.Scan(&mc.ID, &mc.RawName, &mc.Category) == nil {
						if _, dup := seenIDs[mc.ID]; dup {
							continue
						}
						if reSports.MatchString(mc.RawName) {
							seenIDs[mc.ID] = struct{}{}
							mc.Kind = "regional_sports"
							matchedSports = append(matchedSports, mc)
						}
					}
				}
				spRows.Close()
			}
		}
	}

	sample := make([]matchedChannel, 0, 25)
	for i := 0; i < len(matchedLocals) && len(sample) < 20; i++ {
		sample = append(sample, matchedLocals[i])
	}
	for i := 0; i < len(matchedSports) && len(sample) < 25; i++ {
		sample = append(sample, matchedSports[i])
	}

	if req.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{
			"dry_run":                true,
			"group_name":             groupName,
			"states":                 states,
			"include_regex":          includeRegex,
			"linked_categories":      linkedCatNames,
			"local_channels_found":   len(matchedLocals),
			"regional_sports_found":  len(matchedSports),
			"total_channels_found":   len(matchedLocals) + len(matchedSports),
			"sample":                 sample,
		})
		return
	}

	// 4. Create the custom group with auto_sync_enabled + sync_include_regex
	startNum := req.StartingNumber
	if startNum == nil {
		n := 2
		startNum = &n
	}
	grp, err := s.layoutSvc.CreateGroup(ctx, layoutID, groupName, startNum)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create regional group")
		return
	}

	autoSync := includeLocals && len(linkedCatIDs) > 0
	rules := []layout.FormatRule{
		{Type: "regex_replace", Find: `^(?:US|USA)\s*[\|:\-]\s*`, Replacement: ""},
		{Type: "trim"},
	}
	rawRulesBytes, _ := json.Marshal(rules)
	rawRules := json.RawMessage(rawRulesBytes)
	if _, err := s.layoutSvc.UpdateGroup(ctx, layoutID, grp.ID, layout.GroupUpdate{
		AutoSyncEnabled:    &autoSync,
		LinkedCategoryIDs:  &linkedCatIDs,
		SyncIncludeRegex:   &includeRegex,
		DefaultFormatRules: &rawRules,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to configure regional auto-sync rules")
		return
	}

	// 5. Run Auto-Sync to insert matching local channels cleanly
	autoSyncStats, err := s.layoutSvc.RunAutoSyncForLayout(ctx, layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sync_error", fmt.Sprintf("auto-sync failed: %v", err))
		return
	}

	// 6. Also add matched regional sports networks directly into the group
	sportsAdded := 0
	if len(matchedSports) > 0 {
		spIDs := make([]uuid.UUID, 0, len(matchedSports))
		for _, sp := range matchedSports {
			spIDs = append(spIDs, sp.ID)
		}
		if added, addErr := s.layoutSvc.BulkAddChannels(ctx, layoutID, grp.ID, spIDs); addErr == nil {
			sportsAdded = added
			// Clean "USA: " prefix on added regional sports channels too
			_, _ = s.pool.Exec(ctx, `
				UPDATE layout_channels
				SET custom_name = regexp_replace(custom_name, '^(?:US|USA)\s*[\|:\-]\s*', '', 'i')
				WHERE layout_group_id = $1
			`, grp.ID)
		}
	}

	// 7. Auto-map EPG so local stations immediately show local news & primetime schedules
	var epgMapped int
	if autoMapEPG && s.epgSvc != nil {
		if mStats, mErr := s.epgSvc.AutoMapLayout(ctx, layoutID, false); mErr == nil && mStats != nil {
			epgMapped = mStats.MatchedExactID + mStats.MatchedNormalized + mStats.MatchedFuzzy
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"dry_run":               false,
		"group":                 grp,
		"group_name":            groupName,
		"states":                states,
		"include_regex":         includeRegex,
		"linked_categories":     linkedCatNames,
		"local_channels_added":  autoSyncStats.ChannelsAdded,
		"regional_sports_added": sportsAdded,
		"total_channels_added":  autoSyncStats.ChannelsAdded + sportsAdded,
		"epg_newly_mapped":      epgMapped,
		"sample":                sample,
	})
}
