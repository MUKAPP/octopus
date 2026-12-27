import { useEffect, useState, type ReactNode } from 'react';
import { ThemeContext, type Theme, type ResolvedTheme } from './theme-context';

export type { Theme } from './theme-context';

export function ThemeProvider({ children }: { children: ReactNode }) {
    const [theme, setThemeState] = useState<Theme>(() => {
        const storedTheme = localStorage.getItem('theme');
        return storedTheme === 'light' || storedTheme === 'dark' || storedTheme === 'system'
            ? storedTheme
            : 'system';
    });
    const [systemTheme, setSystemTheme] = useState<ResolvedTheme>(() =>
        window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
    );
    const resolvedTheme = theme === 'system' ? systemTheme : theme;

    useEffect(() => {
        const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');

        const handleChange = (event: MediaQueryListEvent) => {
            setSystemTheme(event.matches ? 'dark' : 'light');
        };

        mediaQuery.addEventListener('change', handleChange);
        return () => mediaQuery.removeEventListener('change', handleChange);
    }, []);

    useEffect(() => {
        document.documentElement.classList.toggle('dark', resolvedTheme === 'dark');
        document.querySelector('meta[name="theme-color"]')?.setAttribute(
            'content',
            resolvedTheme === 'dark' ? '#141a18' : '#eae9e3'
        );
        localStorage.setItem('theme', theme);
    }, [resolvedTheme, theme]);

    const setTheme = (value: string) => {
        if (value === 'light' || value === 'dark' || value === 'system') {
            setThemeState(value);
        }
    };

    return (
        <ThemeContext value={{ theme, resolvedTheme, setTheme }}>
            {children}
        </ThemeContext>
    );
}
