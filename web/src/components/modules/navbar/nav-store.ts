import { create } from 'zustand'
import { persist } from 'zustand/middleware'

export type NavItem = 'home' | 'analytics' | 'channel' | 'group' | 'model' | 'log' | 'setting'

const NAV_ORDER: NavItem[] = ['home', 'analytics', 'channel', 'group', 'model', 'log', 'setting']

interface NavState {
    activeItem: NavItem
    prevItem: NavItem | null
    direction: number
    setActiveItem: (item: NavItem) => void
}

export const useNavStore = create<NavState>()(
    persist(
        (set, get) => ({
            activeItem: 'home',
            prevItem: null,
            direction: 0,
            setActiveItem: (item) => {
                const { activeItem } = get()
                if (item === activeItem) return

                // 虚拟列表挂载时就会读取窗口偏移，必须在通知新页面渲染前归顶。
                window.scrollTo({ top: 0, behavior: 'instant' })
                const currentIndex = NAV_ORDER.indexOf(activeItem)
                const newIndex = NAV_ORDER.indexOf(item)
                const direction = newIndex > currentIndex ? 1 : -1

                set({
                    activeItem: item,
                    prevItem: activeItem,
                    direction
                })
            },
        }),
        {
            name: 'nav-storage',
        }
    )
)
