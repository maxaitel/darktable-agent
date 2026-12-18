// Bencho MCP · the Web Audio voices share one context and noise buffer.
type Note = {
  hz: number
  to?: number
  ms: number
  gain?: number
  wave?: OscillatorType
  cut?: number
  at?: number
  atk?: number
  noise?: BiquadFilterType
  q?: number
  glide?: number
  lin?: boolean
}

let ctx: AudioContext | null = null
let noise: AudioBuffer | null = null

/* Browsers only start audio after a user gesture: call this from a
   click, tap or key handler. */
export function playNotes(notes: readonly Note[], volume = 1) {
  ctx ??= new AudioContext()
  const c = ctx
  if (c.state !== 'running') void c.resume().catch(() => {})
  if (!noise) {
    noise = c.createBuffer(1, Math.floor(c.sampleRate * 2), c.sampleRate)
    const d = noise.getChannelData(0)
    for (let i = 0; i < d.length; i++) d[i] = Math.random() * 2 - 1
  }
  const base = c.currentTime + 0.005
  for (const n of notes) {
    const t0 = base + (n.at ?? 0) / 1000
    const t1 = t0 + n.ms / 1000
    const tg = n.glide ? t0 + n.glide / 1000 : t1
    let src: AudioScheduledSourceNode
    let head: AudioNode
    if (n.noise) {
      const s = c.createBufferSource()
      s.buffer = noise
      s.loop = true
      const f = c.createBiquadFilter()
      f.type = n.noise
      f.frequency.setValueAtTime(n.hz, t0)
      if (n.to) f.frequency.exponentialRampToValueAtTime(n.to, tg)
      if (n.q !== undefined) f.Q.value = n.q
      s.connect(f)
      src = s
      head = f
    } else {
      const o = c.createOscillator()
      o.type = n.wave ?? 'sine'
      o.frequency.setValueAtTime(n.hz, t0)
      if (n.to) o.frequency.exponentialRampToValueAtTime(n.to, tg)
      src = o
      head = o
    }
    const g = c.createGain()
    const atk = Math.min((n.atk ?? 4) / 1000, (n.ms / 1000) * 0.6)
    const peak = (n.gain ?? 0.05) * volume
    g.gain.setValueAtTime(0.0001, t0)
    if (n.lin) g.gain.linearRampToValueAtTime(peak, t0 + atk)
    else g.gain.exponentialRampToValueAtTime(peak, t0 + atk)
    g.gain.exponentialRampToValueAtTime(0.0001, t1)
    let tail: AudioNode = head
    if (n.cut) {
      const f = c.createBiquadFilter()
      f.type = 'lowpass'
      f.frequency.value = n.cut
      head.connect(f)
      tail = f
    }
    tail.connect(g).connect(c.destination)
    if (n.noise) (src as AudioBufferSourceNode).start(t0, Math.random() * 1.5)
    else src.start(t0)
    src.stop(t1 + 0.02)
  }
}

/* Tick — The bench's own selection mark, for a tab, a row or a switch. */
const clickNotes: Note[] = [
  {
    hz: 196,
    to: 130,
    ms: 150,
    gain: 0.07,
    wave: 'sine',
    cut: 900,
  },
]

export const playClick = (volume = 1) => playNotes(clickNotes, volume)

/* Glass — A warm glass note that shimmers once, for a result that is there. */
const readyNotes: Note[] = [
  {
    hz: 1500,
    ms: 5,
    gain: 0.024,
    noise: 'lowpass',
    q: -3,
    atk: 1,
  },
  {
    hz: 392,
    ms: 500,
    gain: 0.032,
    atk: 3,
  },
  {
    hz: 1081.92,
    ms: 235,
    gain: 0.0095,
    atk: 3,
  },
  {
    hz: 2116.8,
    ms: 143,
    gain: 0.0032,
    atk: 3,
  },
  {
    hz: 393.2,
    ms: 465,
    gain: 0.015,
    atk: 3,
  },
]

export const playReady = (volume = 1) => playNotes(readyNotes, volume)

/* Sent — Air rushing upward and a small tick, for something sent. */
const sentNotes: Note[] = [
  {
    hz: 800,
    to: 3200,
    ms: 220,
    gain: 0.022,
    noise: 'bandpass',
    q: 1,
    atk: 60,
    lin: true,
  },
  {
    hz: 1568,
    ms: 110,
    gain: 0.03,
    wave: 'sine',
    cut: 3200,
    atk: 3,
    at: 200,
  },
]

export const playSent = (volume = 1) => playNotes(sentNotes, volume)

/* Whisk — A deep, short sound for moving between views. */
const whiskNotes: Note[] = [
  {
    hz: 124,
    to: 65,
    ms: 130,
    gain: 0.067,
    wave: 'sine',
    cut: 560,
    atk: 50,
  },
]

export const playWhisk = (volume = 1) => playNotes(whiskNotes, volume)

