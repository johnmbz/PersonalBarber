<template>
  <div class="flex flex-col items-center justify-center gap-4 select-none">
    <div class="relative flex items-center justify-center" :class="sizeClasses.wrapper">
      <!-- Halo radial suave en GPU (sin filter: blur) -->
      <div
        class="pb-loader-halo absolute inset-[-18%] rounded-full pointer-events-none"
        aria-hidden="true"
      ></div>

      <!-- Anillo nativo semántico <progress> indeterminado (conic-gradient + fallback mask) -->
      <progress
        :aria-label="label"
        class="pb-loader-ring absolute inset-0"
      ></progress>

      <!-- Logo original de PersonalBarber (optimizado, mismo diseño exacto) -->
      <img
        src="/PersonalBarber.svg"
        alt=""
        aria-hidden="true"
        :width="sizeClasses.px"
        :height="sizeClasses.px"
        decoding="async"
        class="pb-loader-logo relative z-10 object-contain pointer-events-none"
        :class="sizeClasses.logo"
      />
    </div>

    <p
      v-if="showText && label"
      aria-hidden="true"
      class="text-zinc-400 font-bold tracking-[0.2em] uppercase text-[10px] sm:text-xs text-center"
    >
      {{ label }}
    </p>
  </div>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{
  label?: string
  size?: 'sm' | 'md' | 'lg'
  showText?: boolean
}>(), {
  label: 'Cargando...',
  size: 'md',
  showText: true,
})

const sizeClasses = computed(() => {
  switch (props.size) {
    case 'sm':
      return { wrapper: 'w-16 h-16', logo: 'w-9 h-9', px: 36 }
    case 'lg':
      return { wrapper: 'w-28 h-28', logo: 'w-16 h-16', px: 64 }
    case 'md':
    default:
      return { wrapper: 'w-24 h-24', logo: 'w-14 h-14', px: 56 }
  }
})
</script>
