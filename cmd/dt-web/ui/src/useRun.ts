import { useState, useEffect } from 'react'
import { flushSync } from 'react-dom'
import { get, watch, photoURL, type Run, type Photo, type Frame } from '@/lib/api'

// Reading the event stream never owns or cancels a grade. Rejoining receives
// the current activity and the last frame, including a mask or detail crop.
export function useRun(p: Photo, refresh: () => void) {
  const [record, setRecord] = useState<Run>()
  const [preview, setPreview] = useState<Frame>()
  const job = p.job?.id,
    status = p.job?.status
  useEffect(() => {
    const controller = new AbortController(),
      signal = controller.signal
    let retry: number
    const live = async () => {
      try {
        await watch(p.id, job!, signal, async (ev) => {
          if (signal.aborted) return
          if (ev.type === 'run') setRecord(ev.run)
          if (ev.type === 'done') refresh()
          if (ev.type === 'tool' || ev.type === 'text')
            setRecord((old) => {
              if (!old) return old
              const items = [...old.items]
              const at = items.findIndex((v) => v.itemId === ev.itemId && v.type === ev.type)
              if (at >= 0) items[at] = ev
              else items.push(ev)
              return { ...old, items }
            })
          if (ev.type === 'preview') {
            // The viewer requests a fresh full-size render for a normal
            // photo only while following Live. Preserve diagnostic pixels.
            if (ev.view === 'photo') {
              setPreview({ jobId: job!, src: '', number: ev.number, view: ev.view })
              return
            }
            const src = 'data:image/jpeg;base64,' + ev.jpeg
            const im = new Image()
            im.src = src
            try {
              await im.decode()
            } catch {
              return
            }
            if (signal.aborted) return
            flushSync(() => setPreview({ jobId: job!, src, number: ev.number, view: ev.view }))
            // Multiple frames can share one HTTP chunk. Allow each to paint.
            if (!document.hidden)
              await new Promise<void>((finish) => {
                const fallback = setTimeout(finish, 110)
                requestAnimationFrame(() => {
                  clearTimeout(fallback)
                  setTimeout(finish, 0)
                })
              })
          }
        })
      } catch {
        /* reconnect while the server reports a running grade */
      }
      if (!signal.aborted)
        retry = window.setTimeout(() => {
          refresh()
          void live()
        }, 2200)
    }
    if (status === 'running') void live()
    else {
      setPreview(undefined)
      if (status === 'queued' || status === 'importing') setRecord(undefined)
      else if (p.threadId || job)
        get<Run | null>(photoURL(p.id) + '/run', signal)
          .then((run) => {
            if (!signal.aborted) setRecord(run ?? undefined)
          })
          .catch(() => {})
    }
    return () => {
      controller.abort()
      clearTimeout(retry)
    }
  }, [job, status, p.id, p.threadId, refresh])
  return {
    run: job && record?.turnId !== job ? undefined : record,
    frame: preview?.jobId === job && status === 'running' ? preview : undefined,
  }
}
