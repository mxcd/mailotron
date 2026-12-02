<template>
  <q-layout view="lHh Lpr lFf">
    <q-header elevated class="bg-primary text-white">
      <q-toolbar>
        <q-toolbar-title>mailotron</q-toolbar-title>
        <q-btn flat label="Refresh" icon="refresh" @click="load()" />
      </q-toolbar>
    </q-header>
    <q-page-container>
      <MessagesPage :messages="messages" :loading="loading" :error="error" @select="onSelect" />
    </q-page-container>
    <q-footer elevated class="bg-grey-2">
      <q-toolbar>
        <q-toolbar-title class="text-grey-7 text-caption">Local mailotron UI - drafts only, never sends</q-toolbar-title>
      </q-toolbar>
    </q-footer>
    <ReplyComposer
      v-if="selected"
      :message="selected"
      @close="selected = null"
      @drafted="onDrafted"
    />
  </q-layout>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import MessagesPage from './pages/MessagesPage.vue'
import ReplyComposer from './components/ReplyComposer.vue'

export interface MsgSummary {
  uid: number
  folder: string
  subject: string
  from: string[]
  to: string[]
  cc: string[]
  date: string
  flags: string[]
  seen: boolean
  size: number
}

const messages = ref<MsgSummary[]>([])
const loading = ref(false)
const error = ref('')
const selected = ref<MsgSummary | null>(null)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const r = await fetch('/api/messages?limit=30')
    if (!r.ok) throw new Error((await r.json()).error || r.statusText)
    const data = await r.json()
    messages.value = data.messages
  } catch (e: any) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}

function onSelect(m: MsgSummary) { selected.value = m }
function onDrafted() { load() }

onMounted(load)
</script>
