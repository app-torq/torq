import { describe, expect, it, vi } from 'vitest'
import { createUpdater, type UpdaterDeps } from './updates'

function setup(over: Partial<UpdaterDeps> = {}) {
  let version = 'v1'
  let now = 0
  let dirty = false
  const deps: UpdaterDeps = {
    fetchVersion: vi.fn(() => Promise.resolve(version)),
    reload: vi.fn(),
    now: () => now,
    isDirty: () => dirty,
    ...over,
  }
  const u = createUpdater(deps)
  return {
    u, deps,
    setVersion: (v: string) => { version = v },
    advance: (ms: number) => { now += ms },
    setDirty: (d: boolean) => { dirty = d },
  }
}

/** A registration whose new worker the test moves through its states. */
function fakeRegistration({ active = true } = {}) {
  const postMessage = vi.fn()
  const target = new EventTarget()
  const worker = Object.assign(new EventTarget(), { state: 'installing', postMessage })
  const registration = {
    active: active ? {} : null,
    installing: null as typeof worker | null,
    waiting: null as typeof worker | null,
    update: vi.fn(() => Promise.resolve()),
    addEventListener: (type: string, fn: () => void) => { target.addEventListener(type, fn) },
  }
  const setState = (state: string) => {
    worker.state = state
    registration.installing = null
    registration.waiting = state === 'installed' ? worker : null
    worker.dispatchEvent(new Event('statechange'))
  }
  return {
    registration, postMessage, setState,
    startInstall: () => {
      registration.installing = worker
      target.dispatchEvent(new Event('updatefound'))
    },
  }
}

describe('updater', () => {
  it('remembers the first version and flags a different one', async () => {
    const s = setup()
    await s.u.checkNow()
    expect(s.u.pending()).toBe(false)
    s.advance(61_000)
    await s.u.checkNow()
    expect(s.u.pending()).toBe(false)
    s.setVersion('v2')
    s.advance(61_000)
    await s.u.checkNow()
    expect(s.u.pending()).toBe(true)
  })

  it('checks at most once a minute unless forced', async () => {
    const s = setup()
    await s.u.checkNow()
    await s.u.checkNow()
    expect(s.deps.fetchVersion).toHaveBeenCalledTimes(1)
    await s.u.checkNow({ force: true })
    expect(s.deps.fetchVersion).toHaveBeenCalledTimes(2)
  })

  it('ignores an unreachable server', async () => {
    const s = setup({ fetchVersion: vi.fn(() => Promise.reject(new TypeError('offline'))) })
    await expect(s.u.checkNow()).resolves.toBeUndefined()
    expect(s.u.pending()).toBe(false)
  })

  it('applies a pending update on navigation when nothing is unsaved', async () => {
    const s = setup()
    await s.u.checkNow()
    s.setVersion('v2')
    await s.u.checkNow({ force: true })
    s.u.onNavigate()
    expect(s.deps.reload).toHaveBeenCalledTimes(1)
  })

  it('keeps unsaved input: no reload on navigation, the banner shows instead', async () => {
    const s = setup()
    await s.u.checkNow()
    s.setVersion('v2')
    await s.u.checkNow({ force: true })
    s.setDirty(true)
    s.u.onNavigate()
    expect(s.deps.reload).not.toHaveBeenCalled()
    expect(s.u.pending()).toBe(true)
  })

  it('asks a waiting service worker to take over, then reloads when it does', async () => {
    const { registration, postMessage, startInstall, setState } = fakeRegistration()
    startInstall()
    setState('installed')
    const s = setup({ registration })
    await s.u.checkNow()
    expect(registration.update).toHaveBeenCalled()
    expect(s.u.pending()).toBe(true) // a waiting worker is an update too
    s.u.applyNow()
    expect(postMessage).toHaveBeenCalledWith({ type: 'SKIP_WAITING' })
    expect(s.deps.reload).not.toHaveBeenCalled()
    s.u.onControllerChange()
    expect(s.deps.reload).toHaveBeenCalledTimes(1)
  })

  it('flags a worker that finishes downloading after the check', async () => {
    const { registration, startInstall, setState } = fakeRegistration()
    const s = setup({ registration })
    registration.update.mockImplementation(() => { startInstall(); return Promise.resolve() })
    await s.u.checkNow()
    expect(s.u.pending()).toBe(false)
    setState('installed')
    expect(s.u.pending()).toBe(true)
  })

  it('flags a worker that was already downloading when the app started', () => {
    const { registration, startInstall, setState } = fakeRegistration()
    startInstall()
    const s = setup({ registration })
    setState('installed')
    expect(s.u.pending()).toBe(true)
  })

  it('does not take the first installation for an update', () => {
    const { registration, startInstall, setState } = fakeRegistration({ active: false })
    const s = setup({ registration })
    startInstall()
    setState('installed')
    expect(s.u.pending()).toBe(false)
  })

  it('waits for a downloading worker before offering a new server version', async () => {
    const { registration, startInstall, setState } = fakeRegistration()
    const s = setup({ registration })
    await s.u.checkNow()
    s.setVersion('v2')
    startInstall()
    await s.u.checkNow({ force: true })
    expect(s.u.pending()).toBe(false)
    setState('redundant') // the download failed; the next check flags the version
    await s.u.checkNow({ force: true })
    expect(s.u.pending()).toBe(true)
  })

  it('flags an update another tab activated instead of reloading under the user', () => {
    const s = setup()
    s.u.onControllerChange()
    expect(s.deps.reload).not.toHaveBeenCalled()
    expect(s.u.pending()).toBe(true)
  })

  it('notifies subscribers when an update becomes pending', async () => {
    const s = setup()
    const fn = vi.fn()
    s.u.subscribe(fn)
    await s.u.checkNow()
    s.setVersion('v2')
    await s.u.checkNow({ force: true })
    expect(fn).toHaveBeenCalledTimes(1)
  })
})
