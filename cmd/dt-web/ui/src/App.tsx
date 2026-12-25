import { lazy, Suspense, useEffect, useLayoutEffect, useState, useCallback, useRef } from 'react'
import { Images } from 'lucide-react'
import { toast } from 'sonner'
import { Header } from '@/components/common'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogTitle,
  DialogHeader,
  DialogDescription,
} from '@/components/ui/dialog'
import { Empty, EmptyTitle, EmptyDescription } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { get, post, library, isBusy, inProgress, message, type Photo, type Session } from '@/lib/api'
import { cue } from '@/lib/sounds'
import Library from './Library'
import Editor from './Editor'
import type { Selection } from './Portfolios'
import UploadDialog, { type UploadRef } from './Upload'

const Portfolios = lazy(() => import('./Portfolios'))

function route() {
  return location.hash.match(/^#photo\/([a-z2-7]+)$/)?.[1]
}
type Device = { verificationUrl: string; userCode: string }

export default function App() {
  const [id, navigate] = useState(route)
  const [session, setSession] = useState<Session>()
  const [login, setLogin] = useState<Device>()
  const [photos, setPhotos] = useState<Photo[]>()
  const [error, setError] = useState('')
  const [portfolio, setPortfolio] = useState<{ source?: Selection }>()
  const addToPortfolio = (source: Selection) => setPortfolio({ source })
  const [uploading, setUploading] = useState(false)
  const imports = useRef<UploadRef>(null)
  const seq = useRef(0)
  const tag = useRef('')
  const gridY = useRef(0)
  const last = useRef<Set<string>>(new Set())
  const connected = !!(session?.hosted || session?.account)
  const running = photos?.some(isBusy)
  const working = photos?.some(inProgress)
  const photo = photos?.find((p) => p.id === id)
  const active = !!photo
  const refresh = useCallback(async () => {
    const ticket = ++seq.current
    try {
      const update = await library(tag.current)
      if (ticket !== seq.current) return
      setError('')
      if (!update) return
      const result = update.photos
      tag.current = update.tag
      const done = result.filter((p) => p.job?.unseen && !inProgress(p) && last.current.has(p.id))
      if (done.length) {
        cue('ready')
        if (
          !document.hidden &&
          !document.querySelector('[role="dialog"], .transfer-pill') &&
          (done.length > 1 || done[0].id !== route())
        )
          toast.success(done.length > 1 ? 'Grades ready' : done[0].name + ' is ready')
      }
      last.current = new Set(result.filter(inProgress).map((p) => p.id))
      setPhotos(result)
    } catch (e) {
      if (ticket === seq.current) setError(message(e))
    }
  }, [])
  const init = useCallback(async () => {
    try {
      setError('')
      const [who] = await Promise.all([get<Session>('/api/session'), refresh()])
      setSession(who)
    } catch (e) {
      setError(message(e))
    }
  }, [refresh])
  useEffect(() => {
    void init()
    const hash = () => {
      const next = route()
      if (next && !document.querySelector('.editor')) gridY.current = scrollY
      navigate(next)
    }
    const show = () => {
      if (!document.hidden) refresh()
    }
    window.addEventListener('hashchange', hash)
    window.addEventListener('online', show)
    document.addEventListener('visibilitychange', show)
    return () => {
      window.removeEventListener('hashchange', hash)
      window.removeEventListener('online', show)
      document.removeEventListener('visibilitychange', show)
    }
  }, [init, refresh])
  useEffect(() => {
    if (!session) return
    const t = setInterval(
      () => {
        if (!document.hidden) refresh()
      },
      working || uploading ? 2600 : 25000,
    )
    return () => clearInterval(t)
  }, [working, uploading, refresh, session])
  useLayoutEffect(() => {
    window.scrollTo(0, active ? 0 : gridY.current)
  }, [active])
  useEffect(() => {
    document.title = photo ? photo.name + ' · Darkroom' : 'Library · Darkroom'
  }, [photo?.name])
  useEffect(() => {
    if (!login) return
    let ended = false
    const t = setInterval(async () => {
      try {
        const next = await get<Session>('/api/account')
        if (ended || next.pending) return
        if (!next.account) throw Error(next.error || 'Sign in ended.')
        setSession(next)
        setLogin(undefined)
      } catch (e) {
        if (!ended) {
          setLogin(undefined)
          toast.error(message(e))
        }
      }
    }, 2200)
    return () => {
      ended = true
      clearInterval(t)
    }
  }, [login])
  const account = async () => {
    if (session?.hosted) {
      location.assign('/cdn-cgi/access/logout')
      return
    }
    try {
      if (session?.account) {
        if (running || uploading) {
          toast.info('Wait for your grades to finish before disconnecting Codex.')
          return
        }
        await post('/api/logout')
        await init()
      } else setLogin(await post<Device>('/api/login'))
    } catch (e) {
      toast.error(message(e))
    }
  }
  if (!photos || !session)
    return (
      <div className="splash">
        {error ? (
          <Empty>
            <EmptyTitle>Couldn’t open your library</EmptyTitle>
            <EmptyDescription>{error}</EmptyDescription>
            <Button onClick={() => location.reload()}>Reconnect</Button>
          </Empty>
        ) : (
          <Spinner aria-label="Loading library" />
        )}
      </div>
    )
  const open = () => imports.current?.open()
  return (
    <>
      <div hidden={active}>
        <Header session={session} account={account}>
          <Button variant="ghost" className="pf-open" onClick={() => setPortfolio({})}>
            <Images /> Portfolios
          </Button>
        </Header>
        <Library
          photos={photos}
          addToPortfolio={addToPortfolio}
          open={open}
          connected={connected}
          batching={uploading}
        />
      </div>
      {photo && (
        <Editor
          addToPortfolio={addToPortfolio}
          key={photo.id}
          p={photo}
          session={session}
          account={account}
          refresh={refresh}
        />
      )}
      {error && (
        <div className="offline" role="alert">
          {error}
          <Button variant="outline" onClick={() => location.reload()}>
            Reconnect
          </Button>
        </div>
      )}
      {portfolio && (
        <Suspense fallback={null}>
          <Portfolios photos={photos} source={portfolio.source} close={() => setPortfolio(undefined)} />
        </Suspense>
      )}
      <UploadDialog
        ref={imports}
        connected={connected}
        signin={account}
        refresh={refresh}
        after={setUploading}
      />
      <Dialog
        open={!!login}
        onOpenChange={(visible) => {
          if (!visible) {
            setLogin(undefined)
            post('/api/login/cancel').catch(() => {})
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Connect Codex</DialogTitle>
            <DialogDescription>
              Use this one-time code on OpenAI’s device page. Keep it private.
            </DialogDescription>
          </DialogHeader>
          <code className="login-code">{login?.userCode}</code>
          <DialogFooter>
            <Button asChild>
              <a href={login?.verificationUrl} target="_blank" rel="noopener noreferrer">
                Open verification page
              </a>
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
