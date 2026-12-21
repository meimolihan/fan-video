import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Eye, EyeOff, Loader2, LogIn, UserPlus } from 'lucide-react'
import { useAuthStore } from '@/stores/auth'
import { authApi } from '@/api'
import {useTranslation} from '@/i18n'
import AuthShell from '@/components/auth/AuthShell'
import { Button, Input } from '@/components/design-system'

export default function LoginPage() {
  const navigate = useNavigate()
  const setAuth = useAuthStore((state) => state.setAuth)
  const { t } = useTranslation()

  const [isRegister, setIsRegister] = useState(false)
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [inviteCode, setInviteCode] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [initialized, setInitialized] = useState(true)
  const [inviteRequired, setInviteRequired] = useState(false)
  const [registrationOpen, setRegistrationOpen] = useState(true)
  const [showPassword, setShowPassword] = useState(false)
  const [defaultPassword, setDefaultPassword] = useState('')
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    authApi.getStatus().then((res) => {
      const status = res.data.data
      setInitialized(status.initialized)
      setInviteRequired(!!(status as { invite_required?: boolean }).invite_required)
      setRegistrationOpen(!!status.registration_open)
      setDefaultPassword((status as { default_password?: string }).default_password || '')
      if (!status.initialized) setIsRegister(true)
    }).catch(() => {
      // 接口不可用时保持登录模式，沿用原有容错行为。
    })
  }, [])

  const copyDefaultPassword = async () => {
    const text = defaultPassword
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text)
      } else {
        const ta = document.createElement('textarea')
        ta.value = text
        ta.style.position = 'fixed'
        ta.style.opacity = '0'
        document.body.appendChild(ta)
        ta.focus()
        ta.select()
        document.execCommand('copy')
        document.body.removeChild(ta)
      }
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      setError('复制失败，请手动复制')
      setTimeout(() => setError(''), 3000)
    }
  }

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (loading) return
    setError('')
    setLoading(true)

    try {
      const res = isRegister
        ? await authApi.register({ username, password, invite_code: inviteCode || undefined })
        : await authApi.login({ username, password })

      const { token, user } = res.data
      if (!token || !user) {
        setError('登录响应缺少认证信息，请刷新页面后重试')
        return
      }

      setAuth(token, user)
      const mustChange = Boolean(
        (res.data as { must_change_password?: boolean }).must_change_password || user.must_change_pwd,
      )
      navigate(mustChange ? '/force-change-password' : '/', { replace: true })
    } catch (err: unknown) {
      const axiosErr = err as { response?: { data?: { error?: string } } }
      setError(axiosErr.response?.data?.error || t('auth.operationFailed'))
    } finally {
      setLoading(false)
    }
  }

  const canSwitchMode = !initialized || registrationOpen
  const footer = !initialized && isRegister
    ? t('auth.firstUserHint')
    : !isRegister && initialized
      ? t('auth.defaultAccount')
      : null

  return (
    <AuthShell
      title="Fan-Video"
      eyebrow={isRegister ? t('auth.registerTitle') : t('auth.loginTitle')}
      description={t('auth.slogan')}
      footer={footer}
    >
      <form onSubmit={handleSubmit} className="space-y-5">
        {error && (
          <div className="rounded-[var(--nv-radius-control)] border border-[var(--nv-status-danger)] bg-[var(--nv-bg-surface-soft)] px-4 py-3 text-sm text-[var(--nv-status-danger)]" role="alert">
            {error}
          </div>
        )}

        <div className="space-y-1.5">
          <label htmlFor="auth-username" className="block text-xs font-semibold uppercase tracking-[0.08em] text-[var(--nv-text-secondary)]">
            {t('auth.username')}
          </label>
          <Input
            id="auth-username"
            type="text"
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            placeholder={t('auth.usernamePlaceholder')}
            required
            minLength={3}
            autoComplete="username"
            autoFocus
          />
        </div>

        <div className="space-y-1.5">
          <label htmlFor="auth-password" className="block text-xs font-semibold uppercase tracking-[0.08em] text-[var(--nv-text-secondary)]">
            {t('auth.password')}
          </label>
          <div className="relative">
            <Input
              id="auth-password"
              type={showPassword ? 'text' : 'password'}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              placeholder={t('auth.passwordPlaceholder')}
              required
              minLength={6}
              autoComplete={isRegister ? 'new-password' : 'current-password'}
              style={{ paddingRight: '42px' }}
            />
            <button
              type="button"
              onClick={() => setShowPassword((value) => !value)}
              aria-label={showPassword ? t('auth.hidePassword') : t('auth.showPassword')}
              aria-pressed={showPassword}
              className="absolute right-1 top-1/2 grid h-7 w-7 -translate-y-1/2 place-items-center rounded-full text-[var(--nv-text-tertiary)] transition-colors hover:bg-[var(--nv-fill-hover)] hover:text-[var(--nv-text-secondary)] focus:outline-none focus-visible:shadow-[var(--nv-shadow-focus)]"
            >
              {showPassword ? <EyeOff size={14} aria-hidden="true" /> : <Eye size={14} aria-hidden="true" />}
            </button>
          </div>
        </div>

        {isRegister && initialized && inviteRequired && (
          <div className="space-y-1.5">
            <label htmlFor="auth-invite-code" className="block text-xs font-semibold uppercase tracking-[0.08em] text-[var(--nv-text-secondary)]">
              
              {t('family.inviteCode')}
            </label>
            <Input
              id="auth-invite-code"
              type="text"
              value={inviteCode}
              onChange={(event) => setInviteCode(event.target.value)}
              placeholder="请输入管理员下发的邀请码"
              required
              autoComplete="off"
            />
          </div>
        )}

        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={loading}>
          {loading ? <Loader2 size={17} className="animate-spin" aria-hidden="true" /> : isRegister ? <UserPlus size={17} aria-hidden="true" /> : <LogIn size={17} aria-hidden="true" />}
          {loading ? t('auth.processing') : isRegister ? t('auth.register') : t('auth.enterDeepSpace')}
        </Button>

        {!isRegister && defaultPassword && (
          <div className="space-y-2 rounded-[var(--nv-radius-control)] border border-dashed border-[var(--nv-border-strong)] bg-[var(--nv-bg-surface-soft)] px-4 py-3 text-center">
            <div className="text-xs font-semibold uppercase tracking-[0.08em] text-[var(--nv-text-tertiary)]">
              首次登录默认密码
            </div>
            <div className="flex items-center justify-center gap-2">
              <code className="select-all rounded-[var(--nv-radius-control)] bg-[var(--nv-fill-subtle)] px-2 py-1 text-sm font-mono text-[var(--nv-text-primary)]">
                {defaultPassword}
              </code>
              <button
                type="button"
                onClick={copyDefaultPassword}
                className="rounded-md px-2 py-1 text-xs font-medium text-[var(--nv-text-secondary)] transition-colors hover:bg-[var(--nv-fill-hover)]"
              >
                {copied ? '已复制' : '复制'}
              </button>
            </div>
            <div className="text-xs text-[var(--nv-text-tertiary)]">登录后请在右上角「修改密码」中更换初始密码。</div>
          </div>
        )}

        {canSwitchMode && (
          <div className="border-t border-[var(--nv-border-subtle)] pt-4 text-center">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                setIsRegister((current) => !current)
                setError('')
              }}
            >
              {isRegister ? t('auth.switchToLogin') : t('auth.switchToRegister')}
            </Button>
          </div>
        )}
      </form>
    </AuthShell>
  )
}
