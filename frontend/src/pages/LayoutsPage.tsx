import { FormEvent, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useVirtualizer } from '@tanstack/react-virtual';
import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core';
import {
  SortableContext,
  arrayMove,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import {
  Activity,
  Award,
  Copy,
  Download,
  Eye,
  EyeOff,
  FolderPlus,
  GitMerge,
  GripVertical,
  HeartPulse,
  Image as ImageIcon,
  Layers,
  Link2,
  MapPin,
  Play,
  Plus,
  RefreshCw,
  Search,
  Settings,
  Shield,
  Sparkles,
  Trash2,
  Trophy,
  Upload,
  Wand2,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import type { LayoutChannel, LayoutGroup } from '../types/api';
import { BulkEditModal } from '../components/bulk/BulkEditModal';
import { LayoutSettingsModal } from '../components/epg/LayoutSettingsModal';
import { GroupAutoSyncModal } from '../components/epg/GroupAutoSyncModal';
import { ChannelLogoModal } from '../components/epg/ChannelLogoModal';
import { ChannelBackupModal } from '../components/epg/ChannelBackupModal';
import { AutoFailoverModal } from '../components/epg/AutoFailoverModal';
import { EPGHealthModal } from '../components/epg/EPGHealthModal';
import { QualityDeduplicateModal } from '../components/epg/QualityDeduplicateModal';
import { RegionalGroupModal } from '../components/epg/RegionalGroupModal';
import { ChannelPlayerModal } from '../components/player/ChannelPlayerModal';

interface SortableGroupItemProps {
  group: LayoutGroup;
  selected: boolean;
  onSelect: () => void;
  onToggleHide: () => void;
  onConfigureSync: () => void;
  onDelete: () => void;
}

function SortableGroupItem({
  group,
  selected,
  onSelect,
  onToggleHide,
  onConfigureSync,
  onDelete,
}: SortableGroupItemProps) {
  const { attributes, listeners, setNodeRef, transform, transition } = useSortable({ id: group.id });
  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  return (
    <div
      ref={setNodeRef}
      style={style}
      className={`flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs ${
        selected
          ? 'bg-indigo-600/20 text-white border border-indigo-500/40'
          : 'text-slate-300 hover:bg-slate-800/60'
      }`}
    >
      <button
        type="button"
        {...attributes}
        {...listeners}
        className="cursor-grab active:cursor-grabbing p-0.5 text-slate-600 hover:text-slate-300"
        title="Drag to reorder group"
      >
        <GripVertical className="w-3.5 h-3.5" />
      </button>
      <button
        type="button"
        onClick={onSelect}
        className={`flex-1 text-left truncate ${group.is_hidden ? 'line-through text-slate-500' : ''}`}
      >
        {group.name} <span className="text-slate-500">({group.channel_count})</span>
      </button>
      <button
        type="button"
        onClick={onConfigureSync}
        className={`p-0.5 ${
          group.auto_sync_enabled ? 'text-emerald-400' : 'text-slate-500 hover:text-emerald-300'
        }`}
        title={group.auto_sync_enabled ? 'Auto-sync enabled (configure)' : 'Configure group / auto-sync'}
      >
        <Link2 className="w-3.5 h-3.5" />
      </button>
      <button
        type="button"
        onClick={onToggleHide}
        className="p-0.5 text-slate-500 hover:text-amber-300"
        title={group.is_hidden ? 'Unhide group' : 'Hide group'}
      >
        {group.is_hidden ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
      </button>
      <button
        type="button"
        onClick={onDelete}
        className="p-0.5 text-slate-500 hover:text-rose-400"
        title="Delete group"
      >
        <Trash2 className="w-3.5 h-3.5" />
      </button>
    </div>
  );
}

interface SortableChannelRowProps {
  channel: LayoutChannel;
  virtualStart: number;
  virtualSize: number;
  canDrag: boolean;
  checked: boolean;
  isEditing: boolean;
  editingName: string;
  onToggleSelect: () => void;
  onStartEdit: () => void;
  onEditChange: (v: string) => void;
  onCommitEdit: () => void;
  onCancelEdit: () => void;
  onChangeNumber: (num: number | null) => void;
  onChangeOffset: (offset: number) => void;
  onOpenLogo: () => void;
  onOpenEPG: () => void;
  onOpenBackup: () => void;
  onPlayPreview: () => void;
  onToggleHide: () => void;
  onDelete: () => void;
}

function SortableChannelRow({
  channel,
  virtualStart,
  virtualSize,
  canDrag,
  checked,
  isEditing,
  editingName,
  onToggleSelect,
  onStartEdit,
  onEditChange,
  onCommitEdit,
  onCancelEdit,
  onChangeNumber,
  onChangeOffset,
  onOpenLogo,
  onOpenEPG,
  onOpenBackup,
  onPlayPreview,
  onToggleHide,
  onDelete,
}: SortableChannelRowProps) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: channel.id,
    disabled: !canDrag,
  });

  const combinedTransform = transform
    ? `translateY(${virtualStart}px) ${CSS.Transform.toString(transform)}`
    : `translateY(${virtualStart}px)`;

  const logoSrc = channel.custom_logo_url || channel.provider_logo_url || '';

  return (
    <div
      ref={setNodeRef}
      style={{
        position: 'absolute',
        top: 0,
        left: 0,
        width: '100%',
        height: `${virtualSize}px`,
        transform: combinedTransform,
        transition,
        zIndex: isDragging ? 30 : 1,
      }}
      className={`grid grid-cols-12 items-center gap-1.5 px-2.5 border-b border-slate-900 text-xs ${
        isDragging ? 'bg-slate-800 shadow-lg' : 'bg-slate-950 hover:bg-slate-900/60'
      } ${channel.is_hidden ? 'opacity-50' : ''}`}
    >
      <div className="col-span-3 flex items-center gap-1.5 min-w-0">
        <input type="checkbox" checked={checked} onChange={onToggleSelect} />
        {canDrag && (
          <button
            type="button"
            {...attributes}
            {...listeners}
            className="cursor-grab active:cursor-grabbing text-slate-600 hover:text-slate-300"
            title="Drag to reorder channel"
          >
            <GripVertical className="w-3.5 h-3.5" />
          </button>
        )}
        <button
          type="button"
          onClick={onOpenLogo}
          className="h-7 w-7 shrink-0 rounded border border-slate-800 bg-slate-900 flex items-center justify-center overflow-hidden hover:border-indigo-500"
          title="Customize logo"
        >
          {logoSrc ? (
            <img src={logoSrc} alt="" className="h-5 w-5 object-contain" />
          ) : (
            <ImageIcon className="w-3.5 h-3.5 text-slate-600" />
          )}
        </button>

        {isEditing ? (
          <input
            type="text"
            value={editingName}
            autoFocus
            onChange={(e) => onEditChange(e.target.value)}
            onBlur={onCommitEdit}
            onKeyDown={(e) => {
              if (e.key === 'Enter') onCommitEdit();
              if (e.key === 'Escape') onCancelEdit();
            }}
            className="w-full rounded border border-indigo-500 bg-slate-900 px-2 py-1 text-xs text-white"
          />
        ) : (
          <div className="flex items-center gap-1.5 min-w-0">
            <span
              className={`h-2 w-2 rounded-full shrink-0 ${
                channel.health_status === 'online'
                  ? 'bg-emerald-400'
                  : channel.health_status === 'degraded'
                    ? 'bg-amber-400'
                    : channel.health_status === 'offline'
                      ? 'bg-rose-500'
                      : 'bg-slate-600'
              }`}
              title={
                channel.health_status && channel.health_status !== 'unknown'
                  ? `Stream ${channel.health_status}${channel.health_latency_ms ? ` (${channel.health_latency_ms}ms)` : ''}${channel.health_resolution ? ` • ${channel.health_resolution}` : ''}`
                  : 'Health not checked yet'
              }
            />
            <button
              type="button"
              onClick={onStartEdit}
              className="truncate text-left font-medium text-white hover:text-indigo-300"
              title="Click to rename"
            >
              {channel.custom_name}
            </button>
            {channel.health_resolution && (
              <span className="shrink-0 rounded bg-slate-800 px-1 py-0.2 text-[9px] font-mono text-emerald-300">
                {channel.health_resolution}
              </span>
            )}
          </div>
        )}
      </div>

      <div className="col-span-1 min-w-0">
        <input
          type="number"
          defaultValue={channel.channel_number ?? ''}
          key={`${channel.id}-${channel.channel_number}`}
          onBlur={(e) => {
            const v = e.target.value.trim();
            const parsed = v === '' ? null : Number(v);
            if (parsed !== channel.channel_number) {
              onChangeNumber(parsed);
            }
          }}
          placeholder="#"
          className="w-full max-w-[56px] rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 text-[11px] font-mono text-slate-200 focus:border-indigo-500 focus:outline-none"
        />
      </div>

      <div className="col-span-2 truncate text-slate-400">{channel.source_name}</div>

      <div className="col-span-2 truncate">
        <button
          type="button"
          onClick={onOpenEPG}
          className="text-left truncate max-w-full rounded px-2 py-0.5 text-[11px] bg-slate-900 border border-slate-800 hover:border-indigo-500 text-indigo-300"
          title={channel.epg_mapping_locked ? 'Manually locked EPG override' : 'Map EPG channel'}
        >
          {channel.epg_xmltv_id ? `${channel.epg_xmltv_id}` : 'Map EPG...'}
        </button>
      </div>

      <div className="col-span-1 min-w-0">
        <input
          type="number"
          step={30}
          defaultValue={channel.epg_time_offset_min}
          key={`${channel.id}-off-${channel.epg_time_offset_min}`}
          onBlur={(e) => {
            const parsed = Number(e.target.value) || 0;
            if (parsed !== channel.epg_time_offset_min) {
              onChangeOffset(parsed);
            }
          }}
          title="EPG time-shift offset (minutes)"
          className="w-full max-w-[52px] rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 text-[11px] font-mono text-slate-300 focus:border-indigo-500 focus:outline-none"
        />
      </div>

      <div className="col-span-3 flex items-center justify-end gap-1 shrink-0">
        <button
          type="button"
          onClick={onPlayPreview}
          className="p-1 text-indigo-400 hover:text-indigo-200"
          title="Live preview in built-in HLS player"
        >
          <Play className="w-3.5 h-3.5 fill-current" />
        </button>
        <button
          type="button"
          onClick={onOpenBackup}
          className={`p-1 ${
            (channel.backup_channel_ids?.length ?? 0) > 0
              ? 'text-emerald-400'
              : 'text-slate-500 hover:text-emerald-300'
          }`}
          title={`Failover backup streams (${channel.backup_channel_ids?.length ?? 0})`}
        >
          <Shield className="w-3.5 h-3.5" />
        </button>
        <button
          type="button"
          onClick={onToggleHide}
          className="p-1 text-slate-500 hover:text-amber-300"
          title={channel.is_hidden ? 'Unhide' : 'Hide from export'}
        >
          {channel.is_hidden ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
        </button>
        <button
          type="button"
          onClick={onDelete}
          className="p-1 text-slate-500 hover:text-rose-400"
          title="Remove from layout (adds auto-sync exclusion)"
        >
          <Trash2 className="w-3.5 h-3.5" />
        </button>
      </div>
    </div>
  );
}

export function LayoutsPage() {
  const qc = useQueryClient();
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 5 } }));

  const [newLayoutName, setNewLayoutName] = useState('');
  const [selectedLayoutId, setSelectedLayoutId] = useState<string | null>(null);
  const [selectedGroupId, setSelectedGroupId] = useState<string | null>(null);
  const [newGroupName, setNewGroupName] = useState('');
  const [searchQ, setSearchQ] = useState('');
  const [selectedChannelIds, setSelectedChannelIds] = useState<Set<string>>(new Set());
  const [editingChannelId, setEditingChannelId] = useState<string | null>(null);
  const [editingName, setEditingName] = useState('');
  const [statusBanner, setStatusBanner] = useState<string | null>(null);

  // Modals
  const [showPicker, setShowPicker] = useState(false);
  const [showBulkEdit, setShowBulkEdit] = useState(false);
  const [showLayoutSettings, setShowLayoutSettings] = useState(false);
  const [syncModalGroup, setSyncModalGroup] = useState<LayoutGroup | null>(null);
  const [logoModalChannel, setLogoModalChannel] = useState<LayoutChannel | null>(null);
  const [backupModalChannel, setBackupModalChannel] = useState<LayoutChannel | null>(null);
  const [showAutoFailover, setShowAutoFailover] = useState(false);
  const [showEPGHealth, setShowEPGHealth] = useState(false);
  const [showQualityModal, setShowQualityModal] = useState(false);
  const [showRegionalModal, setShowRegionalModal] = useState(false);
  const [previewChannel, setPreviewChannel] = useState<LayoutChannel | null>(null);
  const [autoHideDead, setAutoHideDead] = useState(false);
  const [showDuplicateModal, setShowDuplicateModal] = useState(false);
  const [duplicateTargetGroupId, setDuplicateTargetGroupId] = useState('');
  const [showMergeModal, setShowMergeModal] = useState(false);
  const [mergeSourceIds, setMergeSourceIds] = useState<Set<string>>(new Set());
  const [mergeTargetId, setMergeTargetId] = useState('');

  // Provider channel picker state
  const [pickerSourceId, setPickerSourceId] = useState('');
  const [pickerCategoryId, setPickerCategoryId] = useState('');
  const [pickerLang, setPickerLang] = useState('');
  const [pickerSearch, setPickerSearch] = useState('');
  const [pickedIds, setPickedIds] = useState<Set<string>>(new Set());

  // EPG Mapping modal state
  const [mappingChannel, setMappingChannel] = useState<LayoutChannel | null>(null);
  const [epgSearchQ, setEpgSearchQ] = useState('');
  const [epgCountry, setEpgCountry] = useState('');
  const [epgLang, setEpgLang] = useState('');

  const languagesQuery = useQuery({
    queryKey: ['languages'],
    queryFn: api.listLanguages,
  });

  const layoutsQuery = useQuery({
    queryKey: ['layouts'],
    queryFn: api.listLayouts,
  });

  const activeLayout =
    (layoutsQuery.data?.layouts ?? []).find((l) => l.id === selectedLayoutId) ??
    layoutsQuery.data?.layouts[0] ??
    null;
  const activeLayoutId = activeLayout?.id ?? null;

  const groupsQuery = useQuery({
    queryKey: ['layout-groups', activeLayoutId],
    queryFn: () => api.listLayoutGroups(activeLayoutId!),
    enabled: Boolean(activeLayoutId),
  });

  const channelsQuery = useQuery({
    queryKey: ['layout-channels', activeLayoutId, selectedGroupId, searchQ],
    queryFn: () =>
      api.listLayoutChannels(activeLayoutId!, {
        group_id: selectedGroupId ?? undefined,
        q: searchQ || undefined,
      }),
    enabled: Boolean(activeLayoutId),
  });

  const sourcesQuery = useQuery({
    queryKey: ['sources'],
    queryFn: api.listSources,
    enabled: showPicker,
  });

  const pickerCategoriesQuery = useQuery({
    queryKey: ['picker-categories', pickerSourceId],
    queryFn: () => api.listSourceCategories(pickerSourceId),
    enabled: showPicker && Boolean(pickerSourceId),
  });

  const pickerChannelsQuery = useQuery({
    queryKey: ['picker-channels', pickerSourceId, pickerCategoryId, pickerLang, pickerSearch],
    queryFn: () =>
      api.listSourceChannels(pickerSourceId, {
        category_id: pickerCategoryId || undefined,
        lang: pickerLang || undefined,
        q: pickerSearch || undefined,
        limit: 1000,
      }),
    enabled: showPicker && Boolean(pickerSourceId),
  });

  const epgCountriesQuery = useQuery({
    queryKey: ['epg-countries'],
    queryFn: api.listEPGCountries,
    enabled: Boolean(mappingChannel),
  });

  const epgPickerQuery = useQuery({
    queryKey: ['epg-picker', epgSearchQ, epgCountry, epgLang],
    queryFn: () =>
      api.searchEPGChannels({
        q: epgSearchQ || undefined,
        country: epgCountry || undefined,
        lang: epgLang || undefined,
      }),
    enabled: Boolean(mappingChannel),
  });

  const aedProfilesQuery = useQuery({
    queryKey: ['aed-profiles'],
    queryFn: api.listAEDProfiles,
    enabled: Boolean(mappingChannel),
  });

  const invalidateLayoutData = () => {
    void qc.invalidateQueries({ queryKey: ['layouts'] });
    void qc.invalidateQueries({ queryKey: ['layout-groups', activeLayoutId] });
    void qc.invalidateQueries({ queryKey: ['layout-channels', activeLayoutId] });
  };

  const createLayoutMutation = useMutation({
    mutationFn: () => api.createLayout({ name: newLayoutName }),
    onSuccess: (created) => {
      setNewLayoutName('');
      setSelectedLayoutId(created.id);
      setSelectedGroupId(null);
      void qc.invalidateQueries({ queryKey: ['layouts'] });
    },
  });

  const deleteLayoutMutation = useMutation({
    mutationFn: (id: string) => api.deleteLayout(id),
    onSuccess: () => {
      setSelectedLayoutId(null);
      setSelectedGroupId(null);
      void qc.invalidateQueries({ queryKey: ['layouts'] });
    },
  });

  const autoSyncMutation = useMutation({
    mutationFn: () => api.runLayoutAutoSync(activeLayoutId!),
    onSuccess: (res) => {
      setStatusBanner(
        `Auto-sync processed ${res.groups_processed} linked group(s): added ${res.channels_added} new channels (${res.channels_skipped} filtered out).`,
      );
      invalidateLayoutData();
    },
  });

  const autoMapEPGMutation = useMutation({
    mutationFn: () => api.autoMapLayoutEPG(activeLayoutId!, false),
    onSuccess: (res) => {
      setStatusBanner(
        `EPG Auto-Map complete: ${res.matched_exact_id} exact tvg-id, ${res.matched_normalized} normalized, ${res.matched_fuzzy} fuzzy matches (${res.skipped_locked} locked skipped, ${res.unmatched} unmatched).`,
      );
      invalidateLayoutData();
    },
  });

  const runAEDsMutation = useMutation({
    mutationFn: () => api.runLayoutAEDs(activeLayoutId!),
    onSuccess: (res) => {
      setStatusBanner(
        `AED Sync complete: ${res.channels_processed} channel(s) updated, ${res.programmes_created} synthetic programmes generated (${res.sports_matched} matched to sports schedules).`,
      );
      invalidateLayoutData();
    },
  });

  const healthCheckMutation = useMutation({
    mutationFn: () =>
      api.runHealthCheck(activeLayoutId!, {
        channel_ids: selectedChannelIds.size > 0 ? Array.from(selectedChannelIds) : undefined,
        auto_hide_offline: autoHideDead,
        limit: 60,
      }),
    onSuccess: (res) => {
      setStatusBanner(
        `Stream Health Check: ${res.online} online, ${res.degraded} degraded, ${res.offline} offline out of ${res.checked} checked${
          res.auto_hidden > 0 ? ` (${res.auto_hidden} dead channel(s) auto-hidden)` : ''
        }.`,
      );
      invalidateLayoutData();
    },
    onError: (err) => setStatusBanner(err instanceof Error ? err.message : 'Health check failed'),
  });

  const autoMatchLogosMutation = useMutation({
    mutationFn: () =>
      api.autoMatchLayoutLogos(activeLayoutId!, { overwrite_existing: false, cache_locally: false }),
    onSuccess: (res) => {
      setStatusBanner(
        `Logo Auto-Match: matched ${res.matched} missing logo(s) from the built-in pack (${res.skipped} already had logos, ${res.scanned} scanned).`,
      );
      invalidateLayoutData();
    },
    onError: (err) => setStatusBanner(err instanceof Error ? err.message : 'Logo auto-match failed'),
  });

  const cloneLayoutMutation = useMutation({
    mutationFn: () => api.cloneLayout(activeLayoutId!),
    onSuccess: (cloned) => {
      setSelectedLayoutId(cloned.id);
      setSelectedGroupId(null);
      setStatusBanner(`Cloned layout as "${cloned.name}".`);
      void qc.invalidateQueries({ queryKey: ['layouts'] });
    },
  });

  const restoreBackupMutation = useMutation({
    mutationFn: async (file: File) => {
      const text = await file.text();
      return api.restoreLayoutBackup(JSON.parse(text));
    },
    onSuccess: (res) => {
      setSelectedLayoutId(res.layout.id);
      setSelectedGroupId(null);
      setStatusBanner(`Restored layout "${res.layout.name}" with ${res.channels_restored} channel(s).`);
      void qc.invalidateQueries({ queryKey: ['layouts'] });
    },
    onError: (err) => setStatusBanner(err instanceof Error ? err.message : 'Restore failed'),
  });

  const createGroupMutation = useMutation({
    mutationFn: () => api.createLayoutGroup(activeLayoutId!, newGroupName),
    onSuccess: (g) => {
      setNewGroupName('');
      setSelectedGroupId(g.id);
      invalidateLayoutData();
    },
  });

  const updateGroupMutation = useMutation({
    mutationFn: (vars: { groupId: string; is_hidden?: boolean }) =>
      api.updateLayoutGroup(activeLayoutId!, vars.groupId, { is_hidden: vars.is_hidden }),
    onSuccess: invalidateLayoutData,
  });

  const reorderGroupsMutation = useMutation({
    mutationFn: (ids: string[]) => api.reorderLayoutGroups(activeLayoutId!, ids),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['layout-groups', activeLayoutId] }),
  });

  const mergeGroupsMutation = useMutation({
    mutationFn: () =>
      api.mergeLayoutGroups(activeLayoutId!, Array.from(mergeSourceIds), mergeTargetId),
    onSuccess: (res) => {
      setShowMergeModal(false);
      setMergeSourceIds(new Set());
      setSelectedGroupId(mergeTargetId);
      setStatusBanner(`Merged ${res.moved} channel(s) into target group.`);
      invalidateLayoutData();
    },
  });

  const deleteGroupMutation = useMutation({
    mutationFn: (groupId: string) => api.deleteLayoutGroup(activeLayoutId!, groupId),
    onSuccess: (_d, groupId) => {
      if (selectedGroupId === groupId) setSelectedGroupId(null);
      invalidateLayoutData();
    },
  });

  const bulkAddMutation = useMutation({
    mutationFn: () =>
      api.bulkAddLayoutChannels(activeLayoutId!, selectedGroupId!, Array.from(pickedIds)),
    onSuccess: () => {
      setPickedIds(new Set());
      setShowPicker(false);
      invalidateLayoutData();
    },
  });

  const duplicateMutation = useMutation({
    mutationFn: () =>
      api.duplicateLayoutChannels(
        activeLayoutId!,
        Array.from(selectedChannelIds),
        duplicateTargetGroupId,
      ),
    onSuccess: (res) => {
      setShowDuplicateModal(false);
      setSelectedChannelIds(new Set());
      setStatusBanner(`Duplicated ${res.duplicated} channel(s) into target group.`);
      invalidateLayoutData();
    },
  });

  const updateChannelMutation = useMutation({
    mutationFn: (vars: {
      channelId: string;
      custom_name?: string;
      channel_number?: number | null;
      is_hidden?: boolean;
      epg_channel_id?: string | null;
      clear_epg?: boolean;
      fallback_epg_channel_id?: string | null;
      clear_fallback_epg?: boolean;
      aed_profile_id?: string | null;
      clear_aed?: boolean;
      epg_time_offset_min?: number;
    }) => api.updateLayoutChannel(activeLayoutId!, vars.channelId, vars),
    onSuccess: () => {
      setEditingChannelId(null);
      setMappingChannel(null);
      void qc.invalidateQueries({ queryKey: ['layout-channels', activeLayoutId] });
    },
  });

  const reorderChannelsMutation = useMutation({
    mutationFn: (vars: { groupId: string; ids: string[] }) =>
      api.reorderLayoutChannels(activeLayoutId!, vars.groupId, vars.ids),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['layout-channels', activeLayoutId] }),
  });

  const deleteChannelMutation = useMutation({
    mutationFn: (channelId: string) => api.deleteLayoutChannel(activeLayoutId!, channelId),
    onSuccess: invalidateLayoutData,
  });

  const groups = groupsQuery.data?.groups ?? [];
  const channels = channelsQuery.data?.channels ?? [];
  const pickerChannels = pickerChannelsQuery.data?.channels ?? [];

  const gridRef = useRef<HTMLDivElement>(null);
  const channelVirtualizer = useVirtualizer({
    count: channels.length,
    getScrollElement: () => gridRef.current,
    estimateSize: () => 52,
    overscan: 15,
  });

  const pickerRef = useRef<HTMLDivElement>(null);
  const pickerVirtualizer = useVirtualizer({
    count: pickerChannels.length,
    getScrollElement: () => pickerRef.current,
    estimateSize: () => 40,
    overscan: 15,
  });

  const handleGroupDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const oldIdx = groups.findIndex((g) => g.id === active.id);
    const newIdx = groups.findIndex((g) => g.id === over.id);
    if (oldIdx === -1 || newIdx === -1) return;
    const reordered = arrayMove(groups, oldIdx, newIdx);
    qc.setQueryData(['layout-groups', activeLayoutId], { groups: reordered });
    reorderGroupsMutation.mutate(reordered.map((g) => g.id));
  };

  const handleChannelDragEnd = (event: DragEndEvent) => {
    if (!selectedGroupId) return;
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    const oldIdx = channels.findIndex((c) => c.id === active.id);
    const newIdx = channels.findIndex((c) => c.id === over.id);
    if (oldIdx === -1 || newIdx === -1) return;
    const reordered = arrayMove(channels, oldIdx, newIdx);
    qc.setQueryData(['layout-channels', activeLayoutId, selectedGroupId, searchQ], {
      channels: reordered,
    });
    reorderChannelsMutation.mutate({ groupId: selectedGroupId, ids: reordered.map((c) => c.id) });
  };

  const handleCreateLayout = (e: FormEvent) => {
    e.preventDefault();
    if (!newLayoutName.trim()) return;
    createLayoutMutation.mutate();
  };

  const handleCreateGroup = (e: FormEvent) => {
    e.preventDefault();
    if (!activeLayoutId || !newGroupName.trim()) return;
    createGroupMutation.mutate();
  };

  const canDragChannels = Boolean(selectedGroupId) && searchQ.trim() === '';

  return (
    <div className="space-y-4">
      {/* Top Bar */}
      <div className="app-panel p-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <Layers className="w-5 h-5 text-indigo-400" />
          <select
            value={activeLayoutId ?? ''}
            onChange={(e) => {
              setSelectedLayoutId(e.target.value || null);
              setSelectedGroupId(null);
              setSelectedChannelIds(new Set());
            }}
            className="rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-2 text-sm font-medium text-white min-w-[220px]"
          >
            {(layoutsQuery.data?.layouts ?? []).length === 0 && (
              <option value="">No layouts yet — create one</option>
            )}
            {(layoutsQuery.data?.layouts ?? []).map((l) => (
              <option key={l.id} value={l.id}>
                {l.name} ({l.channel_count} ch)
              </option>
            ))}
          </select>

          <form onSubmit={handleCreateLayout} className="flex items-center gap-1.5">
            <input
              type="text"
              value={newLayoutName}
              onChange={(e) => setNewLayoutName(e.target.value)}
              placeholder="New layout name..."
              className="rounded-lg border border-white/[.12] bg-slate-950/80 px-3 py-2 text-xs text-white placeholder:text-slate-600 focus:border-indigo-500 focus:outline-none"
            />
            <button
              type="submit"
              disabled={createLayoutMutation.isPending}
              className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 px-3 py-2 text-xs font-semibold text-white"
            >
              <Plus className="w-3.5 h-3.5" />
              Create
            </button>
          </form>
        </div>

        {activeLayout && (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setShowRegionalModal(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600/20 border border-emerald-500/40 hover:bg-emerald-600/30 px-3 py-2 text-xs font-semibold text-emerald-300"
              title="Add an auto-syncing Local TV & Regional Sports group by Region (Tri-State, East Coast...) or US State"
            >
              <MapPin className="w-3.5 h-3.5" />
              By Region / State
            </button>
            <button
              type="button"
              onClick={() => autoSyncMutation.mutate()}
              disabled={autoSyncMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-emerald-300"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${autoSyncMutation.isPending ? 'animate-spin' : ''}`} />
              Auto-Sync
            </button>
            <button
              type="button"
              onClick={() => autoMapEPGMutation.mutate()}
              disabled={autoMapEPGMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-indigo-300"
            >
              <Sparkles className="w-3.5 h-3.5" />
              Auto-Map EPG
            </button>
            <button
              type="button"
              onClick={() => setShowEPGHealth(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-rose-300"
              title="Inspect EPG health & fix unmapped/empty channels inline"
            >
              <HeartPulse className="w-3.5 h-3.5" />
              EPG Health
            </button>
            <button
              type="button"
              onClick={() => autoMatchLogosMutation.mutate()}
              disabled={autoMatchLogosMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-sky-300"
              title="Automatically fill missing channel logos from the built-in network logo pack"
            >
              <ImageIcon className="w-3.5 h-3.5" />
              {autoMatchLogosMutation.isPending ? 'Matching...' : 'Auto-Match Logos'}
            </button>
            <button
              type="button"
              onClick={() => setShowAutoFailover(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-emerald-300"
              title="Automatically pair channels with healthy backup streams from your other providers"
            >
              <Shield className="w-3.5 h-3.5" />
              Auto-Failover
            </button>
            <button
              type="button"
              onClick={() => setShowQualityModal(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600/20 border border-amber-500/40 hover:bg-amber-600/30 px-3 py-2 text-xs font-medium text-amber-200"
              title="Test duplicate streams for resolution, FPS, bitrate & status and keep only the highest quality"
            >
              <Award className="w-3.5 h-3.5" />
              Best Quality
            </button>
            <button
              type="button"
              onClick={() => runAEDsMutation.mutate()}
              disabled={runAEDsMutation.isPending}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-amber-300"
              title="Generate synthetic EPG blocks for AED-assigned channels"
            >
              <Trophy className="w-3.5 h-3.5" />
              Run AEDs
            </button>
            <button
              type="button"
              onClick={() => setShowLayoutSettings(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs font-medium text-slate-200"
            >
              <Settings className="w-3.5 h-3.5" />
              2-Line EPG
            </button>
            <button
              type="button"
              onClick={() => cloneLayoutMutation.mutate()}
              className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-2 text-xs text-slate-300"
              title="Clone layout"
            >
              <Copy className="w-3.5 h-3.5" />
            </button>
            <a
              href={api.backupLayoutUrl(activeLayout.id)}
              className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-2 text-xs text-slate-300"
              title="Export Layout JSON Backup"
            >
              JSON
            </a>
            <label
              className="inline-flex items-center gap-1 rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-2 text-xs text-slate-300 cursor-pointer"
              title="Restore Layout from JSON Backup"
            >
              <Upload className="w-3.5 h-3.5" />
              <input
                type="file"
                accept=".json,application/json"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) restoreBackupMutation.mutate(f);
                }}
              />
            </label>
            <a
              href={api.exportUrl(activeLayout.id, 'm3u')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 px-3 py-2 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              M3U8
            </a>
            <a
              href={api.exportUrl(activeLayout.id, 'xmltv.gz')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 px-3 py-2 text-xs font-semibold text-white"
            >
              <Download className="w-3.5 h-3.5" />
              XMLTV.gz
            </a>
            <button
              type="button"
              onClick={() => deleteLayoutMutation.mutate(activeLayout.id)}
              className="rounded-lg border border-slate-700 hover:border-rose-500/60 p-2 text-slate-400 hover:text-rose-400"
              title="Delete layout"
            >
              <Trash2 className="w-4 h-4" />
            </button>
          </div>
        )}
      </div>

      {statusBanner && (
        <div className="flex items-center justify-between rounded-lg border border-indigo-500/30 bg-indigo-500/10 px-3 py-2 text-xs text-indigo-200">
          <span>{statusBanner}</span>
          <button type="button" onClick={() => setStatusBanner(null)} className="text-indigo-400 hover:text-white">
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {activeLayoutId && (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          {/* Left Panel: Sortable Custom Groups */}
          <div className="lg:col-span-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 space-y-3">
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                Categories (Drag to Reorder)
              </h3>
              {groups.length >= 2 && (
                <button
                  type="button"
                  onClick={() => {
                    setMergeSourceIds(new Set());
                    setMergeTargetId(groups[0]?.id ?? '');
                    setShowMergeModal(true);
                  }}
                  className="inline-flex items-center gap-1 text-[11px] text-indigo-400 hover:underline"
                >
                  <GitMerge className="w-3 h-3" />
                  Merge
                </button>
              )}
            </div>

            <form onSubmit={handleCreateGroup} className="flex gap-1.5">
              <input
                type="text"
                value={newGroupName}
                onChange={(e) => setNewGroupName(e.target.value)}
                placeholder="Add group (e.g. Sports)"
                className="flex-1 min-w-0 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
              />
              <button
                type="submit"
                className="rounded-lg bg-slate-800 hover:bg-indigo-600 px-2.5 py-1.5 text-white"
                title="Create group"
              >
                <FolderPlus className="w-4 h-4" />
              </button>
            </form>

            <div className="space-y-1">
              <button
                type="button"
                onClick={() => {
                  setSelectedGroupId(null);
                  setSelectedChannelIds(new Set());
                }}
                className={`w-full flex items-center justify-between rounded-lg px-2.5 py-2 text-xs font-medium ${
                  selectedGroupId === null
                    ? 'bg-indigo-600/20 text-indigo-300 border border-indigo-500/40'
                    : 'text-slate-300 hover:bg-slate-800/70'
                }`}
              >
                <span>All Groups</span>
                <span className="text-[11px] text-slate-400">
                  {groups.reduce((sum, g) => sum + g.channel_count, 0)}
                </span>
              </button>

              <DndContext
                sensors={sensors}
                collisionDetection={closestCenter}
                onDragEnd={handleGroupDragEnd}
              >
                <SortableContext
                  items={groups.map((g) => g.id)}
                  strategy={verticalListSortingStrategy}
                >
                  {groups.map((g) => (
                    <SortableGroupItem
                      key={g.id}
                      group={g}
                      selected={selectedGroupId === g.id}
                      onSelect={() => {
                        setSelectedGroupId(g.id);
                        setSelectedChannelIds(new Set());
                      }}
                      onToggleHide={() =>
                        updateGroupMutation.mutate({ groupId: g.id, is_hidden: !g.is_hidden })
                      }
                      onConfigureSync={() => setSyncModalGroup(g)}
                      onDelete={() => deleteGroupMutation.mutate(g.id)}
                    />
                  ))}
                </SortableContext>
              </DndContext>
            </div>
          </div>

          {/* Right Panel: Virtualized Drag-and-Drop Channel Grid */}
          <div className="lg:col-span-9 rounded-xl border border-slate-800 bg-slate-900/60 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="relative flex-1 min-w-[180px]">
                <Search className="w-3.5 h-3.5 text-slate-500 absolute left-3 top-2.5" />
                <input
                  type="text"
                  value={searchQ}
                  onChange={(e) => setSearchQ(e.target.value)}
                  placeholder="Filter channels..."
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-3 py-1.5 text-xs text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <label
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-950 px-2.5 py-1.5 text-[11px] text-slate-300 cursor-pointer"
                  title="Automatically hide offline/dead streams when running a health check"
                >
                  <input
                    type="checkbox"
                    checked={autoHideDead}
                    onChange={(e) => setAutoHideDead(e.target.checked)}
                  />
                  Auto-hide dead
                </label>

                <button
                  type="button"
                  onClick={() => healthCheckMutation.mutate()}
                  disabled={channels.length === 0 || healthCheckMutation.isPending}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-500/40 bg-emerald-600/15 hover:bg-emerald-600/25 disabled:opacity-40 px-3 py-1.5 text-xs font-medium text-emerald-200"
                  title="Probe channels for live status, latency, and HLS resolution"
                >
                  <Activity className={`w-3.5 h-3.5 ${healthCheckMutation.isPending ? 'animate-pulse' : ''}`} />
                  {healthCheckMutation.isPending
                    ? 'Checking...'
                    : `Check Health (${selectedChannelIds.size > 0 ? selectedChannelIds.size : 'Up to 60'})`}
                </button>

                <button
                  type="button"
                  onClick={() => setShowBulkEdit(true)}
                  disabled={channels.length === 0}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-600/15 hover:bg-indigo-600/25 disabled:opacity-40 px-3 py-1.5 text-xs font-medium text-indigo-200"
                >
                  <Wand2 className="w-3.5 h-3.5" />
                  Bulk Edit ({selectedChannelIds.size > 0 ? selectedChannelIds.size : 'All'})
                </button>

                {selectedChannelIds.size > 0 && groups.length > 0 && (
                  <button
                    type="button"
                    onClick={() => {
                      setDuplicateTargetGroupId(groups[0]?.id ?? '');
                      setShowDuplicateModal(true);
                    }}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-medium text-slate-200"
                  >
                    <Copy className="w-3.5 h-3.5" />
                    Duplicate ({selectedChannelIds.size})
                  </button>
                )}

                <button
                  type="button"
                  disabled={!selectedGroupId}
                  onClick={() => setShowPicker(true)}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-3.5 py-1.5 text-xs font-semibold text-white"
                  title={selectedGroupId ? 'Add channels from M3U or XC sources' : 'Select a group on the left first'}
                >
                  <Plus className="w-4 h-4" />
                  Add Channels
                </button>
              </div>
            </div>

            {/* Grid Header */}
            <div className="grid grid-cols-12 items-center gap-1.5 px-2.5 py-2 text-[11px] font-semibold uppercase tracking-wider text-slate-400 border-b border-slate-800">
              <div className="col-span-3 flex items-center gap-1.5">
                <input
                  type="checkbox"
                  checked={channels.length > 0 && selectedChannelIds.size === channels.length}
                  onChange={(e) => {
                    if (e.target.checked) {
                      setSelectedChannelIds(new Set(channels.map((c) => c.id)));
                    } else {
                      setSelectedChannelIds(new Set());
                    }
                  }}
                />
                <span>Channel</span>
              </div>
              <div className="col-span-1">Ch #</div>
              <div className="col-span-2">Source</div>
              <div className="col-span-2">EPG ID</div>
              <div className="col-span-1">Shift</div>
              <div className="col-span-3 text-right">Actions</div>
            </div>

            <div
              ref={gridRef}
              className="h-[460px] overflow-auto rounded-lg border border-slate-800/80 bg-slate-950"
            >
              {channels.length === 0 ? (
                <div className="p-10 text-center text-xs text-slate-500">
                  {selectedGroupId
                    ? 'This group has no channels yet. Click "Add Channels" or configure Auto-Sync (link icon on group).'
                    : 'Create or select a custom category on the left to start curating channels.'}
                </div>
              ) : (
                <DndContext
                  sensors={sensors}
                  collisionDetection={closestCenter}
                  onDragEnd={handleChannelDragEnd}
                >
                  <SortableContext
                    items={channels.map((c) => c.id)}
                    strategy={verticalListSortingStrategy}
                  >
                    <div
                      style={{
                        height: `${channelVirtualizer.getTotalSize()}px`,
                        position: 'relative',
                      }}
                    >
                      {channelVirtualizer.getVirtualItems().map((vRow) => {
                        const ch = channels[vRow.index];
                        return (
                          <SortableChannelRow
                            key={ch.id}
                            channel={ch}
                            virtualStart={vRow.start}
                            virtualSize={vRow.size}
                            canDrag={canDragChannels}
                            checked={selectedChannelIds.has(ch.id)}
                            isEditing={editingChannelId === ch.id}
                            editingName={editingName}
                            onToggleSelect={() => {
                              const next = new Set(selectedChannelIds);
                              if (next.has(ch.id)) next.delete(ch.id);
                              else next.add(ch.id);
                              setSelectedChannelIds(next);
                            }}
                            onStartEdit={() => {
                              setEditingChannelId(ch.id);
                              setEditingName(ch.custom_name);
                            }}
                            onEditChange={setEditingName}
                            onCommitEdit={() =>
                              updateChannelMutation.mutate({
                                channelId: ch.id,
                                custom_name: editingName.trim() || ch.custom_name,
                              })
                            }
                            onCancelEdit={() => setEditingChannelId(null)}
                            onChangeNumber={(num) =>
                              updateChannelMutation.mutate({ channelId: ch.id, channel_number: num })
                            }
                            onChangeOffset={(offset) =>
                              updateChannelMutation.mutate({
                                channelId: ch.id,
                                epg_time_offset_min: offset,
                              })
                            }
                            onOpenLogo={() => setLogoModalChannel(ch)}
                            onOpenEPG={() => {
                              setMappingChannel(ch);
                              setEpgSearchQ(ch.epg_xmltv_id ?? '');
                            }}
                            onOpenBackup={() => setBackupModalChannel(ch)}
                            onPlayPreview={() => setPreviewChannel(ch)}
                            onToggleHide={() =>
                              updateChannelMutation.mutate({
                                channelId: ch.id,
                                is_hidden: !ch.is_hidden,
                              })
                            }
                            onDelete={() => deleteChannelMutation.mutate(ch.id)}
                          />
                        );
                      })}
                    </div>
                  </SortableContext>
                </DndContext>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Bulk Edit & Regex Modal */}
      {showBulkEdit && activeLayoutId && (
        <BulkEditModal
          layoutId={activeLayoutId}
          selectedChannelIds={Array.from(selectedChannelIds)}
          activeGroupId={selectedGroupId}
          onClose={() => setShowBulkEdit(false)}
          onApplied={() => {
            setSelectedChannelIds(new Set());
            invalidateLayoutData();
          }}
        />
      )}

      {/* Layout Settings & Two-Line EPG Modal */}
      {showLayoutSettings && activeLayout && (
        <LayoutSettingsModal
          layout={activeLayout}
          onClose={() => setShowLayoutSettings(false)}
          onSaved={invalidateLayoutData}
        />
      )}

      {/* Group Auto-Sync Settings Modal */}
      {syncModalGroup && activeLayoutId && (
        <GroupAutoSyncModal
          layoutId={activeLayoutId}
          group={syncModalGroup}
          onClose={() => setSyncModalGroup(null)}
          onSaved={invalidateLayoutData}
        />
      )}

      {/* Channel Logo Modal */}
      {logoModalChannel && activeLayoutId && (
        <ChannelLogoModal
          layoutId={activeLayoutId}
          channel={logoModalChannel}
          onClose={() => setLogoModalChannel(null)}
          onSaved={invalidateLayoutData}
        />
      )}

      {/* Channel Failover Backup Streams Modal */}
      {backupModalChannel && activeLayoutId && (
        <ChannelBackupModal
          layoutId={activeLayoutId}
          channel={backupModalChannel}
          onClose={() => setBackupModalChannel(null)}
          onSaved={invalidateLayoutData}
        />
      )}

      {/* Duplicate Selected Channels Modal */}
      {showDuplicateModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-white">
                Duplicate {selectedChannelIds.size} Channel(s) Into Group
              </h3>
              <button type="button" onClick={() => setShowDuplicateModal(false)} className="text-slate-400">
                <X className="w-4 h-4" />
              </button>
            </div>
            <select
              value={duplicateTargetGroupId}
              onChange={(e) => setDuplicateTargetGroupId(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            >
              {groups.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                </option>
              ))}
            </select>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setShowDuplicateModal(false)}
                className="rounded-lg bg-slate-800 px-3.5 py-2 text-xs text-slate-300"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={!duplicateTargetGroupId || duplicateMutation.isPending}
                onClick={() => duplicateMutation.mutate()}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 px-4 py-2 text-xs font-semibold text-white"
              >
                Duplicate
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Merge Groups Modal */}
      {showMergeModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-white">Merge Groups</h3>
              <button type="button" onClick={() => setShowMergeModal(false)} className="text-slate-400">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Target Group (kept)</label>
              <select
                value={mergeTargetId}
                onChange={(e) => setMergeTargetId(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              >
                {groups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name} ({g.channel_count})
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Source Groups to Merge &amp; Remove</label>
              <div className="space-y-1 max-h-48 overflow-auto rounded-lg border border-slate-800 bg-slate-950 p-2">
                {groups
                  .filter((g) => g.id !== mergeTargetId)
                  .map((g) => (
                    <label key={g.id} className="flex items-center gap-2 py-1 text-slate-200 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={mergeSourceIds.has(g.id)}
                        onChange={() => {
                          const next = new Set(mergeSourceIds);
                          if (next.has(g.id)) next.delete(g.id);
                          else next.add(g.id);
                          setMergeSourceIds(next);
                        }}
                      />
                      <span>
                        {g.name} ({g.channel_count} ch)
                      </span>
                    </label>
                  ))}
              </div>
            </div>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setShowMergeModal(false)}
                className="rounded-lg bg-slate-800 px-3.5 py-2 text-slate-300"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={mergeSourceIds.size === 0 || !mergeTargetId || mergeGroupsMutation.isPending}
                onClick={() => mergeGroupsMutation.mutate()}
                className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-4 py-2 font-semibold text-white"
              >
                Merge Groups
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Provider Channel Picker Modal */}
      {showPicker && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <div className="w-full max-w-3xl rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="text-base font-bold text-white">Add Provider Channels to Group</h3>
              <button type="button" onClick={() => setShowPicker(false)} className="text-slate-400 hover:text-white">
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-3 gap-2.5">
              <select
                value={pickerSourceId}
                onChange={(e) => {
                  setPickerSourceId(e.target.value);
                  setPickerCategoryId('');
                  setPickedIds(new Set());
                }}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              >
                <option value="">Select IPTV Source (M3U / XC)</option>
                {(sourcesQuery.data?.sources ?? []).map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ({s.channel_count.toLocaleString()} ch)
                  </option>
                ))}
              </select>

              <select
                value={pickerCategoryId}
                onChange={(e) => setPickerCategoryId(e.target.value)}
                disabled={!pickerSourceId}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white disabled:opacity-40"
              >
                <option value="">All Categories</option>
                {(pickerCategoriesQuery.data?.categories ?? []).map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name} ({c.channel_count})
                  </option>
                ))}
              </select>

              <select
                value={pickerLang}
                onChange={(e) => setPickerLang(e.target.value)}
                disabled={!pickerSourceId}
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white disabled:opacity-40"
              >
                <option value="">All Languages</option>
                {(languagesQuery.data?.languages ?? []).map((l) => (
                  <option key={l.code} value={l.code}>
                    {l.name}
                  </option>
                ))}
              </select>

              <input
                type="text"
                value={pickerSearch}
                onChange={(e) => setPickerSearch(e.target.value)}
                placeholder="Search channels..."
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              />
            </div>

            <div ref={pickerRef} className="h-80 overflow-auto rounded-lg border border-slate-800 bg-slate-950">
              <div style={{ height: `${pickerVirtualizer.getTotalSize()}px`, position: 'relative' }}>
                {pickerVirtualizer.getVirtualItems().map((vRow) => {
                  const ch = pickerChannels[vRow.index];
                  const checked = pickedIds.has(ch.id);
                  return (
                    <label
                      key={ch.id}
                      style={{
                        position: 'absolute',
                        top: 0,
                        left: 0,
                        width: '100%',
                        height: `${vRow.size}px`,
                        transform: `translateY(${vRow.start}px)`,
                      }}
                      className="flex items-center gap-3 px-3 border-b border-slate-900 text-xs cursor-pointer hover:bg-slate-900/70"
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => {
                          const next = new Set(pickedIds);
                          if (checked) next.delete(ch.id);
                          else next.add(ch.id);
                          setPickedIds(next);
                        }}
                      />
                      <span className="flex-1 truncate text-white">{ch.raw_name}</span>
                      <span className="w-36 truncate text-slate-400">{ch.category_name}</span>
                    </label>
                  );
                })}
              </div>
            </div>

            <div className="flex items-center justify-between">
              <button
                type="button"
                onClick={() => setPickedIds(new Set(pickerChannels.map((c) => c.id)))}
                className="text-xs text-indigo-400 hover:underline"
              >
                Select all visible ({pickerChannels.length})
              </button>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setShowPicker(false)}
                  className="rounded-lg bg-slate-800 px-3.5 py-2 text-xs text-slate-300"
                >
                  Cancel
                </button>
                <button
                  type="button"
                  disabled={pickedIds.size === 0 || bulkAddMutation.isPending}
                  onClick={() => bulkAddMutation.mutate()}
                  className="rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 px-4 py-2 text-xs font-semibold text-white"
                >
                  Add {pickedIds.size} Channel{pickedIds.size === 1 ? '' : 's'}
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* EPG Channel Mapper Modal (with Country filter) */}
      {mappingChannel && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <div className="w-full max-w-lg rounded-2xl border border-slate-700 bg-slate-900 p-5 space-y-3">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-bold text-white">
                Map EPG for: {mappingChannel.custom_name}
              </h3>
              <button type="button" onClick={() => setMappingChannel(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="flex gap-2">
              <select
                value={epgCountry}
                onChange={(e) => setEpgCountry(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
              >
                <option value="">All Countries</option>
                {(epgCountriesQuery.data?.countries ?? []).map((c) => (
                  <option key={c.code} value={c.code}>
                    {c.code}
                  </option>
                ))}
              </select>
              <select
                value={epgLang}
                onChange={(e) => setEpgLang(e.target.value)}
                className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
              >
                <option value="">All Lang</option>
                {(languagesQuery.data?.languages ?? []).map((l) => (
                  <option key={l.code} value={l.code}>
                    {l.name}
                  </option>
                ))}
              </select>
              <input
                type="text"
                value={epgSearchQ}
                onChange={(e) => setEpgSearchQ(e.target.value)}
                placeholder="Search XMLTV ID or channel name..."
                className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              />
            </div>
            <div className="max-h-64 overflow-auto divide-y divide-slate-800 rounded-lg border border-slate-800 bg-slate-950">
              {(epgPickerQuery.data?.channels ?? []).map((ec) => (
                <div
                  key={ec.id}
                  className="w-full flex items-center justify-between px-3 py-2 text-left text-xs hover:bg-indigo-600/15 gap-2"
                >
                  <button
                    type="button"
                    onClick={() =>
                      updateChannelMutation.mutate({
                        channelId: mappingChannel.id,
                        epg_channel_id: ec.id,
                      })
                    }
                    className="flex-1 flex items-center justify-between min-w-0 text-left"
                    title="Set as Primary EPG"
                  >
                    <div className="flex items-center gap-2 min-w-0">
                      {ec.country_code && (
                        <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-300 font-mono text-[10px]">
                          {ec.country_code}
                        </span>
                      )}
                      <span className="text-white font-medium truncate">{ec.display_name}</span>
                    </div>
                    <span className="font-mono text-indigo-400 shrink-0 ml-2">{ec.xmltv_id}</span>
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      updateChannelMutation.mutate({
                        channelId: mappingChannel.id,
                        fallback_epg_channel_id: ec.id,
                      })
                    }
                    className="shrink-0 rounded border border-emerald-500/30 bg-emerald-500/10 hover:bg-emerald-500/25 px-2 py-0.5 text-[10px] font-medium text-emerald-300"
                    title="Set as Secondary Fallback EPG (fills missing gaps)"
                  >
                    + Fallback
                  </button>
                </div>
              ))}
            </div>
            <div className="flex flex-wrap items-center gap-4 text-xs">
              {mappingChannel.epg_channel_id && (
                <button
                  type="button"
                  onClick={() =>
                    updateChannelMutation.mutate({
                      channelId: mappingChannel.id,
                      clear_epg: true,
                    })
                  }
                  className="text-rose-400 hover:underline"
                >
                  Clear Primary EPG
                </button>
              )}
              {mappingChannel.fallback_epg_xmltv_id && (
                <span className="text-emerald-300 font-mono">
                  Fallback: {mappingChannel.fallback_epg_xmltv_id}{' '}
                  <button
                    type="button"
                    onClick={() =>
                      updateChannelMutation.mutate({
                        channelId: mappingChannel.id,
                        clear_fallback_epg: true,
                      })
                    }
                    className="text-rose-400 hover:underline ml-1"
                  >
                    (clear)
                  </button>
                </span>
              )}
            </div>

            {/* Assign AED Profile for PPV / Live Sports */}
            <div className="pt-3 border-t border-slate-800 space-y-2 text-xs">
              <div className="font-semibold text-amber-300">
                Or Assign Advanced EPG Dummy (AED) Profile
              </div>
              <div className="flex items-center gap-2">
                <select
                  defaultValue={mappingChannel.aed_profile_id ?? ''}
                  onChange={(e) => {
                    const val = e.target.value;
                    if (!val) {
                      updateChannelMutation.mutate({ channelId: mappingChannel.id, clear_aed: true });
                    } else {
                      updateChannelMutation.mutate({ channelId: mappingChannel.id, aed_profile_id: val });
                    }
                  }}
                  className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-white"
                >
                  <option value="">None (Standard EPG)</option>
                  {(aedProfilesQuery.data?.profiles ?? []).map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name} ({p.mode})
                    </option>
                  ))}
                </select>
              </div>
            </div>
          </div>
        </div>
      )}

      {showQualityModal && activeLayout && (
        <QualityDeduplicateModal
          layoutId={activeLayout.id}
          layoutName={activeLayout.name}
          groupId={selectedGroupId}
          onClose={() => setShowQualityModal(false)}
          onApplied={(msg) => {
            setStatusBanner(msg);
            invalidateLayoutData();
          }}
        />
      )}

      {showRegionalModal && activeLayout && (
        <RegionalGroupModal
          layoutId={activeLayout.id}
          layoutName={activeLayout.name}
          onClose={() => setShowRegionalModal(false)}
          onCreated={(msg) => {
            setStatusBanner(msg);
            invalidateLayoutData();
          }}
        />
      )}

      {showEPGHealth && activeLayout && (
        <EPGHealthModal
          layoutId={activeLayout.id}
          layoutName={activeLayout.name}
          onClose={() => setShowEPGHealth(false)}
          onChanged={invalidateLayoutData}
        />
      )}

      {showAutoFailover && activeLayout && (
        <AutoFailoverModal
          layoutId={activeLayout.id}
          layoutName={activeLayout.name}
          onClose={() => setShowAutoFailover(false)}
          onApplied={(msg) => {
            setStatusBanner(msg);
            invalidateLayoutData();
          }}
        />
      )}

      {previewChannel && activeLayoutId && (
        <ChannelPlayerModal
          layoutId={activeLayoutId}
          channelId={previewChannel.id}
          channelName={previewChannel.custom_name}
          healthResolution={previewChannel.health_resolution}
          onClose={() => setPreviewChannel(null)}
        />
      )}
    </div>
  );
}
