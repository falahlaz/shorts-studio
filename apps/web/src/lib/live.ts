import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'

type LiveEvent = { type: string; data: Record<string, unknown> }
type Listener = (e: LiveEvent) => void

const listeners = new Set<Listener>()
let source: EventSource | null = null
let refs = 0
let connected = false
const statusListeners = new Set<(c: boolean) => void>()

function open() {
  source = new EventSource('/api/events', { withCredentials: true })
  source.onopen = () => {
    connected = true
    statusListeners.forEach((f) => f(true))
  }
  source.onerror = () => {
    connected = false
    statusListeners.forEach((f) => f(false))
  }
  source.onmessage = (m) => {
    try {
      const e = JSON.parse(m.data) as LiveEvent
      listeners.forEach((f) => f(e))
    } catch {
      /* ignore malformed */
    }
  }
}

/** Subscribe to server events for as long as the component is mounted. */
export function useLiveEvents(fn: Listener) {
  useEffect(() => {
    listeners.add(fn)
    return () => {
      listeners.delete(fn)
    }
  }, [fn])
}

/**
 * Keeps one SSE connection open for the signed-in app and invalidates the
 * cached queries an event touches, so every screen updates by itself.
 */
export function useLiveSync() {
  const qc = useQueryClient()
  const [online, setOnline] = useState(connected)
  useEffect(() => {
    refs++
    if (!source) open()
    statusListeners.add(setOnline)
    let timer: ReturnType<typeof setTimeout> | undefined
    const pending = new Set<string>()
    const flush = () => {
      timer = undefined
      for (const k of pending) qc.invalidateQueries({ queryKey: JSON.parse(k) })
      pending.clear()
    }
    const mark = (key: unknown[]) => {
      pending.add(JSON.stringify(key))
      if (!timer) timer = setTimeout(flush, 250)
    }
    const fn: Listener = (e) => {
      if (e.type === 'episode.updated') {
        mark(['episodes'])
        mark(['episode', e.data.id])
        mark(['publish-queue'])
      } else if (e.type === 'job.updated') {
        mark(['jobs'])
        mark(['episode', e.data.episode_id])
      } else if (e.type === 'activity') {
        mark(['activity'])
      }
    }
    listeners.add(fn)
    return () => {
      listeners.delete(fn)
      statusListeners.delete(setOnline)
      if (timer) clearTimeout(timer)
      if (--refs === 0 && source) {
        source.close()
        source = null
      }
    }
  }, [qc])
  return online
}
