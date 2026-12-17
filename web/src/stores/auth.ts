import { defineStore } from 'pinia'
import { ref } from 'vue'
import { api, ApiError } from '@/api/client'

export type AuthStatus = 'unknown' | 'setup' | 'anonymous' | 'authenticated'

export const useAuthStore = defineStore('auth', () => {
  const status = ref<AuthStatus>('unknown')
  const username = ref('')

  /** Finds out whether Warden needs its first admin, and whether we are logged in. */
  async function boot(): Promise<void> {
    const { needsSetup } = await api<{ needsSetup: boolean }>('GET', '/api/setup')
    if (needsSetup) {
      status.value = 'setup'
      return
    }
    try {
      username.value = (await api<{ username: string }>('GET', '/api/auth/me')).username
      status.value = 'authenticated'
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 401) throw e
      status.value = 'anonymous'
    }
  }

  async function setup(code: string, name: string, password: string): Promise<void> {
    username.value = (await api<{ username: string }>('POST', '/api/setup', { code, username: name, password })).username
    status.value = 'authenticated'
  }

  async function login(name: string, password: string): Promise<void> {
    username.value = (await api<{ username: string }>('POST', '/api/auth/login', { username: name, password })).username
    status.value = 'authenticated'
  }

  async function logout(): Promise<void> {
    await api('POST', '/api/auth/logout').catch(() => {})
    signedOut()
  }

  function signedOut(): void {
    status.value = 'anonymous'
    username.value = ''
  }

  return { status, username, boot, setup, login, logout, signedOut }
})
