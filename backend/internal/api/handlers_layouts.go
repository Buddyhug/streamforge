package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/streamforge/backend/internal/layout"
)

func (s *Server) handleListLayouts(w http.ResponseWriter, r *http.Request) {
	items, err := s.layoutSvc.ListLayouts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list layouts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"layouts": items})
}

func (s *Server) handleCreateLayout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string  `json:"name"`
		Description   *string `json:"description"`
		EPGDaysPast   int     `json:"epg_days_past"`
		EPGDaysFuture int     `json:"epg_days_future"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "name is required")
		return
	}
	item, err := s.layoutSvc.CreateLayout(r.Context(), req.Name, req.Description, req.EPGDaysPast, req.EPGDaysFuture)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create layout")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdateLayout(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req layout.LayoutUpdate
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	item, err := s.layoutSvc.UpdateLayout(r.Context(), id, req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to update layout")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteLayout(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	if err := s.layoutSvc.DeleteLayout(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete layout")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleCloneLayout(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = decodeJSON(r, &req)
	cloned, err := s.layoutSvc.CloneLayout(r.Context(), id, strings.TrimSpace(req.Name))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "clone_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, cloned)
}

func (s *Server) handleExportLayoutBackup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	bundle, err := s.layoutSvc.ExportBackup(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "backup_failed", err.Error())
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="layout-backup-%s.json"`, id.String()[:8]))
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleRestoreLayoutBackup(w http.ResponseWriter, r *http.Request) {
	var bundle layout.BackupBundle
	if err := decodeJSON(r, &bundle); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON backup bundle")
		return
	}
	restored, chCount, err := s.layoutSvc.RestoreBackup(r.Context(), bundle)
	if err != nil {
		writeError(w, http.StatusBadRequest, "restore_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"layout":            restored,
		"channels_restored": chCount,
	})
}

func (s *Server) handleListLayoutGroups(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	groups, err := s.layoutSvc.ListGroups(r.Context(), layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list groups")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleCreateLayoutGroup(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		Name           string `json:"name"`
		StartingNumber *int   `json:"starting_number"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "name is required")
		return
	}
	g, err := s.layoutSvc.CreateGroup(r.Context(), layoutID, req.Name, req.StartingNumber)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to create group")
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleUpdateLayoutGroup(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	groupID, err := uuid.Parse(chi.URLParam(r, "groupId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid group id")
		return
	}
	var req layout.GroupUpdate
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	g, err := s.layoutSvc.UpdateGroup(r.Context(), layoutID, groupID, req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to update group")
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleDeleteLayoutGroup(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	groupID, err := uuid.Parse(chi.URLParam(r, "groupId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid group id")
		return
	}
	if err := s.layoutSvc.DeleteGroup(r.Context(), layoutID, groupID); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete group")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleClearGroupExclusions(w http.ResponseWriter, r *http.Request) {
	groupID, err := uuid.Parse(chi.URLParam(r, "groupId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid group id")
		return
	}
	cleared, err := s.layoutSvc.ClearGroupExclusions(r.Context(), groupID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to clear exclusions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": cleared})
}

func (s *Server) handleReorderLayoutGroups(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		GroupIDs []uuid.UUID `json:"group_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if err := s.layoutSvc.ReorderGroups(r.Context(), layoutID, req.GroupIDs); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to reorder groups")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reordered": true})
}

func (s *Server) handleMergeLayoutGroups(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		SourceGroupIDs []uuid.UUID `json:"source_group_ids"`
		TargetGroupID  uuid.UUID   `json:"target_group_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	moved, err := s.layoutSvc.MergeGroups(r.Context(), layoutID, req.SourceGroupIDs, req.TargetGroupID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "merge_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": moved})
}

func (s *Server) handleListLayoutChannels(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var groupID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("group_id")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_id", "invalid group_id")
			return
		}
		groupID = &parsed
	}
	var hiddenFilter *bool
	if rawH := strings.TrimSpace(r.URL.Query().Get("hidden")); rawH != "" {
		b := rawH == "true"
		hiddenFilter = &b
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	channels, err := s.layoutSvc.ListChannels(r.Context(), layoutID, groupID, q, hiddenFilter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to list layout channels")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels})
}

func (s *Server) handleBulkAddLayoutChannels(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		GroupID            uuid.UUID   `json:"group_id"`
		ProviderChannelIDs []uuid.UUID `json:"provider_channel_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if req.GroupID == uuid.Nil || len(req.ProviderChannelIDs) == 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "group_id and provider_channel_ids are required")
		return
	}
	added, err := s.layoutSvc.BulkAddChannels(r.Context(), layoutID, req.GroupID, req.ProviderChannelIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to add channels to layout")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"added": added})
}

