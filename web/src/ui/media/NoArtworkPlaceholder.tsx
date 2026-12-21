import { useTranslation } from '@/i18n'
import { Film, Layers, Tv } from 'lucide-react'
import clsx from 'clsx'

/**
 * 无图占位（电影 / 剧集 / 合集通用）。
 *
 * 此前各处（MediaCard、CollectionCard、CollectionMovieBrowser、BrowsePage）
 * 都是手写「图标 + 暂无海报文字」，缺少视觉层次，网格里成片出现时会显得单薄。
 * 这里抽成共享组件，统一为「顶部光晕 + 玻璃质感徽记 + 弱化文字」三层结构：
 *   - 光晕让占位与主色体系同源，网格里不突兀；
 *   - 徽记用半透明面板承载图标，比裸图标更有重量感；
 *   - 文字降到 tertiary 且不喧宾夺主。
 *
 * 配色全部走 --nv-* 令牌，light / dark 双主题自动适配。
 */
export type NoArtworkIcon = 'film' | 'tv' | 'layers'

export interface NoArtworkPlaceholderProps {
  /** 占位图标类型：电影 / 剧集 / 合集 */
  icon?: NoArtworkIcon
  /** 尺寸：md（标准卡片）/ sm（紧凑网格） */
  size?: 'md' | 'sm'
  className?: string
}

export function NoArtworkPlaceholder({
  icon = 'film',
  size = 'md',
  className,
}: NoArtworkPlaceholderProps) {
  const { t } = useTranslation()
  const Icon = icon === 'tv' ? Tv : icon === 'layers' ? Layers : Film
  const iconSize = size === 'sm' ? 18 : 22

  return (
    <div className={clsx('nv-no-artwork', size === 'sm' && 'nv-no-artwork--sm', className)}>
      {/* 顶部主色光晕：让占位与品牌色同源，避免大片空白显得「缺图」 */}
      <span className="nv-no-artwork__glow" aria-hidden="true" />
      {/* 玻璃徽记：为图标提供承载体，避免裸图标漂浮 */}
      <span className="nv-no-artwork__mark" aria-hidden="true">
        <Icon size={iconSize} />
      </span>
      <span className="nv-no-artwork__label">{t('common.noPoster')}</span>
    </div>
  )
}

export default NoArtworkPlaceholder
