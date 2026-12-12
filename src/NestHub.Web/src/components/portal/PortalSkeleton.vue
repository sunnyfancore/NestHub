<template>
  <!-- 仅占位分类区与卡片；侧栏和搜索区由门户页真实渲染，避免重复的假外壳。 -->
  <div class="portal-skeleton" role="status" aria-label="正在加载导航">
    <div v-for="section in 3" :key="section" aria-hidden="true">
      <span class="skeleton-heading" />
      <div class="skeleton-grid"><span v-for="card in 8" :key="card" /></div>
    </div>
  </div>
</template>

<style scoped>
.portal-skeleton {
  display: grid;
  gap: 22px;
  color: var(--nh-text, #667085);
}
span { display: block; border-radius: var(--nh-radius-card, 10px); background: color-mix(in srgb, currentColor 10%, transparent); }
.skeleton-heading { width: 128px; height: 22px; margin: 16px 0 18px; }
.skeleton-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, var(--nh-grid-min, 210px)), 1fr)); gap: var(--nh-grid-gap, 12px); }
.skeleton-grid span { height: var(--nh-card-min-height, 60px); }
</style>
