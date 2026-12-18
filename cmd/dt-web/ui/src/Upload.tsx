import { useState, useRef, useEffect, useImperativeHandle, type Ref } from 'react'
import { Check, Plus, Upload, X, TriangleAlert, ArrowUp } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogTitle,
  DialogHeader,
  DialogDescription,
  DialogContent,
  DialogFooter,
} from '@/components/ui/dialog'
import { Field, FieldLabel, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Progress } from '@/components/ui/progress'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Rays, UploadPage, UploadPercentage } from '@/components/bencho'
import { upload, type Upload as Transfer, message } from '@/lib/api'
import { cue } from '@/lib/sounds'

type Row = Transfer & { key: number; error?: string; pending?: boolean }
export type UploadRef = { open: (files?: File[]) => void }
type Props = {
  ref: Ref<UploadRef>
  refresh: () => void
  after: (busy: boolean) => void
  connected: boolean
  signin: () => void
}
let serial = 0
function displaySize(bytes: number) {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1048576) return Math.round(bytes / 1024) + ' KB'
  return (bytes / 1048576).toFixed(1) + ' MB'
}

export default function UploadDialog({ ref, refresh, after, connected, signin }: Props) {
  const picker = useRef<HTMLInputElement>(null)
  const [open, setOpen] = useState(false)
  const [rows, setRows] = useState<Row[]>([])
  const [prompt, setPrompt] = useState('')
  const [working, setWorking] = useState(false)
  const [dragging, setDragging] = useState(false)
  const started = rows.some((row) => row.id !== undefined)
  const errors = rows.filter((row) => row.error)
  const uploaded = rows.filter((row) => row.accepted).length
  const total = rows.reduce((t, r) => t + r.file.size, 0)
  const pct = total ? Math.floor((rows.reduce((t, r) => t + r.offset, 0) / total) * 100) : 0
  const add = (files: File[]) => {
    if (!files.length) return
    if (working) {
      toast.info('Wait for this upload to finish.')
      return
    }
    // A previous batch's close-safe notification must not outlive the next selection.
    toast.dismiss('uploads-saved')
    setRows((old) => [...old, ...files.map((file) => ({ file, key: ++serial, offset: 0 }))])
    setOpen(true)
  }
  function choose() {
    picker.current?.click()
  }
  useImperativeHandle(ref, () => ({
    open(files) {
      if (!connected) {
        signin()
        return
      }
      if (files) add(files)
      else if (rows.length) setOpen(true)
      else choose()
    },
  }))
  useEffect(() => {
    if (!working) return
    const leave = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = true
    }
    window.addEventListener('beforeunload', leave)
    return () => window.removeEventListener('beforeunload', leave)
  }, [working])
  useEffect(() => {
    const drag = (e: DragEvent) => {
      if (!e.dataTransfer?.types.includes('Files')) return
      e.preventDefault()
      if (!working) setDragging(true)
    }
    function leave(e: DragEvent) {
      if (!e.relatedTarget) setDragging(false)
    }
    function drop(e: DragEvent) {
      e.preventDefault()
      setDragging(false)
      const files = Array.from(e.dataTransfer?.files ?? [])
      if (files.length && connected) add(files)
      else if (files.length) signin()
    }
    window.addEventListener('dragover', drag)
    window.addEventListener('dragleave', leave)
    window.addEventListener('drop', drop)
    return () => {
      window.removeEventListener('dragover', drag)
      window.removeEventListener('dragleave', leave)
      window.removeEventListener('drop', drop)
    }
  })
  function close() {
    setOpen(false)
    if (!working) {
      setRows([])
      setPrompt('')
      after(false)
    }
  }
  function remove(key: number) {
    const rest = rows.filter((r) => r.key !== key)
    if (rest.length === 0 || rest.every((row) => row.accepted)) close()
    else setRows(rest)
  }

  async function send() {
    if (working || !rows.length) return
    const data = rows.map((row) => ({ ...row, error: undefined }) as Row)
    const repaint = () => setRows(data.map((row) => ({ ...row })))
    const pending = data.filter((r) => !r.accepted)
    setWorking(true)
    after(true)
    cue('sent')
    const next = async () => {
      for (let row = pending.shift(); row; row = pending.shift()) {
        row.pending = true
        repaint()
        try {
          await upload(row, prompt, repaint)
          refresh()
        } catch (error) {
          row.error = message(error)
        } finally {
          row.pending = false
          repaint()
        }
      }
    }
    await Promise.all([next(), next()])
    setWorking(false)
    if (data.some((row) => row.error)) {
      setOpen(true)
      cue('error')
      return
    }
    setRows([])
    setPrompt('')
    setOpen(false)
    after(false)
    const count = data.length
    cue('upload')
    toast.success(count === 1 ? 'Photo uploaded' : count + ' photos uploaded', {
      id: 'uploads-saved',
      description: 'Grading will continue on the server. You can close this tab.',
      duration: 8500,
    })
  }
  return (
    <>
      <input
        ref={picker}
        type="file"
        multiple
        hidden
        id="files"
        aria-label="Choose photos"
        accept="image/*,.cr3,.cr2,.crw,.dng,.nef,.nrw,.arw,.raf,.orf,.rw2,.pef,.srw,.3fr,.iiq,.rwl,.raw,.exr,.jxl"
        onChange={(e) => {
          add(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
      {working && !open && (
        <Button className="transfer-pill" onClick={() => setOpen(true)}>
          <Rays /> Uploading {pct}% · Keep this tab open
        </Button>
      )}
      {dragging && !open && (
        <div className="drop-overlay upl-zone">
          <Upload />
          Drop photos to grade
        </div>
      )}
      <Dialog
        open={open}
        onOpenChange={(v) => {
          if (!v) close()
        }}
      >
        <DialogContent className="import-dialog">
          <DialogHeader>
            <DialogTitle>
              {working
                ? 'Uploading photos'
                : errors.length
                  ? 'Some photos need attention'
                  : 'Upload photos'}
            </DialogTitle>
            <DialogDescription>
              {working
                ? 'Keep this tab open while the files transfer.'
                : errors.length
                  ? 'Photos already uploaded will keep grading. Retry the remaining files or remove them.'
                  : 'Each photo gets its own grade. You can leave once the upload finishes.'}
            </DialogDescription>
          </DialogHeader>
          <ScrollArea className="upload-list">
            {rows.map((r) => (
              <div className="upload-row" key={r.key}>
                <div className="upl-icon">
                  {r.accepted ? (
                    <span className="upl-tick">
                      <Check />
                    </span>
                  ) : r.error ? (
                    <TriangleAlert className="problem" size={19} />
                  ) : r.pending ? (
                    <Rays />
                  ) : (
                    <UploadPage name={r.file.name} />
                  )}
                </div>
                <div>
                  <p className="truncate" title={r.file.name}>
                    {r.file.name}
                  </p>
                  {r.error && <p className="problem">{r.error}</p>}
                </div>
                <span>
                  {r.accepted
                    ? 'Saved'
                    : r.pending
                      ? Math.floor((r.offset / Math.max(1, r.file.size)) * 100) + '%'
                      : displaySize(r.file.size)}
                </span>
                {!working && !r.accepted && (
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={'Remove ' + r.file.name}
                    onClick={() => remove(r.key)}
                  >
                    <X />
                  </Button>
                )}
              </div>
            ))}
          </ScrollArea>
          {working ? (
            <div className="transfer">
              <Progress value={pct} aria-label="Uploading photos" />
              <span>
                {uploaded} of {rows.length} uploaded · <UploadPercentage value={pct} />
              </span>
            </div>
          ) : (
            <form
              id="grade-batch"
              onSubmit={(e) => {
                e.preventDefault()
                send()
              }}
            >
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="style">
                    Style <span className="hint">(optional)</span>
                  </FieldLabel>
                  <Input
                    id="style"
                    value={prompt}
                    disabled={started}
                    placeholder="warm film, vintage…"
                    maxLength={12000}
                    onChange={(e) => setPrompt(e.target.value)}
                  />
                </Field>
              </FieldGroup>
            </form>
          )}
          <DialogFooter>
            {working ? (
              <Button variant="outline" onClick={() => setOpen(false)}>
                Hide upload progress
              </Button>
            ) : (
              <>
                {!started && (
                  <Button variant="ghost" onClick={choose}>
                    <Plus data-icon="inline-start" />
                    Add photos
                  </Button>
                )}
                <Button form="grade-batch" type="submit">
                  {errors.length
                    ? 'Retry uploads'
                    : rows.length === 1
                      ? 'Upload & grade'
                      : 'Upload & grade ' + rows.length + ' photos'}
                  <ArrowUp data-icon="inline-end" />
                </Button>
              </>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
