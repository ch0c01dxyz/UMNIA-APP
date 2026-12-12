<script setup lang="ts">
import playerDocument from '~/lib/simulation-player.html?raw'

import { trainingLessons, type TrainingLessonId } from '~/lib/trainingLessons'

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
function start() {
  if (!active.value) return
  send('start', { module: props.dataset.module, source: props.dataset.source,
    items: props.dataset.items.map(({ label, quantity, unitPrice }) => ({ label, quantity, unitPrice })),
    lesson: lesson.value ? JSON.parse(JSON.stringify(lesson.value)) : undefined,
    dark: document.documentElement.dataset.theme === 'dark' })
}
function end(reason: 'complete' | 'stop') {
  active.value = false
  if (reason === 'complete') emit('complete')
  else emit('stop')
}
function toggle() {
  playing.value = !playing.value
  send(playing.value ? 'play' : 'pause')
}
function receive(event: MessageEvent) {
  if (!active.value || event.source !== frame.value?.contentWindow || event.origin !== 'null') return
  if (event.data?.type === 'complete') end('complete')
  else if (event.data?.type === 'position') {
    position.value = event.data.step
    ready.value = true
  }
}
onMounted(() => window.addEventListener('message', receive))
onBeforeUnmount(() => window.removeEventListener('message', receive))
</script>

<template>
  <section v-if="active" class="demo-player" aria-label="Pemutar simulasi">
    <iframe ref="frame" title="Demonstrasi alur usaha" sandbox="allow-scripts" referrerpolicy="no-referrer" :srcdoc="playerDocument" @load="start" />
    <div class="player-controls">
      <span aria-live="polite">Langkah {{ position + 1 }} dari {{ lesson?.steps.length ?? 3 }}</span>
      <button type="button" class="btn btn-secondary" :disabled="!ready" @click="toggle">{{ playing ? 'Jeda' : 'Lanjutkan' }}</button>
      <button type="button" class="btn btn-secondary" :disabled="!ready || position === 0" @click="playing = false; send('previous')">Sebelumnya</button>
      <button type="button" class="btn btn-secondary" :disabled="!ready" @click="playing = true; send('replay')">Ulangi</button>
      <button type="button" class="btn" @click="end('stop')">Akhiri simulasi</button>
    </div>
  </section>
</template>

<style scoped>
.demo-player { border: 1px solid var(--line); border-radius: 1rem; overflow: hidden; }
iframe { display: block; border: 0; width: 100%; height: clamp(26rem, 62vh, 38rem); }
.player-controls { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; padding: .8rem; border-top: 1px solid var(--line); }
.player-controls span { margin-inline-end: auto; }
</style>
