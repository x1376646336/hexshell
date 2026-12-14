<script setup lang="ts">
import type { Component } from 'vue'
defineProps<{ title: string; subtitle: string; eyebrow?: string; icon: Component }>()
</script>

<template>
  <div class="workbench-heading">
    <span class="workbench-heading-icon" aria-hidden="true"><component :is="icon" :size="23" :stroke-width="1.6" /></span>
    <div>
      <span v-if="eyebrow" class="workbench-eyebrow">{{ eyebrow }}</span>
      <h2>{{ title }}</h2>
      <p>{{ subtitle }}</p>
    </div>
  </div>
</template>

<style scoped>
.workbench-heading { display: flex; align-items: center; gap: 14px; min-width: 0; }
.workbench-heading-icon { display: grid; place-items: center; width: 46px; height: 46px; flex: 0 0 46px; border: 1px solid var(--glass-stroke); border-radius: 14px; background: var(--glass-fill); color: var(--accent); box-shadow: var(--glass-shadow); }
.workbench-heading > div { min-width: 0; }
.workbench-eyebrow { display: block; margin-bottom: 4px; color: var(--muted); font-size: 10.5px; font-weight: 600; letter-spacing: 0.1em; }
.workbench-heading h2 { margin: 0; font-size: 17px; font-weight: 600; letter-spacing: -.4px; }
.workbench-heading p { margin: 5px 0 0; font-size: 11.5px; line-height: 1.5; color: var(--muted); overflow-wrap: anywhere; }
</style>
