<template>
  <div class="portal-skeleton" role="status" aria-label="正在加载导航">
    <div class="skeleton-sidebar" aria-hidden="true"><span v-for="i in 9" :key="i" /></div>
    <div class="skeleton-main" aria-hidden="true">
      <span class="skeleton-search" />
      <div v-for="section in 3" :key="section">
        <span class="skeleton-heading" />
        <div class="skeleton-grid"><span v-for="card in 8" :key="card" /></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.portal-skeleton {
  display: grid;
  grid-template-columns: var(--nh-sidebar-width, 220px) minmax(0, 1fr);
  height: 100dvh;
  overflow: hidden;
  background: var(--nh-bg, #f6f7f9);
  color: var(--nh-text, #667085);
}
.skeleton-sidebar { padding: 28px 20px; background: var(--nh-sidebar-bg, #fff); color: var(--nh-sidebar-text, inherit); }
.skeleton-main { padding: 18px clamp(16px, 3vw, 40px); }
span { display: block; border-radius: var(--nh-radius-card, 10px); background: color-mix(in srgb, currentColor 10%, transparent); }
.skeleton-sidebar span { height: 18px; margin: 0 0 28px; }
.skeleton-sidebar span:first-child { height: 32px; margin-bottom: 42px; }
.skeleton-search { width: min(100%, 680px); height: 44px; margin: auto; border-radius: 24px; }
.skeleton-heading { width: 128px; height: 22px; margin: 38px 0 18px; }
.skeleton-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--nh-grid-min, 210px)), 1fr)); gap: var(--nh-grid-gap, 12px); }
.skeleton-grid span { height: var(--nh-card-min-height, 60px); }
@media (max-width: 960px) {
  .portal-skeleton { grid-template-columns: 100%; }
  .skeleton-sidebar { display: none; }
}
</style>
