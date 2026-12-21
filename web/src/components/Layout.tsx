import { Link, Outlet, useLocation } from 'react-router-dom'
import { t, useI18nStore } from '@/i18n'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Clock3, Heart, Moon, Sun, Bookmark } from 'lucide-react'
import Sidebar from './Sidebar'
import BackToTop from './BackToTop'
import { PageContainer } from './design-system'
import { AppShell, PageHeader } from '@/ui'
import { useThemeStore } from '@/stores/theme'
import { useContentWidthStore, MOBILE_BREAKPOINT } from '@/stores/contentWidth'

const SCROLL_KEY_PREFIX = 'nowen_scroll_'
const SIDEBAR_COLLAPSED_KEY = 'nowen_sidebar_collapsed'
const WIDE_PAGE_PREFIXES = ['/files', '/preprocess', '/admin', '/collections', '/media/', '/series/', '/person/']

// 值为 i18n key，在 resolveTitle 中通过 t() 解析，保证语言切换响应式。
const TITLE_BY_PREFIX: Array<[string, string]> = [
  ['/browse', 'nav.mediaLibrary'],
  ['/search', 'common.search'],
  ['/favorites', 'media.favorite'],
  ['/watch-later', 'watchLater.title'],
  ['/history', 'nav.history'],
  ['/playlists', 'nav.playlists'],
  ['/collections', 'media.collection'],
  ['/files', 'nav.files'],
  ['/preprocess', 'nav.taskCenter'],
  ['/admin', 'nav.managementCenter'],
  ['/stats', 'nav.statsShort'],
  ['/profile', 'user.profile'],
  ['/my', 'nav.mine'],
  ['/library/', 'nav.libraries'],
  ['/series/', 'nav.seriesDetail'],
  ['/media/', 'nav.mediaDetail'],
  ['/person/', 'nav.personDetail'],
]

const SAFE_INLINE_STYLE = {
  paddingInlineStart: 'max(var(--nv-page-gutter), env(safe-area-inset-left, 0px))',
  paddingInlineEnd: 'max(var(--nv-page-gutter), env(safe-area-inset-right, 0px))',
} as const

function resolveTitle(pathname: string) {
  if (pathname === '/') return t('nav.home')
  const key = TITLE_BY_PREFIX.find(([prefix]) => pathname.startsWith(prefix))?.[1]
  return key ? t(key) : 'Fan-Video'
}

