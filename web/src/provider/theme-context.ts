import { createContext, useContext } from 'react';

export type Theme = 'light' | 'dark' | 'system';
export type ResolvedTheme = Exclude<Theme, 'system'>;

export interface ThemeContextValue {
    theme: Theme; // 用户选择的主题模式。
    resolvedTheme: ResolvedTheme; // 结合系统偏好后实际生效的主题。
    setTheme: (theme: string) => void; // 设置并持久化主题模式。
}

export const ThemeContext = createContext<ThemeContextValue | null>(null); // 全局主题状态上下文。

export function useTheme() {
    const context = useContext(ThemeContext);
    if (!context) {
        throw new Error('useTheme must be used within ThemeProvider');
    }
    return context;
}
