<script setup lang="ts">
import {
  DropdownMenuContent,
  DropdownMenuPortal,
  DropdownMenuRoot,
  DropdownMenuTrigger,
} from 'reka-ui'
import { cn } from '@/lib/utils'

withDefaults(
  defineProps<{
    align?: 'start' | 'center' | 'end'
    contentClass?: string
  }>(),
  {
    align: 'end',
  },
)
</script>

<template>
  <DropdownMenuRoot>
    <DropdownMenuTrigger as-child>
      <slot name="trigger" />
    </DropdownMenuTrigger>
    <DropdownMenuPortal>
      <DropdownMenuContent
        :align="align"
        :side-offset="6"
        :class="
          cn(
            'z-[1100] min-w-48 overflow-hidden rounded-xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-1.5 text-[var(--ui-text)] shadow-xl animate-[ui-popover-in_140ms_ease-out]',
            contentClass,
          )
        "
      >
        <slot />
      </DropdownMenuContent>
    </DropdownMenuPortal>
  </DropdownMenuRoot>
</template>
