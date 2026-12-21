import { useEffect, useRef, useState } from 'react'
import { t } from '@/i18n'
import type { SystemInfo, SystemSettings } from '@/types'
import type { ScanProgressData, ScrapeProgressData, TranscodeProgressData, ScanPhaseData } from '@/hooks/useWebSocket'
import {
  Activity,
  AlertTriangle,
  ArchiveRestore,
  Check,
  Cpu,
  Clock,
  DatabaseBackup,
  Download,
  EyeOff,
  FolderCog,
  HardDrive,
  Link,
  Loader2,
  Maximize2,
  Merge,
  MonitorPlay,
  Play,
  PlayCircle,
  RefreshCw,
  Save,
  Scan,
  Server,
  Settings,
  ShieldAlert,
  Trash2,
  Upload,
  UserX,
  X,
  Zap,
} from 'lucide-react'
import { adminApi } from '@/api'
import { systemBackupApi } from '@/api/backup'
import type { SystemBackupEntry } from '@/api/backup'
import { bumpPosterVersion } from '@/stores/mediaRefresh'
import { AdminPanel, AdminStatus } from '@/components/admin/AdminPrimitives'
import { Button, Input, Modal, ModalBody, ModalFooter, ModalHeader, Tag } from '@/components/design-system'
import {
  useContentWidthStore,
  MIN_CONTENT_WIDTH,
  MAX_CONTENT_WIDTH,
  STEP_CONTENT_WIDTH,
  DEFAULT_CONTENT_WIDTH,
} from '@/stores/contentWidth'

const webAppVersion = import.meta.env.VITE_APP_VERSION || '1.0.1'

interface DashboardTabProps {
  systemInfo: SystemInfo | null
  sysSettings: SystemSettings
  setSysSettings: React.Dispatch<React.SetStateAction<SystemSettings>>
  scanProgress: Record<string, ScanProgressData>
  scrapeProgress: Record<string, ScrapeProgressData>
  transcodeProgress: Record<string, TranscodeProgressData>
  scanPhase: Record<string, ScanPhaseData>
  realtimeMessages: string[]
  switchTab: (tab: string) => void
  onDataCleared: () => void
}
import { formatErrMsg } from '@/utils/error'

type MergeResult = {
  type: 'success' | 'error' | 'info'
  message: string
  groups_processed?: number
  total_merged?: number
}

type ClearResult = {
  status: string
  message: string
  total_cleared: number
  success_count: number
  error_count: number
  details: { table: string; cleared: number; status: string; message?: string }[]
}

