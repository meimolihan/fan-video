import { useNavigate } from 'react-router-dom'
import { useAuthStore } from '@/stores/auth'
import { useThemeStore } from '@/stores/theme'
import {useTranslation} from '@/i18n'
import { BottomNavigation, NavigationRailLink, NavigationRailSection } from '@/ui'
import {
  Bookmark,
  ChevronLeft,
  ChevronRight,
  Film,
  Heart,
  Home,
  Layers,
  LogOut,
  Moon,
  Search,
  Settings,
  Sun,
  UserRound,
} from 'lucide-react'
import sidebarLogo from '@/assets/sidebar-logo.png'

interface SidebarProps {
  isMobileOpen?: boolean
  onMobileClose?: () => void
  collapsed?: boolean
  onCollapsedChange?: (collapsed: boolean) => void
}

export default function Sidebar({ collapsed = false, onCollapsedChange }: SidebarProps) {
  const { user, logout } = useAuthStore()
  const { theme, toggleTheme } = useThemeStore()
  const { t } = useTranslation()
  const navigate = useNavigate()
  const isDarkTheme = theme === 'dark'
  const themeActionLabel = isDarkTheme ? t('nav.switchToLight') : t('nav.switchToDark')
  const collapseActionLabel = collapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')

  const displayName = user?.nickname?.trim() || user?.username || 'Admin'
  const initials = displayName.slice(0, 1).toUpperCase()
  const mobileNavigationItems = [
    { to: '/', end: true, icon: <Home size={18} aria-hidden="true" />, label: t('nav.home') },
    {
      to: '/browse',
      icon: <Film size={18} aria-hidden="true" />,
      label: t('nav.mediaLibrary'),
      activeOn: ['/media/', '/series/', '/collections/'],
    },
    { to: '/search', icon: <Search size={18} aria-hidden="true" />, label: t('nav.search') },
    { to: '/my', icon: <UserRound size={18} aria-hidden="true" />, label: t('nav.mine') },
  ]

  const handleLogout = () => {
    logout()
    navigate('/login')
  }

  return (
    <>
      <aside id="main-sidebar" className="nv-rail" aria-label={t('nav.mainNav')} data-collapsed={collapsed ? 'true' : 'false'}>
        <div className="nv-rail-brand-row">
          <div className="nv-rail-brand" aria-hidden="true">
            <img
              src={sidebarLogo}
              alt=""
              className="h-full w-full object-cover rounded-[inherit]"
              draggable={false}
            />
          </div>
          <div className="nv-rail-brand-copy">
            <strong>Fan-Video</strong>
            <span>MEDIA LIBRARY</span>
          </div>
          {onCollapsedChange && (
            <button
              type="button"
              className="nv-rail-collapse-toggle"
              onClick={() => onCollapsedChange(!collapsed)}
              aria-label={collapseActionLabel}
              aria-controls="main-sidebar"
              aria-expanded={!collapsed}
              title={collapseActionLabel}
            >
              {collapsed
                ? <ChevronRight size={15} aria-hidden="true" />
                : <ChevronLeft size={15} aria-hidden="true" />}
            </button>
          )}
        </div>

        <nav className="nv-rail-scroll">
          <NavigationRailSection>
            <NavigationRailLink to="/" end icon={<Home size={17} aria-hidden="true" />} label={t('nav.home')} />
            <NavigationRailLink to="/browse" icon={<Film size={17} aria-hidden="true" />} label={t('nav.mediaLibrary')} />
            <NavigationRailLink to="/collections" icon={<Layers size={17} aria-hidden="true" />} label={t('media.collection')} />
            <NavigationRailLink to="/search" icon={<Search size={17} aria-hidden="true" />} label={t('nav.search')} />
            <NavigationRailLink to="/my" icon={<UserRound size={17} aria-hidden="true" />} label={t('nav.mine')} />
          </NavigationRailSection>

          <NavigationRailSection title={t('nav.myList')}>
            <NavigationRailLink to="/favorites" icon={<Heart size={17} aria-hidden="true" />} label={t('media.favorite')} />
            <NavigationRailLink to="/watch-later" icon={<Bookmark size={17} aria-hidden="true" />} label={t('watchLater.title')} />
          </NavigationRailSection>

          {user?.role === 'admin' && (
            <NavigationRailSection title={t('common.more')}>
              <NavigationRailLink to="/admin" icon={<Settings size={17} aria-hidden="true" />} label={t('nav.managementCenter')} />
            </NavigationRailSection>
          )}
        </nav>

        <div className="nv-rail-footer">
          <button
            type="button"
            className="nv-rail-profile"
            onClick={() => navigate('/profile')}
            aria-label={t('nav.openProfile')}
            title={collapsed ? `${displayName} · ${user?.role === 'admin' ? 'admin' : 'user'}` : undefined}
          >
            <div className="nv-rail-avatar" aria-hidden="true">{initials}</div>
            <div className="nv-rail-profile-copy">
              <strong>{displayName}</strong>
              <span>{user?.role === 'admin' ? 'admin' : 'user'}</span>
            </div>
          </button>
          <div className="nv-rail-footer-actions">
            <button
              type="button"
              className="nv-rail-action"
              onClick={() => navigate(user?.role === 'admin' ? '/admin' : '/profile')}
              aria-label={user?.role === 'admin' ? t('nav.managementCenter') : t('user.profile')}
              title={user?.role === 'admin' ? t('nav.managementCenter') : t('user.profile')}
            >
              <Settings size={16} aria-hidden="true" />
            </button>
            <button
              type="button"
              className="nv-rail-action"
              onClick={toggleTheme}
              aria-label={themeActionLabel}
              aria-pressed={!isDarkTheme}
              title={themeActionLabel}
            >
              {isDarkTheme ? <Sun size={16} aria-hidden="true" /> : <Moon size={16} aria-hidden="true" />}
            </button>
            <button
              type="button"
              className="nv-rail-action"
              onClick={handleLogout}
              aria-label={t('nav.logout')}
              title={t('nav.logout')}
            >
              <LogOut size={16} aria-hidden="true" />
            </button>
          </div>
        </div>
      </aside>

      <BottomNavigation items={mobileNavigationItems} />
    </>
  )
}
