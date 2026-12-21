import { Link } from 'react-router-dom'
import { t } from '@/i18n'
import { CheckCircle2, Clapperboard, Database, Play, Tv2 } from 'lucide-react'
import type { Media, Series, WatchHistory } from '@/types'
import { buttonClassName } from '@/components/design-system'

type SeriesDetailSidebarProps = {
  series: Series
  episodes: Media[]
  historyMap: Record<string, WatchHistory>
  playEpisode: Media | null
  playLabel: string
}

function isCompleted(history?: WatchHistory) {
  if (!history) return false
  if (history.completed) return true
  return history.duration > 0 && history.position / history.duration >= 0.9
}

function episodeCode(episode?: Media | null) {
  if (!episode) return '—'
  return episode.episode_title || episode.title
}

export default function SeriesDetailSidebar({ series, episodes, historyMap, playEpisode, playLabel }: SeriesDetailSidebarProps) {
  const watchedCount = episodes.filter((episode) => isCompleted(historyMap[episode.id])).length
  const inProgressCount = episodes.filter((episode) => {
    const history = historyMap[episode.id]
    return !!history && history.position > 0 && !isCompleted(history)
  }).length
  const progress = episodes.length > 0 ? Math.round((watchedCount / episodes.length) * 100) : 0
  const hasSources = series.tmdb_id > 0 || Boolean(series.douban_id) || series.bangumi_id > 0

  return (
    <aside className="nv-series-detail-sidebar" aria-label="剧集状态与信息">
      <section className="nv-series-sidebar-card nv-series-progress-card">
        <div className="nv-series-sidebar-eyebrow"><Clapperboard size={12} aria-hidden="true" />  {t('sync.syncProgress')}</div>
        <div className="nv-series-sidebar-heading-row">
          <div>
            <h2>{t('sync.syncProgress')}</h2>
            <p>{episodes.length > 0 ? `已看 ${watchedCount} / ${episodes.length}` : '暂无可播放视频'}</p>
          </div>
          <span className="nv-series-progress-value">{progress}%</span>
        </div>
        <div className="nv-series-progress-track" aria-label={`观看进度 ${progress}%`}>
          <span style={{ width: `${progress}%` }} />
        </div>
        <div className="nv-series-progress-meta">
          <span>{t('common.current')} {episodeCode(playEpisode)}</span>
          {inProgressCount > 0 && <span>{inProgressCount} 个进行中</span>}
        </div>
        {playEpisode && (
          <Link to={`/play/${playEpisode.id}`} className={`${buttonClassName({ variant: 'primary', size: 'sm' })} nv-series-sidebar-play`}>
            <Play size={14} fill="currentColor" aria-hidden="true" />
            <span>{playLabel}</span>
          </Link>
        )}
      </section>

      <section className="nv-series-sidebar-card">
        <div className="nv-series-sidebar-eyebrow"><Tv2 size={12} aria-hidden="true" />  {t('media.seriesInfo')}</div>
        <h2>{t('media.seriesInfo')}</h2>
        <dl className="nv-series-sidebar-facts">
          <div><dt>内容数</dt><dd><span className="text-[var(--nv-status-warning)] font-bold">{series.episode_count || episodes.length || 0}</span> 项</dd></div>
          {series.year > 0 && <div><dt>{t('media.year')}</dt><dd>{series.year}</dd></div>}
          {series.country && <div><dt>{t('common.region')}</dt><dd>{series.country}</dd></div>}
          {series.language && <div><dt>{t('nav.language')}</dt><dd>{series.language}</dd></div>}
          {series.studio && <div><dt>制作</dt><dd title={series.studio}>{series.studio}</dd></div>}
        </dl>
      </section>

      <section className="nv-series-sidebar-card">
        <div className="nv-series-sidebar-eyebrow"><Database size={12} aria-hidden="true" /> 元数据</div>
        <h2>元数据来源</h2>
        {hasSources ? (
          <div className="nv-series-source-list">
            {series.tmdb_id > 0 && (
              <a href={`https://www.themoviedb.org/tv/${series.tmdb_id}`} target="_blank" rel="noopener noreferrer">
                <span>TMDb</span><strong>#{series.tmdb_id}</strong>
              </a>
            )}
            {series.douban_id && (
              <a href={`https://movie.douban.com/subject/${series.douban_id}/`} target="_blank" rel="noopener noreferrer">
                <span>{t('mediaDetail.doubanLabel')}</span><strong>#{series.douban_id}</strong>
              </a>
            )}
            {series.bangumi_id > 0 && (
              <a href={`https://bgm.tv/subject/${series.bangumi_id}`} target="_blank" rel="noopener noreferrer">
                <span>Bangumi</span><strong>#{series.bangumi_id}</strong>
              </a>
            )}
          </div>
        ) : (
          <div className="nv-series-source-empty"><CheckCircle2 size={15} aria-hidden="true" /> 暂无外部元数据匹配</div>
        )}
      </section>
    </aside>
  )
}
