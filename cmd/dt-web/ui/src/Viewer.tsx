import { useRef, useState, useEffect, useLayoutEffect, type CSSProperties, type PointerEvent } from 'react'
import { MoveHorizontal, ImageOff } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Rays } from '@/components/bencho'
import { gradeLabel, photoURL, imageURL, type Photo, type Frame, post } from '@/lib/api'

export type Version = number | null | 'live'
export const special: Record<string, string> = {
  mask: 'Mask',
  zoom: 'Detail',
  history: 'Earlier edit',
  uncropped: 'Uncropped',
  proof: 'Soft proof',
  diagnostic: 'Diagnostic',
}
type Props = {
  p: Photo
  selected: Version
  frame?: Frame
  compare: boolean
  refresh: () => void
}
export default function Viewer({ p, selected, frame, compare, refresh }: Props) {
  const [split, move] = useState(500)
  const [aspect, fit] = useState((p.width || 3) / (p.height || 2))
  const [loaded, show] = useState('')
  const [baseReady, showBase] = useState('')
  const [recent, remember] = useState<number[]>([])
  const [broken, missing] = useState('')
  const [retry, attempt] = useState(0)
  const seen = useRef('')
  const preview = useRef<HTMLImageElement>(null)
  const live = selected === 'live'
  const name = live ? 'Live ' + frame?.number : gradeLabel(selected)
  const detail = live ? special[frame?.view ?? ''] : null
  const src = !live
    ? imageURL(p, selected, retry)
    : detail || !frame
      ? (frame?.src ?? '')
      : imageURL(p, null, retry) + '&frame=' + frame.jobId + '.' + frame.number
  const visible = compare && selected !== 0 && !detail
  const saved = (n: number) => imageURL(p, n, retry)
  const base = saved(0)
  const ready = src === loaded && !!src && (!visible || baseReady === base)
  const failed = broken === src || (visible && broken === base)
  const exposed = ready && (!visible || split < 1000)

  // One decoded 32 MP image can occupy 130 MB. Keep only the last pair.
  useEffect(() => {
    remember((previous) => {
      const next = previous.filter((n) => n !== selected && (!visible || n !== 0))
      if (typeof selected === 'number') next.push(selected)
      if (visible) next.push(0)
      // Preserve Base once loaded. Evict the least recent other snapshot.
      while (next.length > 2) next.splice(next[0] === 0 ? 1 : 0, 1)
      return next
    })
  }, [selected, visible])
  const layers: Version[] = recent.filter((n) => n !== selected && (!visible || n !== 0))
  layers.push(selected)
  if (visible) layers.push(0)

  useLayoutEffect(() => {
    if (preview.current?.complete && preview.current.naturalWidth) {
      fit(preview.current.naturalWidth / preview.current.naturalHeight)
      show(src)
    }
  }, [src])
  useEffect(() => {
    const j = p.job
    if (!j?.unseen || !exposed || j.status !== 'completed' || j.result !== selected) return
    const viewed = () => {
      if (document.hidden || seen.current === j.id) return
      seen.current = j.id
      post(photoURL(p.id) + '/seen?jobId=' + j.id)
        .then(refresh)
        .catch(() => {
          seen.current = ''
        })
    }
    viewed()
    document.addEventListener('visibilitychange', viewed)
    return () => document.removeEventListener('visibilitychange', viewed)
  }, [exposed, p.id, p.job, selected, refresh])

  // Leave both photos exposed to the browser's native Copy Image menu.
  // The transparent range input still handles focus and keyboard control.
  function drag(e: PointerEvent<HTMLDivElement>) {
    const el = e.currentTarget
    if (e.type === 'pointerdown') {
      if (!e.isPrimary || e.button !== 0) return
      e.preventDefault() // Keep keyboard focus on the divider after a drag.
      el.setPointerCapture(e.pointerId)
      el.querySelector('input')?.focus({ preventScroll: true })
    } else if (!el.hasPointerCapture(e.pointerId)) return
    const box = el.getBoundingClientRect()
    move(Math.max(0, Math.min(1000, Math.round(((e.clientX - box.left) / box.width) * 1000))))
  }
  const comparing = visible && ready
  if (!p.imgid)
    return (
      <div className="stage pending">
        {p.job?.status === 'importing' ? (
          <>
            <Rays />
            Importing photo…
          </>
        ) : (
          <>
            <ImageOff />
            No preview available
          </>
        )}
      </div>
    )
  return (
    <div className="stage">
      <div
        className="photo"
        style={{ '--ratio': aspect, '--split': split / 10 + '%' } as CSSProperties}
        onPointerDown={comparing ? drag : undefined}
        onPointerMove={comparing ? drag : undefined}
        onDoubleClick={comparing ? () => move(500) : undefined}
      >
        {layers.map((n) => {
          const current = n === selected
          const original = visible && n === 0
          const url = typeof n === 'number' ? saved(n) : src
          return (
            <img
              key={String(n)}
              hidden={!current && !original}
              id={current ? 'preview' : undefined}
              className={original ? 'original' : undefined}
              ref={current ? preview : undefined}
              draggable={false}
              alt={current ? name + ' of ' + p.name : original ? 'Base' : ''}
              src={url}
              onLoad={(e) => {
                if (n === 0) showBase(url)
                if (current) {
                  fit(e.currentTarget.naturalWidth / e.currentTarget.naturalHeight)
                  show(url)
                }
              }}
              onError={() => missing(url)}
            />
          )
        })}
        {!ready &&
          (failed ? (
            <div className="image-loading">
              <Button variant="secondary" onClick={() => attempt((v) => v + 1)}>
                Retry preview
              </Button>
            </div>
          ) : (
            <div className="image-loading">
              <Rays />
            </div>
          ))}
        {detail && <span className="view-tag right">{detail}</span>}
        {comparing && (
          <>
            <span className="view-tag left" hidden={split < 130}>
              Base
            </span>
            <span className="view-tag right" hidden={split > 840}>
              {name}
            </span>
            <div className="divider" aria-hidden>
              <MoveHorizontal />
            </div>
            <input
              id="split"
              aria-label="Compare Base with selected grade"
              aria-valuetext={
                'Base ' + Math.round(split / 10) + '%, ' + name + ' ' + Math.round(100 - split / 10) + '%'
              }
              type="range"
              min={0}
              max={1000}
              value={split}
              onChange={(e) => move(e.currentTarget.valueAsNumber)}
              onKeyDown={(e) => {
                if (!['ArrowRight', 'ArrowLeft', 'ArrowUp', 'ArrowDown'].includes(e.key)) return
                e.preventDefault()
                e.stopPropagation()
                const by = (e.shiftKey ? 100 : 10) * (['ArrowRight', 'ArrowUp'].includes(e.key) ? 1 : -1)
                move((v) => Math.max(0, Math.min(v + by, 1000)))
              }}
            />
          </>
        )}
      </div>
    </div>
  )
}