/* Pick — A warm, quick sound for selection feedback. */
const pickNotes: Note[] = [
  {
    hz: 245,
    ms: 41,
    gain: 0.044,
    wave: 'square',
    cut: 2400,
    atk: 6,
  },
]

export const playPick = (volume = 1) => playNotes(pickNotes, volume)

/* Download — Four notes stepping down to a soft landing, for a download. */
const downloadNotes: Note[] = [
  {
    hz: 784,
    ms: 90,
    gain: 0.03,
    wave: 'sine',
    cut: 2600,
    atk: 6,
  },
  {
    hz: 587,
    ms: 90,
    gain: 0.03,
    wave: 'sine',
    cut: 2200,
    atk: 6,
    at: 70,
  },
  {
    hz: 494,
    ms: 90,
    gain: 0.03,
    wave: 'sine',
    cut: 2000,
    atk: 6,
    at: 140,
  },
  {
    hz: 392,
    ms: 220,
    gain: 0.032,
    wave: 'sine',
    cut: 2000,
    atk: 6,
    at: 210,
  },
  {
    hz: 150,
    to: 110,
    ms: 90,
    gain: 0.04,
    wave: 'sine',
    cut: 600,
    atk: 3,
    glide: 30,
    at: 280,
  },
]

export const playDownload = (volume = 1) => playNotes(downloadNotes, volume)

/* Upload — Four notes climbing over rising air, for an upload. */
const uploadNotes: Note[] = [
  {
    hz: 900,
    to: 2600,
    ms: 300,
    gain: 0.012,
    noise: 'bandpass',
    q: 1,
    atk: 80,
    lin: true,
  },
  {
    hz: 392,
    ms: 90,
    gain: 0.03,
    wave: 'sine',
    cut: 2000,
    atk: 6,
  },
  {
    hz: 494,
    ms: 90,
    gain: 0.03,
    wave: 'sine',
    cut: 2000,
    atk: 6,
    at: 70,
  },
  {
    hz: 587,
    ms: 90,
    gain: 0.03,
    wave: 'sine',
    cut: 2200,
    atk: 6,
    at: 140,
  },
  {
    hz: 784,
    ms: 260,
    gain: 0.032,
    wave: 'sine',
    cut: 2600,
    atk: 6,
    at: 210,
  },
]

export const playUpload = (volume = 1) => playNotes(uploadNotes, volume)

/* Locked — A firm low knock, like a handle that is locked. */
const mechErrorNotes: Note[] = [
  {
    hz: 430,
    ms: 18,
    gain: 0.44,
    noise: 'bandpass',
    q: 4,
    atk: 1,
  },
  {
    hz: 293.66,
    ms: 71,
    gain: 0.066,
    atk: 3,
  },
  {
    hz: 810.5,
    ms: 35,
    gain: 0.02,
    atk: 3,
  },
  {
    hz: 1585.8,
    ms: 31,
    gain: 0.0066,
    atk: 3,
  },
  {
    hz: 698.46,
    ms: 55,
    gain: 0.029,
    atk: 3,
  },
  {
    hz: 1927.75,
    ms: 31,
    gain: 0.0087,
    atk: 3,
  },
  {
    hz: 3771.7,
    ms: 31,
    gain: 0.0029,
    atk: 3,
  },
  {
    hz: 1830,
    ms: 7,
    gain: 0.14,
    noise: 'bandpass',
    q: 3,
    atk: 1,
  },
]

export const playMechError = (volume = 1) => playNotes(mechErrorNotes, volume)

const voices = {
  click: playClick,
  ready: playReady,
  sent: playSent,
  whisk: playWhisk,
  pick: playPick,
  download: playDownload,
  upload: playUpload,
  error: playMechError,
}
const muteKey = 'darkroom.muted'
const listeners = new Set<() => void>()
let muted = false
try {
  muted = localStorage.getItem(muteKey) === 'true'
} catch {
  /* In-memory preference only. */
}
export const enabled = () => !muted
export function subscribeSound(update: () => void) {
  const changed = (e: StorageEvent) => {
    if (e.key === muteKey) {
      muted = e.newValue === 'true'
      update()
    }
  }
  listeners.add(update)
  window.addEventListener('storage', changed)
  return () => {
    listeners.delete(update)
    window.removeEventListener('storage', changed)
  }
}
export function setSound(on: boolean) {
  muted = !on
  try {
    localStorage.setItem(muteKey, String(muted))
  } catch {
    /* Keep this tab's preference. */
  }
  for (const update of listeners) update()
  if (on) cue('click')
}
export function cue(name: keyof typeof voices) {
  if (muted || typeof AudioContext === 'undefined' || document.hidden) return
  if (name === 'ready' && !ctx) return
  try {
    voices[name](name === 'click' ? 0.35 : 0.48)
  } catch {
    /* Audio is optional. */
  }
}
