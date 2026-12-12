<script setup lang="ts">
import playerDocument from '~/lib/simulation-player.html?raw'

import { guidedLessons as trainingLessons } from '~/lib/guidedLessons'
import type { TrainingLessonId } from '~/lib/trainingLessons'

interface Dataset {
  module: 'rental.basic' | 'inventory.basic' | 'finance.basic' | 'core'
  source: 'workspace' | 'example' | 'ai'
  items: { label: string, quantity: number, unitPrice: number }[]
}
const props = defineProps<{ dataset: Dataset; lessonId?: TrainingLessonId }>()
const lesson = computed(() => trainingLessons.find(item => item.id === props.lessonId))
const emit = defineEmits<{ stop: [], complete: [] }>()
const frame = ref<HTMLIFrameElement>()
const playing = ref(true)
const active = ref(true)
const position = ref(0)
const ready = ref(false)
function send(type: string, payload?: unknown) {
  frame.value?.contentWindow?.postMessage({ type, payload }, '*')
}
const voiceEnabled = ref(false)
const voiceNotice = ref('')
let synth: SpeechSynthesis | undefined
let voice: SpeechSynthesisVoice | undefined
let utterance: SpeechSynthesisUtterance | undefined
let recording: HTMLAudioElement | undefined
let watchdog: number | undefined
let narration = ''

function cancelSpeech() {
  window.clearTimeout(watchdog)
  if (recording) {
    recording.onended = recording.onerror = null
    recording.pause()
    recording = undefined
  }
  if (utterance) {
    utterance.onend = utterance.onerror = null
    utterance = undefined
    synth?.cancel()
  }
}

function loadVoices() {
  const available = synth?.getVoices().filter(v => /^id(?:-ID)?$/i.test(v.lang.replace('_', '-'))) ?? []
  voice = available.find(v => v.localService) ?? available[0]
}

function playRecording() {
  const clip = new Audio('/training-audio/' + (props.lessonId ?? props.dataset.module) + '/' + position.value + '.mp3')
  recording = clip
  clip.onended = () => {
    if (clip !== recording) return
    cancelSpeech()
    send('voice-release', position.value)
  }
  const fallback = () => {
    if (clip !== recording) return
    cancelSpeech()
    voiceEnabled.value = false
    voiceNotice.value = 'Rekaman belum dapat diputar. Tur dilanjutkan dengan teks.'
    send('voice-release', position.value)
  }
  clip.onerror = fallback
  watchdog = window.setTimeout(fallback, 120000)
  clip.play().catch(fallback)
}

function narrate() {
  cancelSpeech()
  if (!playing.value || !voiceEnabled.value || !narration) {
    send('voice-release', position.value)
    return
  }
  send('voice-hold', position.value)
  if (!voice || !synth) {
    playRecording()
    return
  }
  const speech = new SpeechSynthesisUtterance(narration)
  utterance = speech
  speech.voice = voice
  speech.lang = 'id-ID'
  speech.onend = () => {
    if (speech !== utterance) return
    cancelSpeech()
    send('voice-release', position.value)
  }
  const fallback = () => {
    if (speech !== utterance) return
    cancelSpeech()
    playRecording()
  }
  speech.onerror = fallback
  watchdog = window.setTimeout(fallback, Math.min(120000, 12000 + narration.length * 140))
  try { synth.speak(speech) } catch { fallback() }
}

function setVoice() {
  voiceEnabled.value = !voiceEnabled.value
  voiceNotice.value = ''
  narrate()
}

function jump(type: 'previous' | 'replay') {
  cancelSpeech()
  playing.value = type === 'replay'
  send(type)
}

function start() {
  if (!active.value) return
  send('start', { module: props.dataset.module, source: props.dataset.source,
    items: props.dataset.items.map(({ label, quantity, unitPrice }) => ({ label, quantity, unitPrice })),
    lesson: lesson.value ? JSON.parse(JSON.stringify(lesson.value)) : undefined,
    dark: document.documentElement.dataset.theme === 'dark' })
}
function end(reason: 'complete' | 'stop') {
  cancelSpeech()
  active.value = false
  if (reason === 'complete') emit('complete')
  else emit('stop')
}
function toggle() {
  playing.value = !playing.value
  send(playing.value ? 'play' : 'pause')
  narrate()
}
function receive(event: MessageEvent) {
  if (!active.value || event.source !== frame.value?.contentWindow || event.origin !== 'null') return
  if (event.data?.type === 'complete') end('complete')
  else if (event.data?.type === 'position') {
    cancelSpeech()
    position.value = event.data.step
    narration = typeof event.data.narration === 'string' ? event.data.narration : ''
    narrate()
    ready.value = true
  }
}
onMounted(() => {
  window.addEventListener('message', receive)
  if ('speechSynthesis' in window && 'SpeechSynthesisUtterance' in window) {
    synth = window.speechSynthesis
    synth.addEventListener('voiceschanged', loadVoices)
    loadVoices()
  }
})
onBeforeUnmount(() => {
  cancelSpeech()
  synth?.removeEventListener('voiceschanged', loadVoices)
  window.removeEventListener('message', receive)
})
</script>

<template>
  <section v-if="active" class="demo-player" aria-label="Pemutar simulasi">
    <div class="guide-controls">
      <button type="button" class="btn btn-secondary" :disabled="!ready" :aria-pressed="voiceEnabled" @click="setVoice">Bacakan petunjuk</button>
      <span role="status">{{ voiceNotice || (voiceEnabled ? 'Teks dan suara bahasa Indonesia' : 'Panduan teks') }}</span>
    </div>
    <iframe ref="frame" title="Demonstrasi alur usaha" sandbox="allow-scripts" referrerpolicy="no-referrer" :srcdoc="playerDocument" @load="start" />
    <div class="player-controls">
      <span aria-live="polite">Langkah {{ position + 1 }} dari {{ lesson?.steps.length ?? 3 }}</span>
      <button type="button" class="btn btn-secondary" :disabled="!ready" @click="toggle">{{ playing ? 'Jeda' : 'Lanjutkan' }}</button>
      <button type="button" class="btn btn-secondary" :disabled="!ready || position === 0" @click="jump('previous')">Sebelumnya</button>
      <button type="button" class="btn btn-secondary" :disabled="!ready" @click="jump('replay')">Ulangi</button>
      <button type="button" class="btn" @click="end('stop')">Akhiri simulasi</button>
    </div>
  </section>
</template>

<style scoped>
.demo-player { border: 1px solid var(--line); border-radius: 1rem; overflow: hidden; }
iframe { display: block; border: 0; width: 100%; height: clamp(26rem, 62vh, 38rem); }
.guide-controls { display: flex; align-items: center; flex-wrap: wrap; gap: .75rem; padding: .8rem; border-bottom: 1px solid var(--line); }
.guide-controls span { color: var(--muted); }
.player-controls { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; padding: .8rem; border-top: 1px solid var(--line); }
.player-controls span { margin-inline-end: auto; }
</style>
