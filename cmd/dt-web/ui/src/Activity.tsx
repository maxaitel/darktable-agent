// Bencho Agent Run uses the real stream for phase, label and elapsed
// time. Repeated calls collapse into a single step until "View all".
import { useState, useEffect, type ReactNode } from 'react'
import {
  CheckCircle2,
  X,
  CircleAlert,
  CircleStop,
  Globe,
  Eye,
  SlidersHorizontal,
  Terminal,
  Search,
  Clock3,
  Sun,
  Settings2,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Sheet, SheetTitle, SheetDescription, SheetContent } from '@/components/ui/sheet'
import { Separator } from '@/components/ui/separator'
import { Rays } from '@/components/bencho'
import { isBusy, type Step, type Run, type Photo } from '@/lib/api'

function duration(ms: number) {
  const sec = Math.max(0, Math.floor(ms / 1000))
  return sec < 60 ? sec + 's' : Math.floor(sec / 60) + 'm ' + String(sec % 60).padStart(2, '0') + 's'
}
function icon(i: Step) {
  if (i.status === 'inProgress') return Rays
  if (i.status === 'failed') return CircleAlert
  if (i.tool === 'dt_preview' || i.tool === 'imageView') return Eye
  if (i.tool === 'dt_help') return Search
  if (i.tool === 'webSearch' || i.tool?.startsWith('browser_')) return Globe
  if (i.tool === 'commandExecution' || i.tool === 'fileChange') return Terminal
  if (i.label?.includes('exposure')) return Sun
  return i.tool === 'dt_call' ? SlidersHorizontal : Settings2
}
function markdown(text: string) {
  const pieces: ReactNode[] = []
  let start = 0
  for (const match of text.matchAll(/\[([^\]\n]{1,256})\]\((https?:\/\/[^\s)]+)\)/gi)) {
    if (!URL.canParse(match[2])) continue
    pieces.push(
      text.slice(start, match.index),
      <a key={match.index} href={match[2]} rel="noreferrer" target="_blank">
        {match[1]}
      </a>,
    )
    start = match.index + match[0].length
  }
  pieces.push(text.slice(start))
  return pieces
}

function Log({ p, run, close }: { p: Photo; run?: Run; close?: () => void }) {
  const [now, setNow] = useState(Date.now)
  const [expanded, showAll] = useState(false)
  const [more, showMore] = useState(false)
  const busy = isBusy(p)
  const status = p.job?.status || run?.status
  const done = status === 'completed',
    failed = status === 'failed'
  const working = busy || status === 'inProgress'
  const State = working ? Rays : done ? CheckCircle2 : failed ? CircleAlert : !status ? Clock3 : CircleStop
  const label =
    status === 'queued'
      ? 'Queued'
      : status === 'importing'
        ? 'Importing'
        : working
          ? 'Grading'
          : done
            ? 'Completed'
            : failed
              ? 'Failed'
              : status
                ? 'Stopped'
                : 'No runs yet'
  const started = p.job?.startedAt || (run?.startedAt ?? 0) * 1000
  const elapsed = working && started ? now - started : run?.durationMs
  useEffect(() => {
    if (!working) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [working])
  const actions = run?.items.filter((e) => e.type === 'tool').reverse() ?? []
  const notes = run?.items.filter((e) => e.type === 'text').reverse() ?? []
  const groups: (Step & { count: number })[] = []
  for (const entry of actions) {
    const last = groups.at(-1)
    if (
      !expanded &&
      last &&
      entry.status === 'completed' &&
      last.label === entry.label &&
      last.tool === entry.tool
    )
      last.count++
    else if (expanded || groups.length < 4) groups.push({ ...entry, count: 1 })
    else break
  }
  const model = [
    run?.model,
    run?.reasoningEffort &&
      run.reasoningEffort[0].toUpperCase() + run.reasoningEffort.slice(1) + ' reasoning',
  ]
    .filter(Boolean)
    .join(' · ')
  return (
    <div className="activity tlr">
      <div className="run-heading">
        <h2>Latest run</h2>
        {close && (
          <Button size="icon-sm" variant="ghost" aria-label="Close activity" onClick={close}>
            <X />
          </Button>
        )}
      </div>
      <div className="run-state" role="status" data-status={status}>
        <State />
        <strong>{label}</strong>
        {elapsed != null && (
          <span className="tlr-clock" data-done={!working || undefined}>
            {duration(elapsed)}
          </span>
        )}
      </div>
      {model && <p className="run-info">{model}</p>}
      {p.job?.prompt && <p className="brief">{p.job.prompt}</p>}
      {actions.length > 0 && (
        <>
          <Separator />
          <div className="run-heading">
            <h3>Activity</h3>
            {(expanded || groups.length !== actions.length) && (
              <Button size="sm" variant="ghost" aria-expanded={expanded} onClick={() => showAll(!expanded)}>
                {expanded ? 'Show less' : 'View all (' + actions.length + ')'}
              </Button>
            )}
          </div>
          <ol className="tlr-log">
            {groups.map((step) => {
              const Icon = icon(step)
              return (
                <li className="tlr-item" data-status={step.status} key={step.itemId}>
                  <Icon />
                  <span>{step.label}</span>
                  <small>
                    {step.count > 1
                      ? '×' + step.count
                      : step.status === 'failed'
                        ? 'Failed'
                        : (step.durationMs ?? 0) >= 1000
                          ? duration(step.durationMs!)
                          : ''}
                  </small>
                </li>
              )
            })}
          </ol>
        </>
      )}
      {notes.length > 0 && (
        <>
          <Separator />
          <div className="run-heading">
            <h3>Codex</h3>
            {notes.length > 1 && (
              <Button size="sm" variant="ghost" aria-expanded={more} onClick={() => showMore(!more)}>
                {more ? 'Show less' : 'View all (' + notes.length + ')'}
              </Button>
            )}
          </div>
          {(more ? notes : notes.slice(0, 1)).map((n) => (
            <p className="agent-note tlr-item" key={n.itemId}>
              {markdown(n.delta ?? '')}
            </p>
          ))}
        </>
      )}
    </div>
  )
}

export default function Activity({
  p,
  run,
  open,
  close,
  narrow,
}: {
  p: Photo
  run?: Run
  open: boolean
  close: () => void
  narrow: boolean
}) {
  if (narrow)
    return (
      <Sheet
        open={open}
        onOpenChange={(v) => {
          if (!v) close()
        }}
      >
        <SheetContent className="activity-sheet">
          <SheetTitle className="sr-only">Latest run</SheetTitle>
          <SheetDescription className="sr-only">Recent tools and updates for this photo</SheetDescription>
          <Log p={p} run={run} key={p.job?.id} />
        </SheetContent>
      </Sheet>
    )
  return open ? (
    <aside aria-label="Run activity">
      <Log p={p} run={run} close={close} key={p.job?.id} />
    </aside>
  ) : null
}
