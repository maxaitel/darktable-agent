import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  ArrowUp,
  PanelRight,
  Download,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Layers,
  Image as Picture,
  ImagePlus,
  Undo2,
  Redo2,
  Columns2,
  Square,
  TriangleAlert,
  RotateCcw,
} from 'lucide-react'
import { toast } from 'sonner'
import { Header, IconButton } from '@/components/common'
import { Button } from '@/components/ui/button'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import {
  InputGroup,
  InputGroupTextarea,
  InputGroupAddon,
  InputGroupButton,
} from '@/components/ui/input-group'
import {
  DropdownMenu,
  DropdownMenuGroup,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  DropdownMenuLabel,
} from '@/components/ui/dropdown-menu'
import { Separator } from '@/components/ui/separator'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Rays, Roll } from '@/components/bencho'
import { download, gradeLabel, isBusy, post, message, photoURL, type Session, type Photo } from '@/lib/api'
import { cue } from '@/lib/sounds'
import { useRun } from './useRun'
import Activity from './Activity'
import type { Selection } from './Portfolios'
import Viewer, { special, type Version } from './Viewer'

const media = matchMedia('(max-width: 960px)')
const activityKey = () => (media.matches ? 'darkroom.activity.compact' : 'darkroom.activity')
function defaultPanel() {
  const value = localStorage.getItem(activityKey())
  return value ? value === 'open' : !media.matches
}

