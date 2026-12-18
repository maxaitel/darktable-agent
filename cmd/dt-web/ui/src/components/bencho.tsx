// Bencho Tab Bar, Thinking Loader, Image Shimmer and Reply Versions,
// adapted to real library filters, thumbnails and grade numbers.
import { useEffect, useLayoutEffect, useRef } from 'react'
import { TabsList, TabsTrigger } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'

export const filters = ['all', 'unseen', 'active'] as const
export type Filter = (typeof filters)[number]
export function FilterBar({
  selected,
  unseen,
  active,
}: {
  selected: Filter
  unseen: number
  active: number
}) {
  const on = filters.indexOf(selected)
  const tabs = useRef<(HTMLButtonElement | null)[]>([])
  const tile = useRef<HTMLSpanElement | null>(null)
  const pos = useRef({ x: 0, w: 0, vx: 0, vw: 0 })
  const bounce = 26
  const zeta = 1 - Math.max(0, Math.min(100, bounce)) * 0.0055 // 1 → no overshoot, 0.45 → lively

  /* first paint: the tile is simply where the chosen tab is */
  useLayoutEffect(() => {
    const t = tabs.current[on]
    if (!t || !tile.current) return
    pos.current = { x: t.offsetLeft, w: t.offsetWidth, vx: 0, vw: 0 }
    tile.current.style.transform = `translateX(${t.offsetLeft}px)`
    tile.current.style.width = `${t.offsetWidth}px`
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  /* after a change: chase the chosen tab's live box on a spring until
     both have settled */
  useEffect(() => {
    const el = tile.current
    if (!el) return
    if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) {
      const t = tabs.current[on]
      if (t) {
        el.style.transform = `translateX(${t.offsetLeft}px)`
        el.style.width = `${t.offsetWidth}px`
      }
      return
    }
    const k = 260
    const c = 2 * Math.sqrt(k) * zeta
    let raf = 0
    let last = 0
    let quiet = 0
    const step = (now: number) => {
      const t = tabs.current[on]
      if (!t) return
      const dt = last ? Math.min(0.032, (now - last) / 1000) : 1 / 60
      last = now
      const p = pos.current
      const tx = t.offsetLeft,
        tw = t.offsetWidth
      p.vx += (k * (tx - p.x) - c * p.vx) * dt
      p.vw += (k * (tw - p.w) - c * p.vw) * dt
      p.x += p.vx * dt
      p.w += p.vw * dt
      el.style.transform = `translateX(${p.x.toFixed(2)}px)`
      el.style.width = `${p.w.toFixed(2)}px`
      const still =
        Math.abs(tx - p.x) < 0.2 && Math.abs(tw - p.w) < 0.2 && Math.abs(p.vx) < 2 && Math.abs(p.vw) < 2
      quiet = still ? quiet + 1 : 0
      if (quiet < 6) raf = requestAnimationFrame(step)
      else {
        el.style.transform = `translateX(${tx}px)`
        el.style.width = `${tw}px`
        p.x = tx
        p.w = tw
        p.vx = p.vw = 0
      }
    }
    raf = requestAnimationFrame(step)
    return () => cancelAnimationFrame(raf)
  }, [on, zeta, unseen, active])

  // The selected tab can resize when the count, font or viewport changes.
  useLayoutEffect(() => {
    const group = tabs.current[0]?.parentElement
    if (!group) return
    const observer = new ResizeObserver(() => {
      const el = group.querySelector<HTMLElement>('[data-state=active]')
      if (!el?.offsetWidth || !tile.current) return
      const x = el.offsetLeft,
        w = el.offsetWidth
      if (Math.abs(pos.current.x - x) < 0.5 && Math.abs(pos.current.w - w) < 0.5) return
      tile.current.style.transform = 'translateX(' + x + 'px)'
      tile.current.style.width = w + 'px'
      pos.current = { x, w, vx: 0, vw: 0 }
    })
    observer.observe(group)
    return () => observer.disconnect()
  }, [])
  return (
    <TabsList className="filters" aria-label="Filter library">
      <span ref={tile} className="tab-tile" aria-hidden />
      {filters.map((v, i) => (
        <TabsTrigger
          key={v}
          value={v}
          ref={(el) => {
            tabs.current[i] = el
          }}
        >
          {i === 1 && <span className={cn('dot', !unseen && 'quiet')} />}
          {['All photos', 'Unseen', 'In progress'][i]}
          {i > 0 && <span className="counter">{i === 1 ? unseen : active}</span>}
        </TabsTrigger>
      ))}
    </TabsList>
  )
}

export function Rays() {
  return (
    <svg className="tld-rays" viewBox="0 0 16 16" aria-hidden="true">
      {Array.from({ length: 8 }, (_, i) => (
        <line
          key={i}
          x1="8"
          y1="1.75"
          x2="8"
          y2="4.75"
          transform={`rotate(${i * 45} 8 8)`}
          style={{ animationDelay: `${(i - 8) * 100}ms` }}
        />
      ))}
    </svg>
  )
}

export function Roll({ n, dir }: { n: number; dir: number }) {
  return (
    <span className="rbr-roll">
      <span key={n} className="rbr-roll-in" data-dir={dir || undefined}>
        {n}
      </span>
    </span>
  )
}

export function ImageShimmer() {
  return (
    <span className="ish" aria-hidden="true">
      <span className="ish-tile" />
    </span>
  )
}

// Bencho Upload dropzone. Only the selected files and confirmed offsets
// drive the page glyphs and the progress readout in the batch dialog.
export function UploadPage({ name }: { name: string }) {
  const extension = name.split('.').pop()?.toUpperCase()
  const ext = extension && /^[A-Z0-9]{2,4}$/.test(extension) ? extension : 'IMG'
  const size = 28
  return (
    <svg className="upl-page" width={size} height={size} viewBox="0 0 40 40" fill="none" aria-hidden="true">
      <path
        className="upl-page-line"
        d="M7.75 4A3.25 3.25 0 0 1 11 .75h16c.121 0 .238.048.323.134l10.793 10.793a.46.46 0 0 1 .134.323v24A3.25 3.25 0 0 1 35 39.25H11A3.25 3.25 0 0 1 7.75 36z"
      />
      <path className="upl-page-line" d="M27 .5V8a4 4 0 0 0 4 4h7.5" />
      <rect width="29" height="16" x="1" y="18" rx="8" fill="var(--primary)" />

      <text
        x="15.5"
        y="29.1"
        textAnchor="middle"
        fontSize={ext.length > 3 ? 8.5 : 10.5}
        className="upl-page-ext"
      >
        {ext}
      </text>
    </svg>
  )
}

export function UploadPercentage({ value }: { value: number }) {
  const s = String(Math.round(value))
  return (
    <span className="upl-roll" aria-hidden="true">
      {s.split('').map((d, i) => (
        <span key={s.length - i} className="upl-roll-col">
          <span className="upl-roll-strip" style={{ transform: `translateY(${-Number(d)}em)` }}>
            {'0123456789'.split('').map((n) => (
              <span key={n}>{n}</span>
            ))}
          </span>
        </span>
      ))}
      %
    </span>
  )
}
