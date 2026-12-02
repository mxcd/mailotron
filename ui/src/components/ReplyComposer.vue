<template>
  <q-dialog v-model="open" persistent maximized>
    <q-card class="column">
      <q-card-section class="row items-center bg-primary text-white">
        <div class="text-h6 ellipsis">Reply to: {{ message.subject }}</div>
        <q-space />
        <q-btn flat round icon="close" @click="$emit('close')" />
      </q-card-section>
      <q-card-section class="row q-pa-none" style="min-height: 0; flex: 1">
        <div class="col-6 q-pa-md overflow-auto" style="border-right: 1px solid #eee">
          <div class="text-caption text-grey-6">{{ message.from?.join(', ') }}</div>
          <div class="text-caption text-grey-6 q-mb-sm">{{ message.date }}</div>
          <div class="text-body2" style="white-space: pre-wrap">{{ body }}</div>
        </div>
        <div class="col-6 q-pa-md flex flex-col">
          <div class="row q-gutter-sm q-mb-sm">
            <q-btn
              color="primary"
              icon="auto_awesome"
              label="Suggest with AI"
              :loading="suggesting"
              @click="suggest"
            />
            <q-btn flat icon="refresh" label="Reload" @click="loadDetail" />
          </div>
          <q-input
            v-model="draft"
            type="textarea"
            autogrow
            outlined
            label="Reply body (markdown)"
            class="q-mb-sm"
          />
          <q-checkbox v-model="quote" label="Quote original" />
          <q-space />
          <q-banner v-if="error" class="bg-red-1 text-red-8 q-mb-sm">{{ error }}</q-banner>
          <q-banner v-if="saved" class="bg-green-1 text-green-8 q-mb-sm">Draft saved.</q-banner>
          <div class="row q-gutter-sm">
            <q-btn flat label="Cancel" @click="$emit('close')" />
            <q-btn color="primary" icon="save" label="Save draft" :loading="saving" @click="save" />
          </div>
        </div>
      </q-card-section>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import type { MsgSummary } from '../App.vue'

const props = defineProps<{ message: MsgSummary }>()
const emit = defineEmits<{ close: []; drafted: [] }>()

const open = ref(true)
const body = ref('')
const draft = ref('')
const quote = ref(true)
const suggesting = ref(false)
const saving = ref(false)
const error = ref('')
const saved = ref(false)

async function loadDetail() {
  try {
    const r = await fetch(`/api/messages/${props.message.uid}?folder=${encodeURIComponent(props.message.folder)}`)
    if (!r.ok) throw new Error((await r.json()).error || r.statusText)
    const d = await r.json()
    body.value = d.text || d.html || ''
  } catch (e: any) { error.value = e.message }
}

async function suggest() {
  suggesting.value = true
  error.value = ''
  saved.value = false
  try {
    const r = await fetch('/api/drafts/reply/suggest', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ folder: props.message.folder, uid: props.message.uid }),
    })
    if (!r.ok) throw new Error((await r.json()).error || r.statusText)
    const d = await r.json()
    draft.value = d.suggestion
  } catch (e: any) { error.value = e.message } finally { suggesting.value = false }
}

async function save() {
  saving.value = true
  error.value = ''
  saved.value = false
  try {
    const r = await fetch('/api/drafts/reply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ folder: props.message.folder, uid: props.message.uid, body: draft.value, quote: quote.value }),
    })
    if (!r.ok) throw new Error((await r.json()).error || r.statusText)
    saved.value = true
    emit('drafted')
  } catch (e: any) { error.value = e.message } finally { saving.value = false }
}

onMounted(loadDetail)
</script>
