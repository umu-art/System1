import { useEffect, useRef, useState } from 'react'

type Phase = 'idle' | 'connecting' | 'recording' | 'transcribing'
const recordingLimitMs = 120_000

function recordAudio(recorder: MediaRecorder): Promise<Blob> {
  return new Promise((resolve, reject) => {
    const chunks: Blob[] = []
    const timeout = window.setTimeout(() => {
      if (recorder.state === 'recording') recorder.stop()
    }, recordingLimitMs)
    recorder.ondataavailable = ({ data }) => {
      if (data.size) chunks.push(data)
    }
    recorder.onerror = () => {
      window.clearTimeout(timeout)
      reject(new Error('Не удалось записать голос.'))
    }
    recorder.onstop = () => {
      window.clearTimeout(timeout)
      resolve(new Blob(chunks, { type: recorder.mimeType }))
    }
    try {
      recorder.start()
    } catch (error) {
      window.clearTimeout(timeout)
      reject(error)
    }
  })
}

export function useVoiceInput(transcribe: (audio: Blob) => Promise<void>) {
  const [phase, setPhase] = useState<Phase>('idle')
  const [error, setError] = useState('')
  const sessionRef = useRef<{ stream?: MediaStream; recorder?: MediaRecorder } | null>(null)
  const enabled = typeof MediaRecorder !== 'undefined' && typeof AudioContext !== 'undefined'
    && typeof OfflineAudioContext !== 'undefined' && Boolean(navigator.mediaDevices?.getUserMedia)

  useEffect(() => () => {
    const active = sessionRef.current
    sessionRef.current = null
    if (active?.recorder?.state === 'recording') active.recorder.stop()
    active?.stream?.getTracks().forEach((track) => track.stop())
  }, [])

  async function toggle() {
    const active = sessionRef.current
    if (active) {
      if (active.recorder?.state === 'recording') active.recorder.stop()
      return
    }
    if (!enabled) return
    const capture: NonNullable<typeof sessionRef.current> = {}
    sessionRef.current = capture
    setError('')
    setPhase('connecting')
    try {
      capture.stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      if (sessionRef.current !== capture) return
      capture.recorder = new MediaRecorder(capture.stream)
      const recording = recordAudio(capture.recorder)
      setPhase('recording')
      const audio = await recording
      capture.stream.getTracks().forEach((track) => track.stop())
      if (sessionRef.current !== capture) return
      if (!audio.size) throw new Error('Запись пуста. Попробуйте ещё раз.')
      setPhase('transcribing')
      const wav = await toVoiceWav(audio)
      if (sessionRef.current === capture) await transcribe(wav)
    } catch (cause) {
      if (sessionRef.current === capture) {
        setError(cause instanceof Error && cause.name === 'NotAllowedError'
          ? 'Разрешите доступ к микрофону в браузере.'
          : cause instanceof Error ? cause.message : 'Не удалось распознать речь.')
      }
    } finally {
      capture.stream?.getTracks().forEach((track) => track.stop())
      if (sessionRef.current === capture) {
        sessionRef.current = null
        setPhase('idle')
      }
    }
  }

  return { enabled, phase, error, toggle }
}

async function toVoiceWav(audio: Blob) {
  const sampleRate = 16000
  let decoded: AudioBuffer
  const context = new AudioContext()
  try {
    decoded = await context.decodeAudioData(await audio.arrayBuffer())
  } finally {
    await context.close()
  }

  const frames = Math.max(1, Math.ceil(decoded.duration * sampleRate))
  const offline = new OfflineAudioContext(1, frames, sampleRate)
  const source = offline.createBufferSource()
  source.buffer = decoded
  source.connect(offline.destination)
  source.start()
  const samples = (await offline.startRendering()).getChannelData(0)

  const dataSize = samples.length * 2
  const wav = new DataView(new ArrayBuffer(44 + dataSize))
  const putTag = (offset: number, tag: string) => {
    for (let i = 0; i < tag.length; i++) wav.setUint8(offset + i, tag.charCodeAt(i))
  }
  putTag(0, 'RIFF')
  wav.setUint32(4, 36 + dataSize, true)
  putTag(8, 'WAVE')
  putTag(12, 'fmt ')
  wav.setUint32(16, 16, true)
  wav.setUint16(20, 1, true)
  wav.setUint16(22, 1, true)
  wav.setUint32(24, sampleRate, true)
  wav.setUint32(28, sampleRate * 2, true)
  wav.setUint16(32, 2, true)
  wav.setUint16(34, 16, true)
  putTag(36, 'data')
  wav.setUint32(40, dataSize, true)
  for (let i = 0; i < samples.length; i++) {
    const sample = Math.max(-1, Math.min(1, samples[i]))
    wav.setInt16(44 + i * 2, Math.round(sample * (sample < 0 ? 32768 : 32767)), true)
  }
  return new Blob([wav.buffer], { type: 'audio/wav' })
}
