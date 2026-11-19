<template>
  <div
    class="pb-splash-overlay fixed inset-0 z-[120] bg-barber-black flex-col items-center justify-center gap-4"
    aria-hidden="true"
  >
    <BrandLoader label="Cargando PersonalBarber" size="lg" :show-text="false" />
    <div class="text-center opacity-90">
      <span class="text-xs sm:text-sm font-black tracking-[0.35em] uppercase text-white">
        PERSONAL <span class="dept-text">BARBER</span>
      </span>
    </div>
  </div>
</template>
