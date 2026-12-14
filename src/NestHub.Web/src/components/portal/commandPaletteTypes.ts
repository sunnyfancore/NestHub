import type { UiIconName } from '@/components/icons/UiIcon.vue'
import type { PortalLink } from '@/types/models'

/** 命令面板中可执行的门户命令。 */
export interface PaletteCommand {
  id: string
  label: string
  /** 右侧辅助说明，例如当前状态或快捷键。 */
  hint?: string
  icon?: UiIconName
  /** 额外检索词（同义词、英文名等）。 */
  keywords?: string
  /** 空查询时是否作为「快捷操作」展示。 */
  quick?: boolean
  run: () => void
}

/** 面板检索的书签条目，categoryPath 为「一级 / 二级」形式的分类路径。 */
export interface PaletteLinkEntry {
  link: PortalLink
  categoryId: string
  categoryPath: string
}