type Props = {
  addToPortfolio: (source: Selection) => void
  p: Photo
  session: Session
  account: () => void
  refresh: () => Promise<void>
}
export default function Editor({ p, session, account, refresh, addToPortfolio }: Props) {
  const [narrow, compact] = useState(media.matches)
  const [open, panel] = useState(defaultPanel)
  const [pick, select] = useState<{ id?: string; n: Version }>()
  const [compare, toggle] = useState(false)
  const [prompt, type] = useState('')
  const [task, busy] = useState('')
  const grades = useRef<HTMLDivElement>(null)
  const { run, frame } = useRun(p, refresh)
  const pending = isBusy(p)
  const ext = p.name.split('.').pop()?.toUpperCase() ?? ''
  const raw = /^(CR[23W]|DNG|NEF|NRW|ARW|RAF|ORF|RW2|PEF|SRW|3FR|IIQ|RWL|RAW)$/.test(ext)
  const j = p.job
  const versions: Version[] = p.grades.map((_, i) => i)
  if (p.currentGrade === null && p.imgid && (!pending || j?.grade == null)) versions.push(null)
  if (frame) versions.push('live')
  const follow = frame ? 'live' : pending ? (j?.grade ?? p.currentGrade) : p.currentGrade
  const selected: Version = pick && pick.id === j?.id && versions.includes(pick.n) ? pick.n : follow
  const grade = selected === 'live' ? null : selected
  const index = versions.indexOf(selected)
  const lastComparable = frame && special[frame.view] ? versions.at(-2) : versions.at(-1)
  const suspend = !!(
    frame &&
    special[frame.view] &&
    (selected === 'live' || (selected === 0 && lastComparable === 0))
  )
  const connected = !!(session.hosted || session.account)
  const path = photoURL(p.id)
  const hasError = j?.status === 'failed' || j?.status === 'cancelled'
  useEffect(() => {
    const resize = () => {
      compact(media.matches)
      panel(defaultPanel())
    }
    media.addEventListener('change', resize)
    return () => media.removeEventListener('change', resize)
  }, [])
  useLayoutEffect(() => {
    const g = grades.current
    const el = g?.querySelector<HTMLElement>('[aria-checked=true], [data-state=on]')
    if (!el || !g) return
    const reveal = () => {
      if (el.offsetLeft < g.scrollLeft) g.scrollLeft = el.offsetLeft
      if (el.offsetLeft + el.offsetWidth > g.scrollLeft + g.clientWidth)
        g.scrollLeft = el.offsetLeft + el.offsetWidth - g.clientWidth
    }
    reveal()
    const observer = new ResizeObserver(reveal)
    observer.observe(g)
    return () => observer.disconnect()
  }, [selected, versions.length, narrow])
  function activity(next: boolean) {
    panel(next)
    localStorage.setItem(activityKey(), next ? 'open' : 'closed')
    cue('click')
  }
  function choose(n: Version | undefined) {
    if (n === undefined || n === selected || task) return
    select(n === 'live' ? undefined : { id: j?.id, n })
    if (n === 0) toggle(false)
    cue('pick')
  }
  function compareWithBase() {
    if (suspend || task || versions.length < 2) return
    if (selected === 0) {
      choose(lastComparable)
      toggle(true)
    } else {
      toggle(!compare)
      cue('click')
    }
  }
  useEffect(() => {
    function key(e: KeyboardEvent) {
      if (
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        e.defaultPrevented ||
        document.querySelector('[role=dialog],[role=menu]')
      )
        return
      if (
        e.target instanceof HTMLTextAreaElement ||
        (e.target instanceof HTMLInputElement && e.target.type !== 'range')
      )
        return
      if (e.key === 'Escape') {
        if (compare) toggle(false)
        else if (open) activity(false)
      }
      if (e.key.toLowerCase() === 'c' && !e.repeat) compareWithBase()
      if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
        e.preventDefault()
        choose(versions[index + (e.key === 'ArrowLeft' ? -1 : 1)])
      }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  })
  async function perform(label: string, work: () => Promise<void>) {
    if (task) return
    busy(label)
    try {
      await work()
    } catch (error) {
      cue('error')
      toast.error(message(error))
    } finally {
      busy('')
    }
  }
  function send(retry = false) {
    if (!connected) {
      account()
      return
    }
    if (pending || task) return
    void perform('Saving…', async () => {
      await post(path + '/jobs', { prompt: retry ? j?.prompt : prompt, grade: retry ? j?.grade : grade })
      select(undefined)
      type('')
      cue('sent')
      await refresh()
    })
  }
  function stop() {
    void perform('Stopping…', async () => {
      await post(path + '/cancel?jobId=' + j?.id)
      cue('click')
      await refresh()
    })
  }
  function edit(action: string) {
    void perform('Updating…', async () => {
      await post(path + '/edits', { action, grade })
      select(undefined)
      await refresh()
      cue('click')
    })
  }
  function save(original: boolean) {
    void perform(original ? 'Packaging edits…' : 'Rendering JPEG…', async () => {
      await download(p, grade, original)
      cue('download')
      toast.success(original ? 'Unzip the files together to keep editing in darktable.' : 'JPEG exported.')
    })
  }
  const workingText =
    j?.status === 'queued'
      ? 'Queued'
      : j?.status === 'importing'
        ? 'Importing'
        : frame
          ? 'Grading · Live ' + frame.number
          : 'Grading'
  return (
    <div className="editor">
      <Header session={session} account={account} filename={p.name}>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              id="export"
              variant="outline"
              size="lg"
              aria-label="Export photo"
              disabled={!!task || pending || !p.imgid}
            >
              <Download data-icon="inline-start" />
              <span>Export</span>
              <ChevronDown data-icon="inline-end" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent className="exports fold" align="end" sideOffset={9}>
            <DropdownMenuGroup>
              <DropdownMenuLabel>Export {gradeLabel(grade)}</DropdownMenuLabel>
              <DropdownMenuItem onSelect={() => save(false)}>
                <Picture />
                <span>
                  JPEG<small>Full size, ready to share</small>
                </span>
              </DropdownMenuItem>
              {grade != null && (
                <DropdownMenuItem onSelect={() => addToPortfolio({ photoId: p.id, grade })}>
                  <ImagePlus />
                  <span>
                    Add to portfolio<small>Choose a gallery for this version</small>
                  </span>
                </DropdownMenuItem>
              )}
              <DropdownMenuItem onSelect={() => save(true)}>
                <Layers />
                <span>
                  {raw ? 'RAW + edits' : 'Original + edits'}
                  <small>{ext} + darktable XMP in a ZIP</small>
                </span>
              </DropdownMenuItem>
            </DropdownMenuGroup>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button
          id="activity-toggle"
          aria-label="Run activity"
          aria-expanded={open}
          variant={open ? 'default' : 'ghost'}
          size="lg"
          onClick={() => activity(!open)}
        >
          <PanelRight data-icon="inline-start" />
          <span>Activity</span>
        </Button>
      </Header>
      <div className="work-area">
        <main className="workbench">
          <Viewer p={p} selected={selected} frame={frame} compare={compare} refresh={refresh} />
          <div className="tools">
            <div className="history-tools">
              <IconButton
                label="Undo"
                disabled={!!task || pending || !p.imgid}
                onClick={() => edit('undo')}
              >
                <Undo2 />
              </IconButton>
              <IconButton
                label="Redo"
                disabled={!!task || pending || !p.imgid}
                onClick={() => edit('redo')}
              >
                <Redo2 />
              </IconButton>
            </div>
            {versions.length > 1 && (
              <>
                <Separator orientation="vertical" />
                <div className="grade-tools">
                  <IconButton
                    label="Previous grade"
                    disabled={!!task || index < 1}
                    onClick={() => choose(versions[index - 1])}
                  >
                    <ChevronLeft />
                  </IconButton>
                  <ToggleGroup
                    ref={grades}
                    type="single"
                    aria-label="Photo grades"
                    value={String(selected)}
                    disabled={!!task}
                    onValueChange={(v) => choose(versions.find((n) => String(n) === v))}
                    className="versions"
                  >
                    {versions.map((n) => (
                      <ToggleGroupItem
                        key={String(n)}
                        value={String(n)}
                        title={
                          n === 'live'
                            ? 'Follow Codex previews'
                            : n == null
                              ? 'Current'
                              : p.grades[n]?.prompt || gradeLabel(n)
                        }
                      >
                        {n === 'live' ? (
                          <>
                            <span className="dot" />
                            Live <Roll dir={1} n={frame!.number} />
                          </>
                        ) : (
                          gradeLabel(n)
                        )}
                      </ToggleGroupItem>
                    ))}
                  </ToggleGroup>
                  <IconButton
                    label="Next grade"
                    disabled={!!task || index >= versions.length - 1}
                    onClick={() => choose(versions[index + 1])}
                  >
                    <ChevronRight />
                  </IconButton>
                </div>
                <Separator orientation="vertical" />
                <Button
                  variant="ghost"
                  aria-pressed={compare && !suspend && selected !== 0}
                  aria-label="Compare"
                  className="compare"
                  disabled={!!task || suspend}
                  onClick={compareWithBase}
                >
                  <Columns2 data-icon="inline-start" />
                  <span>Compare</span>
                </Button>
              </>
            )}
          </div>
          {hasError && (
            <Alert className="error-row">
              <TriangleAlert />
              <AlertDescription>
                <span>{j.error || 'Grading stopped.'}</span>
                <Button variant="outline" size="sm" disabled={!!task} onClick={() => send(true)}>
                  <RotateCcw data-icon="inline-start" />
                  Retry
                </Button>
              </AlertDescription>
            </Alert>
          )}
          <form
            className="aci"
            onSubmit={(e) => {
              e.preventDefault()
              pending ? stop() : send()
            }}
          >
            <InputGroup className="aci-box" data-busy={pending}>
              {pending ? (
                <div role="status" className="working-msg">
                  <Rays />
                  {task || workingText}
                  <span>You can close this tab.</span>
                </div>
              ) : (
                <InputGroupTextarea
                  id="prompt"
                  value={prompt}
                  aria-label="Style or editing instructions"
                  maxLength={12000}
                  rows={1}
                  disabled={!!task || !p.imgid}
                  onChange={(e) => type(e.currentTarget.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                      e.preventDefault()
                      send()
                    }
                  }}
                  placeholder={
                    task ||
                    (!connected
                      ? 'Sign in to grade'
                      : grade === 0
                        ? 'Style (optional), e.g. warm film or vintage'
                        : 'Refine the grade…')
                  }
                />
              )}
              <InputGroupAddon align="inline-end">
                <InputGroupButton
                  className="aci-go"
                  variant="default"
                  size="icon-sm"
                  type="submit"
                  disabled={!!task || (!pending && !p.imgid)}
                  aria-label={pending ? 'Stop grading' : 'Send'}
                >
                  {pending ? <Square fill="currentColor" /> : <ArrowUp />}
                </InputGroupButton>
              </InputGroupAddon>
            </InputGroup>
          </form>
        </main>
        <Activity p={p} run={run} open={open} narrow={narrow} close={() => activity(false)} />
      </div>
    </div>
  )
}
