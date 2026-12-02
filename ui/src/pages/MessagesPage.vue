<template>
  <q-page class="bg-grey-1">
    <div class="q-pa-md">
      <q-banner v-if="error" class="bg-red-1 text-red-8 q-mb-md">{{ error }}</q-banner>
      <q-list bordered separator class="rounded-borders bg-white">
        <q-item
          v-for="m in messages"
          :key="m.uid"
          clickable
          class="q-pa-sm"
          :class="{ 'bg-blue-1': selectedUid === m.uid }"
          @click="$emit('select', m)"
        >
          <q-item-section>
            <q-item-label :class="m.seen ? 'text-grey-7' : 'text-weight-bold'">{{ m.subject || '(no subject)' }}</q-item-label>
            <q-item-label caption class="text-grey-6">{{ (m.from || []).join(', ') }}</q-item-label>
          </q-item-section>
          <q-item-section side>
            <q-item-label caption class="text-grey-6">{{ m.date }}</q-item-label>
          </q-item-section>
        </q-item>
        <q-item v-if="!loading && messages.length === 0">
          <q-item-section class="text-center text-grey-6 q-pa-lg">No messages.</q-item-section>
        </q-item>
      </q-list>
      <div v-if="loading" class="text-center q-pa-lg"><q-spinner color="primary" /></div>
    </div>
  </q-page>
</template>

<script setup lang="ts">
import type { MsgSummary } from '../App.vue'

defineProps<{ messages: MsgSummary[]; loading: boolean; error: string; selectedUid?: number }>()
defineEmits<{ select: [m: MsgSummary] }>()
</script>