function readInitialSidebarCollapsed() {
  try {
    return window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

// 顶栏右上角的主题切换按钮：与侧栏底部按钮共用同一 store，功能完全一致
function ThemeToggleButton() {
  const { theme, toggleTheme } = useThemeStore()
  const isDark = theme === 'dark'
  const label = isDark ? t('nav.switchLight') : t('nav.switchDark')
  return (
    <button
      type="button"
      onClick={toggleTheme}
      className="nv-page-header-action"
      aria-label={label}
      aria-pressed={!isDark}
      title={label}
    >
      {isDark ? <Sun size={15} aria-hidden="true" /> : <Moon size={15} aria-hidden="true" />}
    </button>
  )
}

function ApplicationTopBar() {
  const location = useLocation()
  const isHomeRoute = location.pathname === '/'
  const locale = useI18nStore((s) => s.locale)
  const title = useMemo(() => resolveTitle(location.pathname), [location.pathname, locale])

  const actions = (
    <>
      <Link to="/history" className="nv-page-header-action nv-page-header-action--label" aria-label={t('nav.history')} title={t('nav.history')}>
        <Clock3 size={15} aria-hidden="true" />
        <span>{t('nav.history')}</span>
      </Link>
      <Link to="/favorites" className="nv-page-header-action nv-page-header-action--label" aria-label={t('nav.favorites')} title={t('nav.favorites')}>
        <Heart size={15} aria-hidden="true" />
        <span>{t('nav.favorites')}</span>
      </Link>
      <Link to="/watch-later" className="nv-page-header-action nv-page-header-action--label" aria-label={t('watchLater.title')} title={t('watchLater.title')}>
        <Bookmark size={15} aria-hidden="true" />
        <span>{t('watchLater.title')}</span>
      </Link>
      <ThemeToggleButton />
    </>
  )

  return (
    <PageHeader
      title={title}
      subtitle={isHomeRoute ? '精选推荐 · 精彩不断' : undefined}
      showSearch={false}
      showSearchShortcut={false}
      actions={actions}
      className="nv-topbar--navigation-only"
      style={SAFE_INLINE_STYLE}
    />
  )
}

export default function Layout() {
  const location = useLocation()
  const mainRef = useRef<HTMLElement>(null)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(readInitialSidebarCollapsed)
  const contentWidth = useContentWidthStore((state) => state.width)
  const [isDesktop, setIsDesktop] = useState(() => window.innerWidth > MOBILE_BREAKPOINT)
  const isWidePage = WIDE_PAGE_PREFIXES.some((prefix) => location.pathname.startsWith(prefix))
  const usesLocalDetailChrome = location.pathname.startsWith('/media/') || location.pathname.startsWith('/series/')

  useEffect(() => {
    const mediaQuery = window.matchMedia(`(min-width: ${MOBILE_BREAKPOINT + 1}px)`)
    const update = () => setIsDesktop(mediaQuery.matches)
    update()
    mediaQuery.addEventListener('change', update)
    return () => mediaQuery.removeEventListener('change', update)
  }, [])

  // Constrain and center the whole app shell (sidebar + main) so the content
  // block stays centered in the viewport when the main width shrinks. The
  // sidebar keeps its own fixed width (--nv-rail-width); only the main content
  // region's available width is controlled by the slider.
  const shellWidthStyle = isDesktop
    ? {
        maxWidth: `calc(${contentWidth}px + var(--nv-rail-width))`,
        marginInline: 'auto',
      }
    : undefined

  useEffect(() => {
    try {
      window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, sidebarCollapsed ? '1' : '0')
    } catch {
      // Storage may be unavailable in privacy-restricted browser contexts.
    }
  }, [sidebarCollapsed])

  useEffect(() => {
    const mainEl = mainRef.current
    if (!mainEl) return
    const currentKey = SCROLL_KEY_PREFIX + location.pathname + location.search
    const savedPos = sessionStorage.getItem(currentKey)
    requestAnimationFrame(() => {
      mainEl.scrollTop = savedPos ? parseInt(savedPos, 10) : 0
    })
  }, [location.pathname, location.search])

  useEffect(() => {
    const mainEl = mainRef.current
    if (!mainEl) return
    let ticking = false
    const handleScroll = () => {
      if (ticking) return
      ticking = true
      requestAnimationFrame(() => {
        sessionStorage.setItem(
          SCROLL_KEY_PREFIX + location.pathname + location.search,
          String(mainEl.scrollTop),
        )
        ticking = false
      })
    }
    mainEl.addEventListener('scroll', handleScroll, { passive: true })
    return () => mainEl.removeEventListener('scroll', handleScroll)
  }, [location.pathname, location.search])

  return (
    <AppShell
      sidebar={(
        <Sidebar
          collapsed={sidebarCollapsed}
          onCollapsedChange={setSidebarCollapsed}
        />
      )}
      sidebarCollapsed={sidebarCollapsed}
      style={shellWidthStyle}
    >
      <main
        ref={mainRef}
        id="main-scroll-container"
        className="nv-main-scroll relative min-w-0 flex-1 overflow-y-auto overscroll-contain"
      >
        {!usesLocalDetailChrome && <ApplicationTopBar />}
        <PageContainer
          width={isWidePage ? 'wide' : 'content'}
          className={usesLocalDetailChrome ? 'nv-page-container--detail' : undefined}
          style={SAFE_INLINE_STYLE}
        >
          <Outlet />
        </PageContainer>
        <BackToTop />
      </main>
    </AppShell>
  )
}