func (s *Server) handleDuplicateLayoutChannels(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		ChannelIDs    []uuid.UUID `json:"channel_ids"`
		TargetGroupID uuid.UUID   `json:"target_group_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	duplicated, err := s.layoutSvc.DuplicateChannels(r.Context(), layoutID, req.ChannelIDs, req.TargetGroupID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "duplicate_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"duplicated": duplicated})
}

func (s *Server) handleBulkEditLayoutChannels(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req layout.BulkEditRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	result, err := s.layoutSvc.BulkEditChannels(r.Context(), layoutID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bulk_edit_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRunLayoutAutoSync(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	stats, err := s.layoutSvc.RunAutoSyncForLayout(r.Context(), layoutID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "auto_sync_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleAutoMapLayoutEPG(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		OverwriteUnlocked bool `json:"overwrite_unlocked"`
	}
	_ = decodeJSON(r, &req)

	stats, err := s.epgSvc.AutoMapLayout(r.Context(), layoutID, req.OverwriteUnlocked)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "auto_map_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleUpdateLayoutChannel(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	channelID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid channel id")
		return
	}
	var req layout.ChannelUpdate
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if err := s.layoutSvc.UpdateChannel(r.Context(), layoutID, channelID, req); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to update channel")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (s *Server) handleReorderLayoutChannels(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	var req struct {
		GroupID    uuid.UUID   `json:"group_id"`
		ChannelIDs []uuid.UUID `json:"channel_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	if err := s.layoutSvc.ReorderChannels(r.Context(), layoutID, req.GroupID, req.ChannelIDs); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to reorder channels")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reordered": true})
}

func (s *Server) handleDeleteLayoutChannel(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	channelID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid channel id")
		return
	}
	if err := s.layoutSvc.DeleteChannel(r.Context(), layoutID, channelID); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", "failed to delete channel")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleExportLayoutM3U(w http.ResponseWriter, r *http.Request) {
	layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
		return
	}
	claims := claimsFromContext(r.Context())
	var userID *uuid.UUID
	if claims != nil && claims.Role != "admin" {
		// Non-admin users may only export layouts assigned to them, strictly using their own credentials.
		var assigned bool
		_ = s.pool.QueryRow(r.Context(), `
			SELECT EXISTS(SELECT 1 FROM user_layouts WHERE user_id = $1 AND layout_id = $2)
		`, claims.UserID, layoutID).Scan(&assigned)
		if !assigned {
			writeError(w, http.StatusForbidden, "forbidden", "you are not assigned to this layout")
			return
		}
		uid := claims.UserID
		userID = &uid
	} else if rawUID := strings.TrimSpace(r.URL.Query().Get("user_id")); rawUID != "" {
		parsed, err := uuid.Parse(rawUID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_id", "invalid user_id")
			return
		}
		userID = &parsed
	}
	w.Header().Set("Content-Type", "application/x-mpegURL; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="layout-%s.m3u8"`, layoutID.String()[:8]))
	if _, err := s.exportSvc.StreamLayoutM3UForUser(r.Context(), layoutID, userID, w); err != nil {
		return
	}
}

func (s *Server) handleExportLayoutXMLTV(useGzip bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		layoutID, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_id", "invalid layout id")
			return
		}
		claims := claimsFromContext(r.Context())
		if claims != nil && claims.Role != "admin" {
			var assigned bool
			_ = s.pool.QueryRow(r.Context(), `
				SELECT EXISTS(SELECT 1 FROM user_layouts WHERE user_id = $1 AND layout_id = $2)
			`, claims.UserID, layoutID).Scan(&assigned)
			if !assigned {
				writeError(w, http.StatusForbidden, "forbidden", "you are not assigned to this layout")
				return
			}
		}
		if useGzip {
			w.Header().Set("Content-Type", "application/gzip")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="guide-%s.xml.gz"`, layoutID.String()[:8]))
		} else {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="guide-%s.xml"`, layoutID.String()[:8]))
		}
		if _, _, err := s.exportSvc.StreamLayoutXMLTV(r.Context(), layoutID, w, useGzip); err != nil {
			return
		}
	}
}