export default function DashboardTab({
  systemInfo,
  sysSettings,
  setSysSettings,
  scanProgress,
  scrapeProgress,
  transcodeProgress,
  scanPhase,
  onDataCleared,
}: DashboardTabProps) {
  const [sysSettingsSaving, setSysSettingsSaving] = useState(false)
  const [sysSettingsMsg, setSysSettingsMsg] = useState<{ type: 'success' | 'error'; text: string } | null>(null)
  const contentWidth = useContentWidthStore((state) => state.width)
  const setContentWidth = useContentWidthStore((state) => state.setWidth)
  const resetContentWidth = useContentWidthStore((state) => state.resetWidth)
  const [widthDraft, setWidthDraft] = useState(String(contentWidth))

  useEffect(() => {
    setWidthDraft(String(contentWidth))
  }, [contentWidth])
  const [clearDialogOpen, setClearDialogOpen] = useState(false)
  const [clearConfirmText, setClearConfirmText] = useState('')
  const [clearLoading, setClearLoading] = useState(false)
  const [clearResult, setClearResult] = useState<ClearResult | null>(null)
  const [mergeLoading, setMergeLoading] = useState(false)
  const [mergeCandidatesLoading, setMergeCandidatesLoading] = useState(false)
  const [mergeResult, setMergeResult] = useState<MergeResult | null>(null)
  const [mergeCandidates, setMergeCandidates] = useState<{
    normalized_title: string
    count: number
    series: { id: string; title: string; season_count: number; episode_count: number }[]
  }[] | null>(null)

  const [backups, setBackups] = useState<SystemBackupEntry[] | null>(null)
  const [backupsLoading, setBackupsLoading] = useState(false)
  const [backupCreating, setBackupCreating] = useState(false)
  const [backupMsg, setBackupMsg] = useState<{ type: 'success' | 'error' | 'info'; text: string } | null>(null)
  const [restoreDialogOpen, setRestoreDialogOpen] = useState(false)
  const [restoreFile, setRestoreFile] = useState<File | null>(null)
  const [restoreTarget, setRestoreTarget] = useState<string | null>(null)
  const [restoreConfirmText, setRestoreConfirmText] = useState('')
  const [restoreLoading, setRestoreLoading] = useState(false)
  const restoreFileInputRef = useRef<HTMLInputElement>(null)

  const hasActiveProgress = Object.keys(scanProgress).length > 0
    || Object.keys(scrapeProgress).length > 0
    || Object.keys(transcodeProgress).length > 0
    || Object.keys(scanPhase).length > 0

  const phaseLabels: Record<string, string> = {
    scanning: '扫描文件',
    scraping: '识别信息',
    merging: '合并剧集',
    matching: '匹配合集',
    cleaning: '清理数据',
    completed: '处理完成',
  }

  const hwAccelLabel = (hw: string) => {
    switch (hw) {
      case 'qsv': return 'Intel QSV'
      case 'vaapi': return 'VAAPI'
      case 'nvenc': return 'NVIDIA NVENC'
      case 'none': return '软件编码'
      default: return hw
    }
  }

  const uptimeLabel = (seconds: number) => {
    if (!Number.isFinite(seconds) || seconds <= 0) return '刚刚启动'
    const d = Math.floor(seconds / 86400)
    const h = Math.floor((seconds % 86400) / 3600)
    const m = Math.floor((seconds % 3600) / 60)
    if (d > 0) return `${d} 天 ${h} 小时`
    if (h > 0) return `${h} 小时 ${m} 分钟`
    return `${m} 分钟`
  }

  const handleSaveSettings = async () => {
    setSysSettingsSaving(true)
    setSysSettingsMsg(null)
    try {
      const response = await adminApi.updateSystemSettings(sysSettings)
      if (response.data.data) setSysSettings(response.data.data)
      setSysSettingsMsg({ type: 'success', text: '系统设置已保存' })
      window.setTimeout(() => setSysSettingsMsg(null), 4000)
    } catch (error) {
      setSysSettingsMsg({ type: 'error', text: formatErrMsg(error, t('admin.tmdbSaveFailed')) })
    } finally {
      setSysSettingsSaving(false)
    }
  }

  const handleClearAllData = async () => {
    if (clearConfirmText !== '彻底清空') return
    setClearLoading(true)
    setClearResult(null)
    try {
      const res = await adminApi.clearAllData('CONFIRM_CLEAR_ALL')
      setClearResult(res.data.data)
      setClearDialogOpen(false)
      setClearConfirmText('')
      // 数据已清空：刷新海报版本戳（浏览器/SW 立即丢弃旧封面与缩略图缓存），
      // 并重新拉取设置/统计/媒体库数据，避免页面继续显示历史信息。
      bumpPosterVersion()
      onDataCleared()
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '清空数据失败，请稍后重试'
      setClearResult({
        status: 'error',
        message: msg,
        total_cleared: 0,
        success_count: 0,
        error_count: 1,
        details: [],
      })
    } finally {
      setClearLoading(false)
    }
  }

  const handleCheckMergeCandidates = async () => {
    setMergeCandidatesLoading(true)
    setMergeCandidates(null)
    setMergeResult(null)
    try {
      const res = await adminApi.mergeCandidates()
      const data = res.data.data
      if (data && data.length > 0) {
        setMergeCandidates(data)
        setMergeResult({ type: 'info', message: `发现 ${data.length} 组可合并的重复剧集` })
      } else {
        setMergeCandidates([])
        setMergeResult({ type: 'success', message: '没有发现需要合并的重复剧集，数据已是最佳状态' })
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '检测失败，请稍后重试'
      setMergeResult({ type: 'error', message: msg })
    } finally {
      setMergeCandidatesLoading(false)
    }
  }

  const handleAutoMerge = async () => {
    setMergeLoading(true)
    setMergeResult(null)
    try {
      const res = await adminApi.autoMergeSeries()
      const data = res.data.data
      setMergeResult({
        type: 'success',
        message: res.data.message,
        groups_processed: data.groups_processed,
        total_merged: data.total_merged,
      })
      setMergeCandidates(null)
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '自动合并失败，请稍后重试'
      setMergeResult({ type: 'error', message: msg })
    } finally {
      setMergeLoading(false)
    }
  }

  const loadBackups = async () => {
    setBackupsLoading(true)
    setBackupMsg(null)
    try {
      const res = await systemBackupApi.list()
      setBackups(res.data.data.backups)
    } catch (err: unknown) {
      setBackupMsg({ type: 'error', text: extractApiError(err, '读取备份列表失败，请稍后重试') })
    } finally {
      setBackupsLoading(false)
    }
  }

  const handleCreateBackup = async () => {
    setBackupCreating(true)
    setBackupMsg(null)
    try {
      const res = await systemBackupApi.create()
      setBackupMsg({ type: 'success', text: `备份创建成功：${res.data.data.name}` })
      loadBackups()
    } catch (err: unknown) {
      setBackupMsg({ type: 'error', text: extractApiError(err, '创建备份失败，请稍后重试') })
    } finally {
      setBackupCreating(false)
    }
  }

  const handleDownloadBackup = async (name: string) => {
    try {
      const res = await systemBackupApi.download(name)
      const blob = res.data as Blob
      if (!blob || blob.size === 0) throw new Error('下载内容为空')
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = name
      document.body.appendChild(anchor)
      anchor.click()
      anchor.remove()
      URL.revokeObjectURL(url)
    } catch (err: unknown) {
      setBackupMsg({ type: 'error', text: extractApiError(err, '下载备份失败，请稍后重试') })
    }
  }

  const handleDeleteBackup = async (name: string) => {
    if (!window.confirm(`确定要删除备份文件 ${name} 吗？此操作不可恢复。`)) return
    setBackupMsg(null)
    try {
      await systemBackupApi.remove(name)
      setBackupMsg({ type: 'success', text: `已删除备份 ${name}` })
      loadBackups()
    } catch (err: unknown) {
      setBackupMsg({ type: 'error', text: extractApiError(err, '删除备份失败，请稍后重试') })
    }
  }

  const handleRestoreFileChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0] || null
    event.target.value = ''
    if (!file) return
    setRestoreFile(file)
    setRestoreTarget(null)
    setRestoreConfirmText('')
    setRestoreDialogOpen(true)
  }

  const openBackupRestore = (name: string) => {
    setRestoreTarget(name)
    setRestoreFile(null)
    setRestoreConfirmText('')
    setRestoreDialogOpen(true)
  }

  const handleConfirmRestore = async () => {
    const hasSource = !!restoreFile || !!restoreTarget
    if (!hasSource || restoreConfirmText !== '确认还原') return
    setRestoreLoading(true)
    try {
      const res = restoreFile
        ? await systemBackupApi.restore(restoreFile, 'CONFIRM_RESTORE')
        : await systemBackupApi.restoreLocal(restoreTarget as string, 'CONFIRM_RESTORE')
      setRestoreDialogOpen(false)
      setRestoreConfirmText('')
      setRestoreFile(null)
      setRestoreTarget(null)
      setBackupMsg({
        type: 'info',
        text: `还原完成：${res.data.message}${res.data.data.restart_required ? '，重启服务后数据库生效。' : ''}`,
      })
      loadBackups()
    } catch (err: unknown) {
      setBackupMsg({ type: 'error', text: extractApiError(err, '还原失败，请稍后重试') })
    } finally {
      setRestoreLoading(false)
    }
  }

  return (
    <div className="space-y-6">
      {hasActiveProgress && (
        <AdminPanel
          title={t('admin.quickNavRealtimeProgress')}
          description="扫描、刮削与转码任务的当前运行状态。"
          icon={<Loader2 size={18} className="animate-spin" />}
          bodyClassName="space-y-3"
        >
          {Object.entries(scanPhase).map(([libId, data]) => (
            <ProgressItem
              key={`phase-${libId}`}
              title={`${phaseLabels[data.phase] || data.phase} · ${data.library_name}`}
              meta={`步骤 ${data.step_current}/${data.step_total}`}
              message={data.message}
              progress={data.step_total > 0 ? (data.step_current / data.step_total) * 100 : 0}
            />
          ))}

          {Object.entries(scanProgress).map(([libId, data]) => (
            <ProgressItem
              key={`scan-${libId}`}
              title={`扫描 · ${data.library_name}`}
              meta={`新增 ${data.new_found} 个文件`}
              message={data.message}
            />
          ))}

          {Object.entries(scrapeProgress).map(([key, data]) => (
            <ProgressItem
              key={`scrape-${key}`}
              title="元数据刮削"
              meta={`${data.current}/${data.total} · 成功 ${data.success} · 失败 ${data.failed}`}
              message={data.message}
              progress={data.total > 0 ? (data.current / data.total) * 100 : 0}
            />
          ))}

          {Object.entries(transcodeProgress).map(([taskId, data]) => (
            <ProgressItem
              key={`transcode-${taskId}`}
              title={`转码 · ${data.title} (${data.quality})`}
              meta={`${data.progress.toFixed(1)}%${data.speed ? ` · ${data.speed}` : ''}`}
              progress={data.progress}
              tone="warning"
            />
          ))}
        </AdminPanel>
      )}

      {systemInfo && (
        <AdminPanel
          title={t('admin.quickNavSystemStatus')}
          description="当前服务运行环境与资源概览。"
          icon={<Server size={18} />}
        >
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6">
            <MetricCard icon={<Cpu size={16} />} label="CPU 核心数" value={`${systemInfo.cpus} 核`} />
            <MetricCard icon={<Activity size={16} />} label="Go 协程" value={String(systemInfo.goroutines)} detail="活跃 goroutine" />
            <MemoryMetric systemInfo={systemInfo} />
            <MetricCard icon={<Clock size={16} />} label="运行时长" value={uptimeLabel(systemInfo.uptime_seconds)} detail="自上次服务启动" />
            <MetricCard
              icon={<Zap size={16} />}
              label="硬件加速"
              value={hwAccelLabel(systemInfo.hw_accel)}
              status={systemInfo.hw_accel !== 'none' ? 'success' : 'warning'}
            />
            <MetricCard
              icon={<Server size={16} />}
              label={t('common.version')}
              value={`v${systemInfo.version}`}
              detail={`Web v${webAppVersion} · ${systemInfo.go_version} / ${systemInfo.os}_${systemInfo.arch}`}
            />
          </div>
        </AdminPanel>
      )}

      <AdminPanel
        title={t('admin.settings')}
        description="以下配置对所有媒体库统一生效；媒体库独立设置请在媒体库管理中调整。"
        icon={<Settings size={18} />}
        bodyClassName="space-y-0"
      >
        <SettingRow
          icon={<Zap size={16} />}
          title="GPU 加速转码"
          description="启用 GPU 硬件加速转码，显著提升转码速度。"
          control={(
            <ToggleButton
              checked={sysSettings.enable_gpu_transcode}
              onChange={() => setSysSettings((s) => ({ ...s, enable_gpu_transcode: !s.enable_gpu_transcode }))}
            />
          )}
        >
          {sysSettings.enable_gpu_transcode && (
            <div className="mt-3 rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-3">
              <div className="flex items-start justify-between gap-4">
                <div>
                  <h4 className="text-xs font-semibold text-[var(--nv-text-secondary)]">GPU 不支持时自动回退 CPU</h4>
                  <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">当 GPU 不支持特定格式解码时，系统自动切换至 CPU 转码。</p>
                </div>
                <ToggleButton
                  checked={sysSettings.gpu_fallback_cpu}
                  onChange={() => setSysSettings((s) => ({ ...s, gpu_fallback_cpu: !s.gpu_fallback_cpu }))}
                />
              </div>
            </div>
          )}
        </SettingRow>

        <SettingRow
          icon={<FolderCog size={16} />}
          title="媒体数据存储"
          description="自定义媒体数据的保存路径，留空使用默认。"
        >
          <Input
            value={sysSettings.metadata_store_path}
            onChange={(event) => setSysSettings((s) => ({ ...s, metadata_store_path: event.target.value }))}
            placeholder="留空使用默认路径"
          />
        </SettingRow>

        <SettingRow
          icon={<HardDrive size={16} />}
          title="播放缓存目录"
          description="自定义转码缓存目录，留空使用默认。"
        >
          <Input
            value={sysSettings.play_cache_path}
            onChange={(event) => setSysSettings((s) => ({ ...s, play_cache_path: event.target.value }))}
            placeholder="留空使用默认路径"
          />
        </SettingRow>

        <SettingRow
          icon={<Link size={16} />}
          title="网盘直连播放"
          description="播放网盘文件时优先使用直链进行在线播放。"
          control={(
            <ToggleButton
              checked={sysSettings.enable_direct_link}
              onChange={() => setSysSettings((s) => ({ ...s, enable_direct_link: !s.enable_direct_link }))}
            />
          )}
        />

        <SettingRow
          icon={<MonitorPlay size={16} />}
          title="优先直接播放"
          description="开启后播放器默认使用原始格式直接播放，不自动触发转码。"
          control={(
            <ToggleButton
              checked={sysSettings.prefer_direct_play}
              onChange={() => setSysSettings((s) => ({ ...s, prefer_direct_play: !s.prefer_direct_play }))}
            />
          )}
        />

        <SettingRow
          icon={<PlayCircle size={16} />}
          title="默认自动播放"
          description="开启后点击播放按钮进入播放界面时自动开始播放；关闭则进入后手动点击播放。"
          control={(
            <ToggleButton
              checked={sysSettings.default_autoplay}
              onChange={() => setSysSettings((s) => ({ ...s, default_autoplay: !s.default_autoplay }))}
            />
          )}
        />

        <SettingRow
          icon={<Scan size={16} />}
          title="扫描后预处理"
          description="扫描媒体库完成时自动触发视频预处理和字幕预处理。"
          control={(
            <ToggleButton
              checked={sysSettings.auto_preprocess_on_scan}
              onChange={() => setSysSettings((s) => ({ ...s, auto_preprocess_on_scan: !s.auto_preprocess_on_scan }))}
            />
          )}
        />

        <SettingRow
          icon={<Play size={16} />}
          title="自动转码播放"
          description="播放不支持直接播放的格式时自动触发实时转码。"
          control={(
            <ToggleButton
              checked={sysSettings.auto_transcode_on_play}
              onChange={() => setSysSettings((s) => ({ ...s, auto_transcode_on_play: !s.auto_transcode_on_play }))}
            />
          )}
        />

        <SettingRow
          icon={<EyeOff size={16} />}
          title="隐藏影片简介"
          description="开启后，视频详情页不再显示影片的剧情简介内容。"
          control={(
            <ToggleButton
              checked={sysSettings.hide_overview}
              onChange={() => setSysSettings((s) => ({ ...s, hide_overview: !s.hide_overview }))}
            />
          )}
        />

        <SettingRow
          icon={<UserX size={16} />}
          title="隐藏演职人员"
          description="开启后，视频详情页不再显示导演与演员等演职人员名单。"
          control={(
            <ToggleButton
              checked={sysSettings.hide_cast}
              onChange={() => setSysSettings((s) => ({ ...s, hide_cast: !s.hide_cast }))}
            />
          )}
        />

        <div className="border-t border-[var(--nv-border-subtle)] pt-4">
          {sysSettingsMsg && (
            <div className="mb-3">
              <AdminStatus tone={sysSettingsMsg.type === 'success' ? 'success' : 'danger'}>
                {sysSettingsMsg.type === 'success' ? <Check size={13} /> : <X size={13} />}
                {sysSettingsMsg.text}
              </AdminStatus>
            </div>
          )}
          <Button variant="primary" onClick={handleSaveSettings} loading={sysSettingsSaving}>
            {sysSettingsSaving ? <Loader2 size={15} className="animate-spin" /> : <Save size={15} />}
            {sysSettingsSaving ? t('admin.saving') : '保存设置'}
          </Button>
        </div>
      </AdminPanel>

      <AdminPanel
        title="页面内容宽度"
        description="调节桌面端主内容区的最大宽度（960px – 1920px），拖动滑块实时预览生效；仅影响桌面端，移动端保持原生布局。"
        icon={<Maximize2 size={18} />}
        className="hidden md:block"
        bodyClassName="space-y-4"
      >
        <div className="flex flex-wrap items-center gap-4">
          <input
            type="range"
            min={MIN_CONTENT_WIDTH}
            max={MAX_CONTENT_WIDTH}
            step={STEP_CONTENT_WIDTH}
            value={contentWidth}
            onChange={(event) => setContentWidth(parseInt(event.target.value, 10))}
            className="h-2 w-full max-w-xl cursor-pointer"
            style={{ accentColor: 'var(--nv-action-primary)' }}
            aria-label="页面内容最大宽度"
          />
          <div className="flex shrink-0 items-center gap-2">
            <Input
              type="number"
              min={MIN_CONTENT_WIDTH}
              max={MAX_CONTENT_WIDTH}
              step={STEP_CONTENT_WIDTH}
              value={widthDraft}
              onChange={(event) => {
                const value = event.target.value
                setWidthDraft(value)
                const parsed = parseInt(value, 10)
                if (Number.isFinite(parsed)) setContentWidth(parsed)
              }}
              onBlur={() => setWidthDraft(String(contentWidth))}
              className="w-28 text-right font-mono tabular-nums"
              aria-label="页面内容最大宽度（精确输入）"
            />
            <span className="font-mono text-sm text-[var(--nv-text-tertiary)]">px</span>
          </div>
        </div>
        <Button
          variant="secondary"
          size="sm"
          onClick={resetContentWidth}
        >
          <RefreshCw size={14} />
          恢复默认 {DEFAULT_CONTENT_WIDTH}px
        </Button>
      </AdminPanel>

      <AdminPanel
        title="剧集合并管理"
        description="检测并合并同名但分季的剧集记录，让多季内容统一展示。"
        icon={<Merge size={18} />}
        actions={(
          <>
            <Button
              variant="secondary"
              size="sm"
              onClick={handleCheckMergeCandidates}
              disabled={mergeCandidatesLoading || mergeLoading}
            >
              {mergeCandidatesLoading && <Loader2 size={14} className="animate-spin" />}
              {mergeCandidatesLoading ? t('common.detecting') : '检测可合并剧集'}
            </Button>
            <Button
              variant="primary"
              size="sm"
              onClick={handleAutoMerge}
              disabled={mergeLoading || mergeCandidatesLoading}
            >
              {mergeLoading ? <Loader2 size={14} className="animate-spin" /> : <Merge size={14} />}
              {mergeLoading ? t('common.merging') : '一键自动合并'}
            </Button>
          </>
        )}
        bodyClassName="space-y-4"
      >
        {mergeResult && (
          <AdminStatus tone={mergeResult.type === 'success' ? 'success' : mergeResult.type === 'error' ? 'danger' : 'active'}>
            {mergeResult.type === 'success' ? <Check size={13} /> : mergeResult.type === 'error' ? <X size={13} /> : <Merge size={13} />}
            {mergeResult.message}
            {mergeResult.groups_processed !== undefined && (
              <span>· {mergeResult.groups_processed} 组 / {mergeResult.total_merged} 条</span>
            )}
          </AdminStatus>
        )}

        {mergeCandidates && mergeCandidates.length > 0 && (
          <div className="overflow-hidden rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)]">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[640px] text-sm">
                <thead className="bg-[var(--nv-bg-surface-soft)] text-left text-xs text-[var(--nv-text-tertiary)]">
                  <tr>
                    <th className="px-4 py-3 font-semibold">系列名</th>
                    <th className="px-4 py-3 text-center font-semibold">重复条数</th>
                    <th className="px-4 py-3 font-semibold">包含的标题</th>
                  </tr>
                </thead>
                <tbody>
                  {mergeCandidates.map((group) => (
                    <tr key={group.normalized_title} className="border-t border-[var(--nv-border-subtle)]">
                      <td className="px-4 py-3 font-medium text-[var(--nv-text-primary)]">{group.normalized_title}</td>
                      <td className="px-4 py-3 text-center"><Tag tone="brand">{group.count}</Tag></td>
                      <td className="px-4 py-3 text-[var(--nv-text-tertiary)]">{group.series.map((series) => series.title).join('、')}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </AdminPanel>

      <AdminPanel
        title="全量备份还原"
        description="备份数据库、配置文件与业务资源目录到服务器本地，可下载到本地妥善保存，并随时通过上传备份文件还原。还原前会自动创建一份当前状态备份。"
        icon={<DatabaseBackup size={18} />}
        actions={(
          <>
            <input
              ref={restoreFileInputRef}
              type="file"
              accept=".zip,application/zip"
              className="hidden"
              onChange={handleRestoreFileChange}
            />
            <Button
              variant="secondary"
              size="sm"
              onClick={() => restoreFileInputRef.current?.click()}
              disabled={backupCreating || backupsLoading}
            >
              <Upload size={14} />
              上传并还原
            </Button>
            <Button
              variant="secondary"
              size="sm"
              onClick={loadBackups}
              disabled={backupsLoading || backupCreating}
            >
              {backupsLoading ? <Loader2 size={14} className="animate-spin" /> : <RefreshCw size={14} />}
              {backupsLoading ? t('common.reading') : '刷新列表'}
            </Button>
            <Button
              variant="primary"
              size="sm"
              onClick={handleCreateBackup}
              disabled={backupCreating || backupsLoading}
            >
              {backupCreating ? <Loader2 size={14} className="animate-spin" /> : <DatabaseBackup size={14} />}
              {backupCreating ? t('common.backingUp') : '立即备份'}
            </Button>
          </>
        )}
        bodyClassName="space-y-4"
      >
        {backupMsg && (
          <AdminStatus tone={backupMsg.type === 'success' ? 'success' : backupMsg.type === 'error' ? 'danger' : 'active'}>
            {backupMsg.type === 'success' ? <Check size={13} /> : backupMsg.type === 'error' ? <X size={13} /> : <ArchiveRestore size={13} />}
            {backupMsg.text}
          </AdminStatus>
        )}

        {backups && backups.length > 0 ? (
          <div className="overflow-hidden rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)]">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[680px] text-sm">
                <thead className="bg-[var(--nv-bg-surface-soft)] text-left text-xs text-[var(--nv-text-tertiary)]">
                  <tr>
                    <th className="px-4 py-3 font-semibold">备份文件</th>
                    <th className="px-4 py-3 text-center font-semibold">{t('common.version')}</th>
                    <th className="px-4 py-3 text-right font-semibold">{t('common.size')}</th>
                    <th className="px-4 py-3 font-semibold">{t('common.createdAt')}</th>
                    <th className="px-4 py-3 text-right font-semibold">{t('common.operation')}</th>
                  </tr>
                </thead>
                <tbody>
                  {backups.map((backup) => (
                    <tr key={backup.name} className="border-t border-[var(--nv-border-subtle)]">
                      <td className="px-4 py-3 font-mono text-xs text-[var(--nv-text-primary)]">{backup.name}</td>
                      <td className="px-4 py-3 text-center">
                        <Tag tone="brand">{backup.version || '-'}</Tag>
                      </td>
                      <td className="px-4 py-3 text-right font-mono text-xs text-[var(--nv-text-secondary)]">{formatBytes(backup.size)}</td>
                      <td className="px-4 py-3 text-xs text-[var(--nv-text-tertiary)]">
                        {new Date(backup.created_at).toLocaleString()}
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex items-center justify-end gap-1.5">
                          <Button
                            variant="secondary"
                            size="sm"
                            onClick={() => handleDownloadBackup(backup.name)}
                          >
                            <Download size={13} />
                            
                            {t('common.download')}
                          </Button>
                          <Button
                            variant="secondary"
                            size="sm"
                            onClick={() => openBackupRestore(backup.name)}
                            disabled={backupCreating}
                          >
                            <ArchiveRestore size={13} />
                            还原
                          </Button>
                          <Button
                            variant="danger"
                            size="sm"
                            onClick={() => handleDeleteBackup(backup.name)}
                          >
                            <Trash2 size={13} />
                            
                            {t('common.delete')}
                          </Button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : (
          <p className="text-xs leading-6 text-[var(--nv-text-tertiary)]">
            {backups === null ? '点击「刷新列表」或「立即备份」加载备份记录。' : '暂无备份，点击「立即备份」创建第一份全量备份。'}
          </p>
        )}
      </AdminPanel>

      <AdminPanel
        title="危险区域"
        description="这些操作会永久改变服务器数据，请确认影响范围后再执行。"
        icon={<ShieldAlert size={18} />}
        className="border-[color-mix(in_srgb,var(--nv-status-danger)_24%,var(--nv-border-subtle))]"
      >
        <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="min-w-0 flex-1">
            <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">一键彻底清空所有数据</h4>
            <p className="mt-1 text-xs leading-6 text-[var(--nv-text-tertiary)]">
              清除用户数据、元数据、观看历史、收藏、播放列表、评论、缓存、媒体库配置和系统设置。
              磁盘影视文件与当前管理员账号会保留，此操作不可撤销。
            </p>
          </div>
          <Button variant="danger" size="sm" onClick={() => { setClearDialogOpen(true); setClearResult(null) }}>
            <Trash2 size={14} />
            清空数据
          </Button>
        </div>

        {clearResult && (
          <div className="mt-4 space-y-3 border-t border-[var(--nv-border-subtle)] pt-4">
            <AdminStatus tone={clearResult.status === 'success' ? 'success' : clearResult.status === 'partial' ? 'warning' : 'danger'}>
              {clearResult.status === 'success' ? <Check size={13} /> : clearResult.status === 'partial' ? <AlertTriangle size={13} /> : <X size={13} />}
              {clearResult.message}
            </AdminStatus>

            {clearResult.details.length > 0 && (
              <div className="max-h-64 overflow-auto rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)]">
                <table className="w-full min-w-[520px] text-xs">
                  <thead className="sticky top-0 bg-[var(--nv-bg-elevated)] text-[var(--nv-text-tertiary)]">
                    <tr>
                      <th className="px-3 py-2 text-left font-semibold">数据类型</th>
                      <th className="px-3 py-2 text-right font-semibold">清理条数</th>
                      <th className="px-3 py-2 text-center font-semibold">{t('common.status')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {clearResult.details.map((detail) => (
                      <tr key={detail.table} className="border-t border-[var(--nv-border-subtle)]">
                        <td className="px-3 py-2 text-[var(--nv-text-primary)]">{detail.table}</td>
                        <td className="px-3 py-2 text-right font-mono text-[var(--nv-text-secondary)]">{detail.cleared}</td>
                        <td className="px-3 py-2 text-center">
                          <Tag tone={detail.status === 'success' ? 'success' : 'danger'} title={detail.message}>
                            {detail.status === 'success' ? t('common.successState') : t('common.failed')}
                          </Tag>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            <div className="flex flex-wrap gap-2">
              <Tag tone="success">{t('common.successState')} {clearResult.success_count} 项</Tag>
              {clearResult.error_count > 0 && <Tag tone="danger">{t('common.failed')} {clearResult.error_count} 项</Tag>}
              <Tag>共清理 {clearResult.total_cleared} 条记录</Tag>
            </div>
          </div>
        )}
      </AdminPanel>

      <Modal
        open={clearDialogOpen}
        onClose={() => {
          if (!clearLoading) {
            setClearDialogOpen(false)
            setClearConfirmText('')
          }
        }}
        size="sm"
        closeOnBackdrop={!clearLoading}
        closeOnEscape={!clearLoading}
        ariaLabel="确认彻底清空所有数据"
      >
        <ModalHeader
          title="确认彻底清空所有数据"
          description="此操作不可撤销，将彻底清除服务器业务数据。"
          icon={<AlertTriangle size={18} className="text-[var(--nv-status-danger)]" />}
          onClose={clearLoading ? undefined : () => {
            setClearDialogOpen(false)
            setClearConfirmText('')
          }}
        />
        <ModalBody className="space-y-4">
          <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4 text-xs leading-6 text-[var(--nv-text-tertiary)]">
            <p className="font-semibold text-[var(--nv-text-secondary)]">将彻底清除：</p>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              <li>观看历史、收藏、播放列表、书签和评论</li>
              <li>媒体与剧集记录、元数据、海报与缓存</li>
              <li>刮削、转码、AI、分享、同步等业务数据</li>
              <li>媒体库配置、系统设置和其他用户账号</li>
            </ul>
            <p className="mt-3 font-semibold text-[var(--nv-status-success)]">磁盘影视文件和当前管理员账号会保留。</p>
          </div>
          <div>
            <label htmlFor="clear-confirm" className="mb-2 block text-xs font-semibold text-[var(--nv-text-secondary)]">
              
              {t('common.pleaseInput')} <span className="text-[var(--nv-status-danger)]">彻底清空</span> 以确认
            </label>
            <Input
              id="clear-confirm"
              value={clearConfirmText}
              onChange={(event) => setClearConfirmText(event.target.value)}
              placeholder="彻底清空"
              disabled={clearLoading}
              invalid={clearConfirmText.length > 0 && clearConfirmText !== '彻底清空'}
              autoFocus
            />
          </div>
        </ModalBody>
        <ModalFooter>
          <Button
            variant="secondary"
            onClick={() => {
              setClearDialogOpen(false)
              setClearConfirmText('')
            }}
            disabled={clearLoading}
          >
            
            {t('common.cancel')}
          </Button>
          <Button
            variant="danger"
            onClick={handleClearAllData}
            disabled={clearConfirmText !== '彻底清空' || clearLoading}
            loading={clearLoading}
          >
            {clearLoading ? <Loader2 size={14} className="animate-spin" /> : <Trash2 size={14} />}
            {clearLoading ? '正在清理...' : '彻底清空'}
          </Button>
        </ModalFooter>
      </Modal>

      <Modal
        open={restoreDialogOpen}
        onClose={() => {
          if (!restoreLoading) {
            setRestoreDialogOpen(false)
            setRestoreConfirmText('')
          }
        }}
        size="sm"
        closeOnBackdrop={!restoreLoading}
        closeOnEscape={!restoreLoading}
        ariaLabel="确认全量还原"
      >
        <ModalHeader
          title="确认全量还原"
          description="此操作会覆盖当前服务器数据，请确认影响范围后再执行。"
          icon={<AlertTriangle size={18} className="text-[var(--nv-status-danger)]" />}
          onClose={restoreLoading ? undefined : () => {
            setRestoreDialogOpen(false)
            setRestoreConfirmText('')
          }}
        />
        <ModalBody className="space-y-4">
          <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4 text-xs leading-6 text-[var(--nv-text-tertiary)]">
            <p className="font-semibold text-[var(--nv-text-secondary)]">将执行：</p>
            <ul className="mt-2 list-disc space-y-1 pl-5">
              <li>覆盖配置文件、数据文件与业务资源目录</li>
              <li>数据库将替换为备份版本，<span className="text-[var(--nv-status-warning)]">重启服务后生效</span></li>
              <li>还原前会自动创建一份当前状态备份（可在列表中下载）</li>
            </ul>
            {restoreFile && (
              <p className="mt-3">
                还原来源（上传）：<span className="font-mono text-[var(--nv-text-primary)]">{restoreFile.name}</span>
              </p>
            )}
            {restoreTarget && (
              <p className="mt-3">
                还原来源（服务器备份）：<span className="font-mono text-[var(--nv-text-primary)]">{restoreTarget}</span>
              </p>
            )}
            <p className="mt-3 font-semibold text-[var(--nv-status-danger)]">提示：请先下载重要数据备份到本地，再执行还原。</p>
          </div>
          <div>
            <label htmlFor="restore-confirm" className="mb-2 block text-xs font-semibold text-[var(--nv-text-secondary)]">
              
              {t('common.pleaseInput')} <span className="text-[var(--nv-status-danger)]">确认还原</span> 以确认
            </label>
            <Input
              id="restore-confirm"
              value={restoreConfirmText}
              onChange={(event) => setRestoreConfirmText(event.target.value)}
              placeholder="确认还原"
              disabled={restoreLoading}
              invalid={restoreConfirmText.length > 0 && restoreConfirmText !== '确认还原'}
              autoFocus
            />
          </div>
        </ModalBody>
        <ModalFooter>
          <Button
            variant="secondary"
            onClick={() => {
              setRestoreDialogOpen(false)
              setRestoreConfirmText('')
            }}
            disabled={restoreLoading}
          >
            
            {t('common.cancel')}
          </Button>
          <Button
            variant="danger"
            onClick={handleConfirmRestore}
            disabled={restoreConfirmText !== '确认还原' || restoreLoading}
            loading={restoreLoading}
          >
            {restoreLoading ? <Loader2 size={14} className="animate-spin" /> : <ArchiveRestore size={14} />}
            {restoreLoading ? '正在还原...' : '确认还原'}
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  )
}

function extractApiError(err: unknown, fallback: string): string {
  const axiosErr = err as { response?: { data?: { error?: string } } }
  return axiosErr?.response?.data?.error || (err instanceof Error ? err.message : fallback) || fallback
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const value = bytes / Math.pow(1024, i)
  return `${value >= 100 ? value.toFixed(0) : value.toFixed(1)} ${units[i]}`
}

function ProgressItem({
  title,
  meta,
  message,
  progress,
  tone = 'active',
}: {
  title: string
  meta: string
  message?: string
  progress?: number
  tone?: 'active' | 'warning'
}) {
  const value = progress === undefined ? undefined : Math.max(0, Math.min(100, progress))
  return (
    <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-semibold text-[var(--nv-text-primary)]">{title}</span>
        <AdminStatus tone={tone}>{meta}</AdminStatus>
      </div>
      {value !== undefined && (
        <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-[var(--nv-bg-control)]">
          <div
            className={`h-full rounded-full transition-[width] duration-300 ${tone === 'warning' ? 'bg-[var(--nv-status-warning)]' : 'bg-[var(--nv-action-primary)]'}`}
            style={{ width: `${value}%` }}
          />
        </div>
      )}
      {message && <p className="mt-2 text-xs leading-5 text-[var(--nv-text-tertiary)]">{message}</p>}
    </div>
  )
}

function MetricCard({
  icon,
  label,
  value,
  detail,
  status,
}: {
  icon: React.ReactNode
  label: string
  value: string
  detail?: string
  status?: 'success' | 'warning'
}) {
  return (
    <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4">
      <div className="flex items-center gap-2 text-xs text-[var(--nv-text-tertiary)]">
        <span className="text-[var(--nv-action-primary)]">{icon}</span>
        {label}
      </div>
      <div className="mt-2 flex items-center gap-2">
        <p className="text-lg font-bold text-[var(--nv-text-primary)]">{value}</p>
        {status && <Tag tone={status}>{status === 'success' ? t('common.available') : 'CPU'}</Tag>}
      </div>
      {detail && <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">{detail}</p>}
    </div>
  )
}

function MemoryMetric({ systemInfo }: { systemInfo: SystemInfo }) {
  const safeInfo = (systemInfo && typeof systemInfo === 'object' ? systemInfo : {}) as SystemInfo
  const memory = (safeInfo.memory ?? {}) as SystemInfo['memory']
  const processMB = memory.process_used_mb ?? memory.sys_mb ?? memory.alloc_mb ?? 0
  const hostTotalMB = memory.system_total_mb
  const pct = memory.process_used_percent ?? (hostTotalMB ? (processMB / hostTotalMB) * 100 : 0)
  const pctText = pct < 1 ? pct.toFixed(2) : pct.toFixed(1)
  const fmt = (mb: number) => mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`
  const tone = pct > 50 ? 'danger' : pct > 20 ? 'warning' : 'success'

  return (
    <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-border-subtle)] bg-[var(--nv-bg-surface-soft)] p-4">
      <div className="flex items-center gap-2 text-xs text-[var(--nv-text-tertiary)]">
        <HardDrive size={16} className="text-[var(--nv-action-primary)]" />
        进程内存
      </div>
      <p className="mt-2 text-lg font-bold text-[var(--nv-text-primary)]">{fmt(processMB)}</p>
      {hostTotalMB && (
        <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-[var(--nv-bg-control)]">
          <div
            className={`h-full rounded-full ${tone === 'danger' ? 'bg-[var(--nv-status-danger)]' : tone === 'warning' ? 'bg-[var(--nv-status-warning)]' : 'bg-[var(--nv-status-success)]'}`}
            style={{ width: `${Math.min(Math.max(pct, 0.5), 100)}%` }}
          />
        </div>
      )}
      <p className="mt-1 text-xs text-[var(--nv-text-tertiary)]">
        {hostTotalMB ? `占主机 ${pctText}% · ` : ''}堆 {(memory.alloc_mb ?? 0).toFixed(1)} MB
      </p>
    </div>
  )
}

function SettingRow({
  icon,
  title,
  description,
  control,
  children,
}: {
  icon: React.ReactNode
  title: string
  description: string
  control?: React.ReactNode
  children?: React.ReactNode
}) {
  return (
    <div className="border-b border-[var(--nv-border-subtle)] py-5 last:border-b-0">
      <div className="flex items-start justify-between gap-4">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2 text-[var(--nv-action-primary)]">
            {icon}
            <h4 className="text-sm font-semibold text-[var(--nv-text-primary)]">{title}</h4>
          </div>
          <p className="mt-1 text-xs leading-5 text-[var(--nv-text-tertiary)]">{description}</p>
        </div>
        {control && <div className="shrink-0">{control}</div>}
      </div>
      {children && <div className="mt-3">{children}</div>}
    </div>
  )
}

function ToggleButton({ checked, onChange }: { checked: boolean; onChange: () => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      onClick={onChange}
      className="relative inline-flex h-6 w-11 shrink-0 rounded-full border outline-none transition-[background-color,border-color] duration-200 focus-visible:border-[var(--nv-action-primary)] focus-visible:shadow-[var(--nv-shadow-focus)]"
      style={{
        background: checked ? 'var(--nv-action-primary)' : 'var(--nv-bg-control)',
        borderColor: checked ? 'var(--nv-action-primary)' : 'var(--nv-border-default)',
      }}
    >
      <span
        className="pointer-events-none absolute top-[2px] h-[18px] w-[18px] rounded-full bg-[var(--nv-bg-elevated)] shadow-sm transition-transform duration-200"
        style={{ transform: checked ? 'translateX(20px)' : 'translateX(2px)' }}
      />
    </button>
  )
}
